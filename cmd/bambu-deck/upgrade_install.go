package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Portable releases are installed side by side. Never modify a running
// executable, run package scripts, or overwrite the rollback directory.
func (u *updateSession) install(c *controller) (string, error) {
	if !c.action.TryLock() {
		return "", errors.New("服务操作进行中，请稍后重试")
	}
	defer c.action.Unlock()
	if c.closed || c.read(-1).State != "stopped" {
		return "", errors.New("请确认下发队列为空并先停止本机服务")
	}
	if u.archive == "" || u.offer.digest == "" || u.destination != "" {
		return "", errors.New("请先下载并校验更新包")
	}
	if c.cfg.MacBundle != "" && !c.cfg.PortableInstall {
		u.setProgress("install", "preparing", "正在复核并替换新版应用", 0, 0)
		dir, err := prepareMacBundleUpdate(c.cfg.MacBundle, u.archive, u.offer)
		if err != nil {
			u.setProgress("install", "error", "安装更新失败", 0, 0)
			return "", err
		}
		u.destination = dir
		u.clearDownload()
		u.setProgress("install", "ready", "升级包已准备好", 1, 1)
		return dir, nil
	}
	root := filepath.Clean(c.cfg.AppRoot)
	if !filepath.IsAbs(root) || filepath.Dir(root) == root || filepath.Clean(c.cfg.DatabasePath) != filepath.Join(root, "data", "bambu_deck.sqlite3") || os.Getenv("BAMBU_DECK_APP_ROOT") != "" || os.Getenv("DATABASE_PATH") != "" || os.Getenv("BAMBU_DECK_LOG_PATH") != "" {
		return "", errors.New("非标准安装或自定义数据路径，请使用手动升级")
	}
	u.setProgress("install", "preparing", "正在复核、解压并复制本机数据", 0, 0)
	dir, err := prepareInstallation(root, u.archive, u.offer)
	if err != nil {
		u.setProgress("install", "error", "安装更新失败", 0, 0)
		return "", err
	}
	u.destination = dir
	u.clearDownload()
	u.setProgress("install", "ready", "升级包已准备好", 1, 1)
	return dir, nil
}

func prepareInstallation(root, archive string, o updateOffer) (string, error) {
	f, z, err := openVerifiedUpdateArchive(archive, o)
	if err != nil {
		return "", err
	}
	defer f.Close()
	dir, err := os.MkdirTemp(filepath.Dir(root), "Bambu-Deck-"+o.Tag+"-")
	if err != nil {
		return "", errors.New("无法在旧版旁创建新目录，请检查写入权限")
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(dir)
		}
	}()
	out, err := os.OpenRoot(dir)
	if err != nil {
		return "", errors.New("无法打开新目录")
	}
	defer out.Close()
	if err := unpackRelease(z, out, strings.TrimSuffix(o.Filename, ".zip")); err != nil {
		return "", err
	}
	for _, name := range []string{"data", "logs"} {
		if err := copyUpgradeTree(root, out, name); err != nil {
			return "", errors.New("无法复制 " + name + "，请检查可用空间、符号链接和权限。原目录未更改")
		}
	}
	done = true
	return dir, nil
}

func openVerifiedUpdateArchive(archive string, o updateOffer) (*os.File, *zip.Reader, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, nil, errors.New("更新包已丢失，请重新下载")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxArchiveSize+1))
	if err != nil || n != o.Size || hex.EncodeToString(h.Sum(nil)) != o.digest {
		f.Close()
		return nil, nil, errors.New("安装前复核 SHA-256 失败，请重新下载")
	}
	z, err := zip.NewReader(f, n)
	if err != nil {
		f.Close()
		return nil, nil, errors.New("无法打开更新压缩包")
	}
	return f, z, nil
}

func prepareMacBundleUpdate(target, archive string, o updateOffer) (string, error) {
	target = filepath.Clean(target)
	if !filepath.IsAbs(target) || filepath.Base(target) != "BambuDeckLauncher.app" {
		return "", errors.New("安装位置不是 BambuDeckLauncher.app")
	}
	if strings.Contains(filepath.ToSlash(target)+"/", "/AppTranslocation/") {
		return "", errors.New("当前应用在临时只读位置运行，请先把 BambuDeckLauncher.app 移到「应用程序」后再更新")
	}
	info, err := os.Lstat(target)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("找不到当前应用包，请使用 DMG 或 PKG 手动升级")
	}
	parent := filepath.Dir(target)
	staging, err := os.MkdirTemp(parent, ".BambuDeckLauncher-update-")
	if err != nil {
		return "", errors.New("无法在应用目录准备新版，请确认当前用户可写入应用所在文件夹，或使用 DMG / PKG 手动升级")
	}
	defer func() {
		_ = os.RemoveAll(staging)
	}()
	newApp := filepath.Join(staging, "BambuDeckLauncher.app")
	if err := os.MkdirAll(newApp, 0o700); err != nil {
		return "", errors.New("无法创建新版应用暂存目录")
	}
	out, err := os.OpenRoot(newApp)
	if err != nil {
		return "", errors.New("无法打开新版暂存目录")
	}
	defer out.Close()
	f, z, err := openVerifiedUpdateArchive(archive, o)
	if err != nil {
		return "", err
	}
	defer f.Close()
	folder := strings.TrimSuffix(o.Filename, ".zip")
	if err := unpackMacAppBundle(z, out, folder); err != nil {
		return "", err
	}
	backup := uniqueMacBackupPath(parent, o.Tag)
	if err := os.Rename(target, backup); err != nil {
		return "", fmt.Errorf("无法备份旧应用：%w", err)
	}
	if err := os.Rename(newApp, target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return "", fmt.Errorf("替换新版失败且无法自动恢复，请手动把 %s 改回 BambuDeckLauncher.app", backup)
		}
		return "", fmt.Errorf("替换新版失败，已恢复旧版：%w", err)
	}
	return parent, nil
}

func uniqueMacBackupPath(parent, tag string) string {
	cleanTag := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' {
			return r
		}
		return '-'
	}, strings.TrimPrefix(strings.TrimSpace(tag), "v"))
	if cleanTag == "" {
		cleanTag = "previous"
	}
	base := "BambuDeckLauncher.previous-" + cleanTag
	candidate := filepath.Join(parent, base+".app")
	for index := 2; ; index++ {
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(parent, fmt.Sprintf("%s-%d.app", base, index))
	}
}

func unpackMacAppBundle(z *zip.Reader, out *os.Root, folder string) error {
	appPrefix := folder + "/BambuDeckLauncher.app/"
	required := map[string]bool{
		"Contents/Info.plist":                                      true,
		"Contents/MacOS/bambu-deck":                                true,
		"Contents/Resources/static/element-ui/.vite/manifest.json": true,
		"Contents/Resources/static/h5/index.html":                  true,
		"Contents/Resources/slicer/slicer_worker.py":               true,
		"Contents/Resources/hms/hms-zh.json":                       true,
	}
	invalid := errors.New("更新包不是完整的 macOS 应用包")
	if len(z.File) > 12000 {
		return invalid
	}
	remaining := uint64(2 << 30)
	for _, entry := range z.File {
		rel, ok := strings.CutPrefix(entry.Name, appPrefix)
		if !ok {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > remaining || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\:") {
			return invalid
		}
		remaining -= entry.UncompressedSize64
		for _, part := range strings.Split(rel, "/") {
			if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
				return invalid
			}
		}
		path, err := filepath.Localize(rel)
		if err != nil {
			return invalid
		}
		src, err := entry.Open()
		if err != nil {
			return invalid
		}
		mode := fs.FileMode(0644)
		if rel == "Contents/MacOS/bambu-deck" {
			mode = 0755
		}
		err = writeUpgradeFile(out, path, src, mode)
		src.Close()
		if err != nil {
			return errors.New("解压新版应用失败，请检查可用空间")
		}
		if entry.UncompressedSize64 > 0 {
			delete(required, rel)
		}
	}
	if len(required) != 0 {
		return invalid
	}
	return nil
}

func unpackRelease(z *zip.Reader, out *os.Root, folder string) error {
	exe := "bambu-deck.exe"
	if strings.HasPrefix(folder, "bambu-deck-darwin-") {
		exe = "BambuDeckLauncher.app/Contents/MacOS/bambu-deck"
	}
	required := map[string]bool{exe: true, "static/element-ui/.vite/manifest.json": true, "static/h5/index.html": true}
	if strings.HasPrefix(folder, "bambu-deck-darwin-") {
		required["BambuDeckLauncher.app/Contents/Info.plist"] = true
	}
	invalid := errors.New("更新包目录或文件不符合本平台的发布格式")
	if len(z.File) > 12000 {
		return invalid
	}
	remaining := uint64(2 << 30)
	for _, entry := range z.File {
		rel, ok := strings.CutPrefix(entry.Name, folder+"/")
		if !ok || !entry.Mode().IsRegular() || entry.UncompressedSize64 > remaining || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\:") {
			return invalid
		}
		remaining -= entry.UncompressedSize64
		for _, part := range strings.Split(rel, "/") {
			if strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
				return invalid
			}
		}
		top, _, _ := strings.Cut(rel, "/")
		if strings.EqualFold(top, "data") || strings.EqualFold(top, "logs") {
			return invalid
		}
		path, err := filepath.Localize(rel)
		if err != nil {
			return invalid
		}
		src, err := entry.Open()
		if err != nil {
			return invalid
		}
		mode := fs.FileMode(0644)
		if rel == exe {
			mode = 0755
		}
		err = writeUpgradeFile(out, path, src, mode)
		src.Close()
		if err != nil {
			return errors.New("解压失败，请检查安装包和可用空间")
		}
		if entry.UncompressedSize64 > 0 {
			delete(required, rel)
		}
	}
	if len(required) != 0 {
		return invalid
	}
	return nil
}

func writeUpgradeFile(out *os.Root, name string, src io.Reader, mode fs.FileMode) error {
	if err := out.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	file, err := out.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, src)
	return errors.Join(err, file.Close())
}

// Data stays on the host. Reject links and special files instead of copying
// unrelated paths or leaving the new installation pointing back at the old one.
func copyUpgradeTree(root string, out *os.Root, name string) error {
	src, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Lstat(name)
	if errors.Is(err, os.ErrNotExist) && name == "logs" {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fs.ErrInvalid
	}
	return fs.WalkDir(src.FS(), name, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		local, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return out.MkdirAll(local, 0700)
		}
		if path == name || !d.Type().IsRegular() {
			return fs.ErrInvalid
		}
		file, err := src.Open(local)
		if err != nil {
			return err
		}
		defer file.Close()
		return writeUpgradeFile(out, local, file, 0600)
	})
}
