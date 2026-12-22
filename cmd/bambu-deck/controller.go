package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bambu-deck-go/internal/server"
)

const releaseVersion = "1.0.0"

var buildTime string

type network struct {
	Mode string
	Port int
}
type snapshot struct {
	Network                               network
	State, Address, Error, Version, Built string
	Uptime                                int64
	Lines                                 []string
	Revision                              int64
}
type controller struct {
	action  sync.Mutex
	mu      sync.Mutex
	cfg     server.Config
	view    snapshot
	started time.Time
	cmd     *exec.Cmd
	input   io.WriteCloser
	done    chan struct{}
	closed  bool
}

func newController(cfg server.Config) *controller {
	p, _ := strconv.Atoi(cfg.Port)
	settings := network{"local", p}
	if cfg.Host != "127.0.0.1" && cfg.Host != "localhost" {
		settings.Mode = "lan"
	}
	c := &controller{cfg: cfg, view: snapshot{Network: settings, State: "stopped", Version: releaseVersion + "-rc.2", Built: buildTime}}
	if b, e := os.ReadFile(c.path()); e == nil {
		var n network
		if json.Unmarshal(b, &n) == nil && n.valid() {
			c.view.Network = n
		} else {
			c.logLine("网络设置无效，使用默认配置")
		}
	}
	return c
}
func (c *controller) path() string { return filepath.Join(c.cfg.AppRoot, "data", "launcher.json") }
func (n network) valid() bool {
	return (n.Mode == "local" || n.Mode == "lan") && n.Port >= 1 && n.Port <= 65535
}
func (c *controller) address(n network) (string, error) {
	if !n.valid() {
		return "", errors.New("端口必须是 1 至 65535 的整数")
	}
	host := "127.0.0.1"
	if n.Mode == "lan" {
		if !c.cfg.AuthEnabled {
			return "", errors.New("请先开启登录验证再启用局域网访问")
		}
		host = localIPv4()
		if !isPrivateIPv4(net.ParseIP(host).To4()) {
			return "", errors.New("未找到可用的局域网 IPv4 地址")
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(n.Port)), nil
}
func (c *controller) read(rev int64) snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.view
	if s.State == "running" {
		s.Uptime = int64(time.Since(c.started).Seconds())
	}
	if rev == s.Revision {
		s.Lines = nil
	} else {
		s.Lines = append([]string{}, s.Lines...)
	}
	return s
}
func (c *controller) logLine(s string) {
	if len(s) > 4096 {
		s = s[:4096] + "…"
	}
	c.view.Lines = append(c.view.Lines, s)
	if len(c.view.Lines) > 400 {
		c.view.Lines = c.view.Lines[1:]
	}
	c.view.Revision++
}
func (c *controller) fail(err error) error {
	c.view.State = "failed"
	c.view.Error = err.Error()
	c.logLine(err.Error())
	return err
}
func (c *controller) start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd != nil {
		return nil
	}
	addr, e := c.address(c.view.Network)
	if e != nil {
		return c.fail(e)
	}
	exe, e := os.Executable()
	if e != nil {
		return c.fail(e)
	}
	host, port, _ := net.SplitHostPort(addr)
	cmd := exec.Command(exe, "--host="+host, "--port="+port)
	cmd.Dir = c.cfg.AppRoot
	cmd.Env = append(os.Environ(), "BAMBU_DECK_MANAGED=1", "BAMBU_DECK_APP_ROOT="+c.cfg.AppRoot)
	in, e := cmd.StdinPipe()
	if e != nil {
		return c.fail(e)
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return c.fail(e)
	}
	cmd.Stderr = cmd.Stdout
	if e = cmd.Start(); e != nil {
		in.Close()
		out.Close()
		return c.fail(e)
	}
	c.cmd, c.input, c.done = cmd, in, make(chan struct{})
	c.view.Address, c.view.State, c.view.Error = addr, "starting", ""
	c.logLine("正在启动服务 · " + addr)
	go c.watch(cmd, out)
	return nil
}
func (c *controller) watch(cmd *exec.Cmd, out io.Reader) {
	r := bufio.NewReaderSize(out, 8192)
	for {
		line, _, e := r.ReadLine()
		if e != nil {
			break
		}
		c.mu.Lock()
		if string(line) == readyLine {
			if c.view.State == "starting" {
				c.started = time.Now()
				c.view.State = "running"
			}
		} else {
			c.logLine(string(line))
		}
		c.mu.Unlock()
	}
	err := cmd.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cmd = nil
	c.input.Close()
	close(c.done)
	if c.view.State == "stopping" {
		c.view.State = "stopped"
		c.logLine("服务已停止")
		return
	}
	msg := "服务意外退出"
	if len(c.view.Lines) > 0 {
		msg = c.view.Lines[len(c.view.Lines)-1]
	}
	c.fail(fmt.Errorf("%s (%v)", msg, err))
}
func (c *controller) stop() {
	c.mu.Lock()
	cmd, done := c.cmd, c.done
	if cmd == nil {
		c.mu.Unlock()
		return
	}
	c.view.State = "stopping"
	c.input.Close()
	c.mu.Unlock()
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
func (c *controller) control(action string, n network) error {
	c.action.Lock()
	defer c.action.Unlock()
	if c.closed {
		return errors.New("启动器正在退出")
	}
	switch action {
	case "quit":
		c.closed = true
		c.stop()
		return nil
	case "stop":
		c.stop()
		return nil
	case "restart":
		c.stop()
	case "start":
	case "apply":
		if _, e := c.address(n); e != nil {
			return e
		}
		dir := filepath.Dir(c.path())
		if e := os.MkdirAll(dir, 0700); e != nil {
			return e
		}
		f, e := os.CreateTemp(dir, ".launcher-*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		e = json.NewEncoder(f).Encode(n)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if e = os.Rename(f.Name(), c.path()); e != nil {
			return e
		}
		c.stop()
		c.mu.Lock()
		c.view.Network = n
		c.mu.Unlock()
	default:
		return errors.New("未知操作")
	}
	return c.start()
}

func checkUpdate() (string, error) {
	raw := os.Getenv("BAMBU_DECK_UPDATE_URL")
	if raw == "" {
		return "尚未配置版本源", nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("版本源需为 HTTPS 地址")
	}
	client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Get(raw)
	if e != nil {
		return "", errors.New("无法连接版本源")
	}
	defer resp.Body.Close()
	var m struct {
		Tag string `json:"tag_name"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m) != nil {
		return "", errors.New("无法读取版本信息")
	}
	v := strings.TrimPrefix(m.Tag, "v")
	if !version.IsValid("go" + v) {
		return "", errors.New("版本号格式无效")
	}
	if version.Compare("go"+v, "go"+releaseVersion) > 0 {
		return "发现新版本 v" + v, nil
	}
	return "当前已是最新版本", nil
}
