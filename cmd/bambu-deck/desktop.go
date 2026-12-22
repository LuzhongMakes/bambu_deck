//go:build desktop && (darwin || windows)

package main

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"bambu-deck-go/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed panel
var panel embed.FS

func init() { desktop = launch }
func launch() error {
	root := server.AppRootFromEnv()
	if pickInstallFolder != nil && os.Getenv("BAMBU_DECK_APP_ROOT") == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		root = resolveMacInstall(root, exe, pickInstallFolder)
		if root == "" {
			return nil // User cancelled; never initialize a different database.
		}
	}
	c := newController(server.ConfigFromRoot(root))
	var updates updateSession
	defer updates.close()
	assets, err := fs.Sub(panel, "panel")
	if err != nil {
		return err
	}
	icon, err := fs.ReadFile(assets, "favicon.png")
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/", application.BundledAssetFileServer(assets))
	var window *application.WebviewWindow
	show := func() {
		if window != nil {
			window.Show()
			window.Restore()
			window.Focus()
		}
	}
	finished := make(chan struct{})
	app := application.New(application.Options{Name: "Bambu Deck", Icon: icon,
		Assets:         application.AssetOptions{Handler: mux},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: fmt.Sprintf("cn.bambudeck.%x", sha256.Sum256([]byte(c.cfg.AppRoot)))[:32], OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() }},
		OnShutdown:     func() { close(finished); _ = c.control("quit", network{}) },
	})
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Bambu Deck · 服务控制台", Width: 850, Height: 640, MinWidth: 680, MinHeight: 500, URL: "/"})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { e.Cancel(); window.Hide() })
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { show() })
	var connected sync.Once
	open := func() error {
		s := c.read(-2)
		if s.State != "running" {
			return errors.New("服务尚未就绪")
		}
		return app.Browser.OpenURL("http://" + s.Address + "/ui")
	}
	// These routes are served only inside the desktop webview, never on the dashboard listener.
	mux.HandleFunc("/control/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" || r.Header.Get("X-Bambu-Deck") != "launcher" {
			http.Error(w, "forbidden", 403)
			return
		}
		action := r.URL.Path[len("/control/"):]
		var e error
		msg := ""
		switch action {
		case "state":
			connected.Do(func() { log.Print("Bambu Deck launcher connected") })
			rev, _ := strconv.ParseInt(r.URL.Query().Get("rev"), 10, 64)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(c.read(rev))
			return
		case "start", "stop", "restart", "apply":
			var n network
			if action == "apply" {
				e = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&n)
			}
			if e == nil {
				e = c.control(action, n)
			}
		case "open":
			e = open()
		case "data", "logs":
			folder := filepath.Join(c.cfg.AppRoot, action)
			if action == "logs" && os.Getenv("BAMBU_DECK_LOG_PATH") != "" {
				folder = filepath.Dir(os.Getenv("BAMBU_DECK_LOG_PATH"))
			}
			if e = os.MkdirAll(folder, 0700); e == nil {
				e = app.Browser.OpenFile(folder)
			}
		case "update", "update-release", "update-download", "update-install", "update-folder":
			msg, e = updates.handle(c, r, app.Browser.OpenFile, app.Browser.OpenURL)
		case "copy":
			var text string
			if e = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&text); e == nil && !app.Clipboard.SetText(text) {
				e = errors.New("复制失败")
			}
		default:
			http.NotFound(w, r)
			return
		}
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		fmt.Fprint(w, msg)
	})
	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("Bambu Deck")
	menu := app.NewMenu()
	status := menu.Add("服务启动中")
	status.SetEnabled(false)
	menu.AddSeparator()
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go c.control("start", network{})
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			labels := map[string]string{"running": "运行中", "stopped": "已停止", "starting": "启动中", "stopping": "停止中", "failed": "启动失败"}
			previous := ""
			for {
				select {
				case <-finished:
					return
				case <-ticker.C:
					c.mu.Lock()
					label := "服务" + labels[c.view.State]
					if c.view.State == "running" {
						label += " · " + c.view.Address
					}
					c.mu.Unlock()
					if label != previous {
						status.SetLabel(label)
						tray.SetTooltip("Bambu Deck · " + label)
						previous = label
					}
				}
			}
		}()
	})
	menu.Add("显示控制窗口").OnClick(func(*application.Context) { show() })
	menu.Add("打开管理页面").OnClick(func(*application.Context) {
		if open() != nil {
			show()
		}
	})
	menu.AddSeparator()
	for _, item := range [][2]string{{"启动服务", "start"}, {"重启服务", "restart"}, {"停止服务", "stop"}} {
		menu.Add(item[0]).OnClick(func(*application.Context) { go c.control(item[1], network{}) })
	}
	menu.AddSeparator()
	menu.Add("停止服务并退出").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	if runtime.GOOS == "windows" {
		tray.OnClick(show)
	}
	return app.Run()
}
