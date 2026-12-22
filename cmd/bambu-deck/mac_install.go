package main

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only the Cocoa desktop build installs a picker. The CLI and Windows never
// prompt. Don't try to recover paths with private APIs or search user folders.
var pickInstallFolder func(string) string

func translocated(root string) bool {
	return strings.Contains(filepath.ToSlash(filepath.Clean(root))+"/", "/AppTranslocation/")
}

func resolveMacInstall(root, exe string, pick func(string) string) string {
	if !strings.HasSuffix(filepath.ToSlash(exe), ".app/Contents/MacOS/bambu-deck") {
		return root
	}
	problem := "macOS 正从临时只读目录运行 Bambu Deck。"
	if !translocated(root) {
		problem = checkMacInstall(root, exe)
		if problem == "" {
			return root
		}
	}
	for {
		choice := pick(problem)
		if choice == "" {
			return ""
		}
		real, err := filepath.EvalSymlinks(choice)
		if err != nil || !filepath.IsAbs(real) || translocated(real) {
			problem = "无法使用此目录，请选择原始解压位置。"
			continue
		}
		if problem = checkMacInstall(real, exe); problem == "" {
			return real
		}
	}
}

func checkMacInstall(root, exe string) string {
	for _, name := range []string{"static/element-ui/.vite/manifest.json", "static/h5/index.html", "slicer/slicer_worker.py", "slicer/bambu_studio_slice.py"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return "找不到完整的网页或切片文件，请完整解压安装包。"
		}
	}
	candidate := filepath.Join(root, "BambuDeckLauncher.app", "Contents", "MacOS", "bambu-deck")
	if root != filepath.Clean(filepath.Join(filepath.Dir(exe), "../../..")) && !sameLauncher(exe, candidate) {
		return "启动器不匹配，请选择当前版本的解压目录，不能选择旧版。"
	}
	for _, dir := range []string{"data", "logs"} {
		path := filepath.Join(root, dir)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			path = root
		}
		probe, err := os.CreateTemp(path, ".bambu-write-*")
		if err != nil {
			return "无法写入 " + dir + "，请把完整解压目录复制到可写的位置。"
		}
		probe.Close()
		if os.Remove(probe.Name()) != nil {
			return "无法清理写入测试文件，请选择可写的目录。"
		}
	}
	return ""
}

func sameLauncher(a, b string) bool {
	digest := func(path string) ([32]byte, error) {
		var sum [32]byte
		file, err := os.Open(path)
		if err != nil {
			return sum, err
		}
		defer file.Close()
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		hash.Sum(sum[:0])
		return sum, err
	}
	info, err := os.Lstat(b)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	first, err := digest(a)
	if err != nil {
		return false
	}
	second, err := digest(b)
	return err == nil && first == second
}
