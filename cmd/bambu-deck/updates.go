package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

const (
	releaseRepo    = "LuzhongMakes/bambu_deck"
	releaseSite    = "https://github.com/" + releaseRepo + "/releases"
	releaseAPI     = "https://api.github.com/repos/" + releaseRepo + "/releases?per_page=100"
	maxArchiveSize = 512 << 20
)

var fullTag = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?$`)

type releaseAsset struct {
	Name, State, Digest string
	Size                int64
}

type githubRelease struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Body              string
	Assets            []releaseAsset
}

// Only this display projection crosses the webview boundary. All download
// locations and installation paths are constructed by the native launcher.
type updateOffer struct {
	Tag       string `json:"tag"`
	Notes     string `json:"notes"`
	Newer     bool   `json:"newer"`
	Preview   bool   `json:"preview"`
	Custom    bool   `json:"custom"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	Problem   string `json:"problem"`
	Installed bool   `json:"installed,omitempty"`
	SaveOpen  bool   `json:"save_and_open,omitempty"`
	digest    string
}

type updateProgress struct {
	Action  string `json:"action"`
	Phase   string `json:"phase"`
	Label   string `json:"label"`
	Current int64  `json:"current"`
	Total   int64  `json:"total"`
	Percent int    `json:"percent"`
}

func selectUpdate(releases []githubRelease, current, platform string, preview, custom bool) (updateOffer, error) {
	var best githubRelease
	bestVersion := ""
	for _, r := range releases {
		v := "v" + strings.TrimPrefix(r.Tag, "v")
		if r.Draft || len(r.Tag) > 96 || !fullTag.MatchString(r.Tag) || !semver.IsValid(v) {
			continue
		}
		if !preview && (r.Prerelease || semver.Prerelease(v) != "") {
			continue
		}
		if bestVersion == "" || semver.Compare(v, bestVersion) > 0 {
			best = r
			bestVersion = v
		}
	}
	if bestVersion == "" {
		return updateOffer{}, errors.New("没有符合当前渠道的发布版本")
	}
	notes := []rune(strings.TrimSpace(best.Body))
	if len(notes) > 3000 {
		notes = append(notes[:3000], '…')
	}
	o := updateOffer{Tag: best.Tag, Notes: string(notes), Preview: best.Prerelease || semver.Prerelease(bestVersion) != "", Custom: custom,
		Newer: semver.Compare(bestVersion, "v"+strings.TrimPrefix(current, "v")) > 0}
	if !o.Newer {
		return o, nil
	}
	if custom {
		o.Problem = "自定义版本源仅供检查，不从该来源安装。"
		return o, nil
	}
	o.Filename = "bambu-deck-" + platform + ".zip"
	if strings.HasPrefix(platform, "darwin-") {
		o.Filename = "bambu-deck-" + platform + ".dmg"
		o.SaveOpen = true
	}
	var sidecar bool
	for _, a := range best.Assets {
		if a.State != "uploaded" {
			continue
		}
		switch a.Name {
		case o.Filename:
			o.Size = a.Size
			if a.Digest != "" {
				raw, ok := strings.CutPrefix(a.Digest, "sha256:")
				if !ok || !validSHA(raw) {
					o.Problem = "发布包摘要格式无效，已禁止安装。"
					return o, nil
				}
				o.digest = strings.ToLower(raw)
			}
		case o.Filename + ".sha256":
			sidecar = true
		}
	}
	if o.Size <= 0 || o.Size > maxArchiveSize {
		o.Problem = "没有适用于当前平台的有效安装包。"
	} else if o.digest == "" && !sidecar {
		o.Problem = "发布包缺少 SHA-256 校验信息。"
	}
	return o, nil
}

func validSHA(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == sha256.Size
}

// A launcher session pins exactly one offer. Only an explicit click checks
// GitHub. Never pass dashboard cookies or any cloud credentials to this client.
type updateSession struct {
	mu          sync.Mutex
	transport   http.RoundTripper
	offer       updateOffer
	archive     string
	destination string
	pickSave    updateSavePicker
	progressMu  sync.Mutex
	progress    updateProgress
}

type updateSavePicker func(defaultName string) (string, error)

var pickUpdateSavePath updateSavePicker

func (u *updateSession) setProgress(action, phase, label string, current, total int64) {
	if current < 0 {
		current = 0
	}
	if total < 0 {
		total = 0
	}
	if total > 0 && current > total {
		current = total
	}
	percent := -1
	if total > 0 {
		percent = int(current * 100 / total)
	}
	u.progressMu.Lock()
	u.progress = updateProgress{Action: action, Phase: phase, Label: label, Current: current, Total: total, Percent: percent}
	u.progressMu.Unlock()
}

func (u *updateSession) progressSnapshot() updateProgress {
	u.progressMu.Lock()
	defer u.progressMu.Unlock()
	return u.progress
}

type updateProgressWriter struct {
	writer  io.Writer
	current int64
	report  func(int64)
}

func (w *updateProgressWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	if n > 0 {
		w.current += int64(n)
		if w.report != nil {
			w.report(w.current)
		}
	}
	return n, err
}

func (u *updateSession) clearDownload() {
	if u.archive != "" {
		_ = os.Remove(u.archive)
		u.archive = ""
	}
}

func (u *updateSession) close() { u.mu.Lock(); defer u.mu.Unlock(); u.clearDownload() }
func releaseRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || req.URL.Scheme != "https" || req.URL.User != nil {
		return http.ErrUseLastResponse
	}
	switch req.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		return nil
	}
	return http.ErrUseLastResponse
}

func (u *updateSession) fetch(ctx context.Context, endpoint string, asset bool) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, errors.New("版本源地址无效")
	}
	request.Header.Set("User-Agent", "Bambu-Deck-Updater")
	client := http.Client{Transport: u.transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if asset {
		client.Timeout = 8 * time.Minute
		client.CheckRedirect = releaseRedirect
	} else {
		request.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := client.Do(request)
	if err != nil {
		return nil, errors.New("无法连接更新源，请检查网络后重试")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			return nil, errors.New("更新源拒绝请求或已限流，请稍后再试")
		}
		return nil, fmt.Errorf("更新源响应异常（HTTP %d）", resp.StatusCode)
	}
	return resp.Body, nil
}

func (u *updateSession) check(ctx context.Context, preview bool) (updateOffer, error) {
	endpoint := strings.TrimSpace(os.Getenv("BAMBU_DECK_UPDATE_URL"))
	custom := endpoint != ""
	if custom {
		v, err := url.Parse(endpoint)
		if err != nil || v.Scheme != "https" || v.Hostname() == "" || v.User != nil {
			return updateOffer{}, errors.New("自定义版本源需为不含凭据的 HTTPS 地址")
		}
	} else {
		endpoint = releaseAPI
	}
	body, err := u.fetch(ctx, endpoint, false)
	if err != nil {
		return updateOffer{}, err
	}
	defer body.Close()
	const max = 8 << 20
	b, err := io.ReadAll(io.LimitReader(body, max+1))
	if err != nil || len(b) > max {
		return updateOffer{}, errors.New("版本清单过大或读取失败")
	}
	var releases []githubRelease
	if custom && bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		releases = make([]githubRelease, 1)
		err = json.Unmarshal(b, &releases[0])
	} else {
		err = json.Unmarshal(b, &releases)
	}
	if err != nil {
		return updateOffer{}, errors.New("版本清单格式无效")
	}
	return selectUpdate(releases, releaseVersion, runtime.GOOS+"-"+runtime.GOARCH, preview, custom)
}

func (u *updateSession) transferArchive(ctx context.Context, o updateOffer, f *os.File) (updateOffer, error) {
	endpoint := releaseSite + "/download/" + url.PathEscape(o.Tag) + "/" + o.Filename
	if o.digest == "" {
		r, err := u.fetch(ctx, endpoint+".sha256", true)
		if err != nil {
			return o, err
		}
		buf, err := io.ReadAll(io.LimitReader(r, 1025))
		r.Close()
		fields := strings.Fields(string(buf))
		if err != nil || len(buf) > 1024 || len(fields) != 2 || fields[1] != o.Filename || !validSHA(fields[0]) {
			return o, errors.New("安装包校验文件无效")
		}
		o.digest = strings.ToLower(fields[0])
	}
	r, err := u.fetch(ctx, endpoint, true)
	if err != nil {
		return o, err
	}
	defer r.Close()
	h := sha256.New()
	u.setProgress("download", "downloading", "正在下载安装包", 0, o.Size)
	writer := &updateProgressWriter{
		writer: io.MultiWriter(f, h),
		report: func(current int64) {
			u.setProgress("download", "downloading", "正在下载安装包", current, o.Size)
		},
	}
	n, err := io.Copy(writer, io.LimitReader(r, o.Size+1))
	if err != nil || n != o.Size {
		return o, errors.New("安装包下载不完整或大小不匹配")
	}
	u.setProgress("download", "verifying", "正在校验 SHA-256", o.Size, o.Size)
	if hex.EncodeToString(h.Sum(nil)) != o.digest {
		return o, errors.New("SHA-256 不匹配，已丢弃下载文件")
	}
	return o, nil
}

func (u *updateSession) download(ctx context.Context) (err error) {
	defer func() {
		if err != nil {
			u.setProgress("download", "error", "下载或校验失败", 0, 0)
		}
	}()
	o := u.offer
	if !o.Newer || o.Custom || o.Problem != "" || o.Size <= 0 || o.Size > maxArchiveSize {
		return errors.New("请先检查适用的更新")
	}
	u.setProgress("download", "preparing", "正在准备下载", 0, o.Size)
	f, err := os.CreateTemp("", "bambu-deck-*.zip")
	if err != nil {
		return errors.New("无法创建临时文件")
	}
	tempPath := f.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()
	o, err = u.transferArchive(ctx, o, f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return errors.New("无法写入临时更新包")
	}
	u.clearDownload()
	u.offer = o
	u.archive = tempPath
	keep = true
	u.setProgress("download", "ready", "下载完成", o.Size, o.Size)
	return nil
}

func isDiskImageOffer(o updateOffer) bool {
	return strings.EqualFold(filepath.Ext(o.Filename), ".dmg")
}

func normalizeDiskImagePath(path, filename string) string {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return ""
	}
	extension := filepath.Ext(filename)
	if extension != "" && !strings.EqualFold(filepath.Ext(clean), extension) {
		clean += extension
	}
	return clean
}

func (u *updateSession) chooseSavePath(defaultName string) (string, error) {
	picker := u.pickSave
	if picker == nil {
		picker = pickUpdateSavePath
	}
	if picker == nil {
		return "", errors.New("当前平台不支持保存文件窗口")
	}
	return picker(defaultName)
}

func (u *updateSession) downloadDiskImage(ctx context.Context, destination string) (err error) {
	defer func() {
		if err != nil {
			u.setProgress("download", "error", "下载或校验失败", 0, 0)
		}
	}()
	o := u.offer
	if !isDiskImageOffer(o) || !o.Newer || o.Custom || o.Problem != "" || o.Size <= 0 || o.Size > maxArchiveSize {
		return errors.New("请先检查适用的更新")
	}
	target := normalizeDiskImagePath(destination, o.Filename)
	if target == "" {
		return errors.New("未选择保存位置")
	}
	directory := filepath.Dir(target)
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		return errors.New("保存目录不存在")
	}
	u.setProgress("download", "preparing", "正在准备下载", 0, o.Size)
	f, err := os.CreateTemp(directory, ".bambu-deck-*.part")
	if err != nil {
		return errors.New("无法在所选目录写入安装包")
	}
	tempPath := f.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()
	o, err = u.transferArchive(ctx, o, f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return errors.New("无法写入安装包")
	}
	_ = os.Chmod(tempPath, 0o644)
	if err := os.Rename(tempPath, target); err != nil {
		return fmt.Errorf("无法保存安装包：%w", err)
	}
	keep = true
	u.offer = o
	u.setProgress("download", "ready", "安装包已保存", o.Size, o.Size)
	return nil
}

func (u *updateSession) saveAndOpenDiskImage(ctx context.Context, openFile func(string) error) (string, error) {
	path, err := u.chooseSavePath(u.offer.Filename)
	if err != nil {
		u.setProgress("download", "error", "无法打开保存窗口", 0, 0)
		return "", err
	}
	path = normalizeDiskImagePath(path, u.offer.Filename)
	if path == "" {
		u.setProgress("", "idle", "", 0, 0)
		return "", nil
	}
	if err := u.downloadDiskImage(ctx, path); err != nil {
		return "", err
	}
	u.destination = filepath.Dir(path)
	if openFile != nil {
		if err := openFile(path); err != nil {
			return "", fmt.Errorf("安装包已保存到 %s，但无法自动打开：%w", path, err)
		}
	}
	return path, nil
}

// Invoked only by the native webview's /control/ handler. A stale dialog
// cannot install an offer selected by a later check.
func (u *updateSession) handle(c *controller, r *http.Request, openFile, openURL func(string) error) (string, error) {
	if !u.mu.TryLock() {
		return "", errors.New("正在处理更新，请稍候")
	}
	defer u.mu.Unlock()
	var input struct {
		Preview, Confirm bool
		Tag              string
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&input); err != nil {
		return "", errors.New("更新参数无效")
	}
	action := strings.TrimPrefix(r.URL.Path, "/control/")
	if action == "update" {
		u.clearDownload()
		u.offer = updateOffer{}
		u.destination = ""
		u.setProgress("", "idle", "", 0, 0)
		o, err := u.check(r.Context(), input.Preview)
		if err != nil {
			return "", err
		}
		o.Installed = c.cfg.MacBundle != "" && !c.cfg.PortableInstall
		u.offer = o
		b, err := json.Marshal(o)
		return string(b), err
	}
	if input.Tag == "" || input.Tag != u.offer.Tag {
		return "", errors.New("版本已变化，请重新检查")
	}
	switch action {
	case "update-release":
		if !u.offer.Custom {
			return "", openURL(releaseSite + "/tag/" + url.PathEscape(u.offer.Tag))
		}
	case "update-download":
		u.setProgress("download", "preparing", "正在准备下载", 0, u.offer.Size)
		if isDiskImageOffer(u.offer) && u.offer.SaveOpen {
			return u.saveAndOpenDiskImage(r.Context(), openFile)
		}
		if err := u.download(r.Context()); err != nil {
			return "", err
		}
		return u.offer.digest, nil
	case "update-install":
		if input.Confirm {
			u.setProgress("install", "preparing", "正在准备安装", 0, 0)
			return u.install(c)
		}
	case "update-folder":
		if u.destination != "" {
			return "", openFile(u.destination)
		}
	}
	return "", errors.New("当前更新操作不可用")
}
