// Build from the repository root with go run ./tools/release.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"image/png"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/hms"
	"golang.org/x/mod/semver"
)

var documents = []string{"README.md", "CHANGELOG.md", "LICENSE", "THIRD_PARTY_NOTICES.md", "SECURITY.md"}

const localBuilder = "tools/extensions/main.go"

const (
	appBundleName = "BambuDeckLauncher.app"
	appIconSource = "frontend/src/assets/bambu-deck-logo.png"
)

var helpers = []string{"slicer/slicer_worker.py", "slicer/bambu_studio_slice.py"}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func run(dir string, env []string, cmd string, args ...string) {
	c := exec.Command(cmd, args...)
	c.Dir = dir
	c.Env = env
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	check(c.Run())
}
func read(p string) []byte {
	info, err := os.Lstat(p)
	check(err)
	if !info.Mode().IsRegular() {
		panic("invalid file: " + p)
	}
	b, err := os.ReadFile(p)
	check(err)
	return b
}
func write(p string, b []byte) {
	check(os.MkdirAll(filepath.Dir(p), 0755))
	check(os.WriteFile(p, b, 0644))
}
func walk(dir string, visit func(string)) {
	check(filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink: %s", p)
		}
		if d.IsDir() {
			// tools/release is source, unlike generated release directories.
			if p == dir {
				return nil
			}
			switch d.Name() {
			case "node_modules", "dist", "build", "coverage", "__pycache__", ".git", "data", "logs", "release":
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != ".DS_Store" {
			visit(p)
		}
		return nil
	}))
}
func archive(work, name string, files []string, base string) {
	file := filepath.Join(work, name+".zip")
	out, err := os.Create(file)
	check(err)
	defer out.Close()
	z := zip.NewWriter(out)
	for _, p := range files {
		rel, err := filepath.Rel(base, p)
		check(err)
		if !filepath.IsLocal(rel) {
			panic(rel)
		}
		info, err := os.Lstat(p)
		check(err)
		h, err := zip.FileInfoHeader(info)
		check(err)
		h.Name = filepath.ToSlash(filepath.Join(filepath.Base(base), rel))
		h.Method = zip.Deflate
		if base == "." {
			h.Name = "bambu-deck/" + filepath.ToSlash(rel)
		}
		w, err := z.CreateHeader(h)
		check(err)
		_, err = w.Write(read(p))
		check(err)
	}
	check(z.Close())
	check(out.Close())
	target := filepath.Join("release", name+".zip")
	check(os.Rename(file, target))
	sum := sha256.Sum256(read(target))
	write(target+".sha256", []byte(fmt.Sprintf("%x  %s\n", sum, filepath.Base(target))))
	log.Print(target)
}

func publishReleaseFile(workPath, target string) {
	check(os.MkdirAll(filepath.Dir(target), 0755))
	check(os.Rename(workPath, target))
	sum := sha256.Sum256(read(target))
	write(target+".sha256", []byte(fmt.Sprintf("%x  %s\n", sum, filepath.Base(target))))
	log.Print(target)
}
func screenshotFiles() []string {
	var files []string
	for _, m := range regexp.MustCompile(`!\[[^\]]*\]\((docs/screenshots/[^)]+\.png)\)`).FindAllStringSubmatch(string(read("README.md")), -1) {
		p := m[1]
		if filepath.ToSlash(filepath.Clean(p)) != p || filepath.Dir(filepath.FromSlash(p)) != filepath.FromSlash("docs/screenshots") {
			panic(p)
		}
		if _, err := png.Decode(bytes.NewReader(read(p))); err != nil {
			panic(fmt.Errorf("README image %s: %w", p, err))
		}
		files = append(files, p)
	}
	if len(files) < 4 {
		panic("README: expected Web, models, AI and H5 screenshots in Markdown")
	}
	return files
}
func source(work string) {
	screenshotFiles()
	files := append([]string{".gitignore", ".gitattributes", "AGENTS.md", "CONTRIBUTING.md", "go.mod", "go.sum", "static/favicon.png"}, documents...)
	files = append(files, helpers...)
	files = append(files, localBuilder, "tools/extensions/main_test.go", "slicer/test_slicer_worker.py")
	allowed := regexp.MustCompile("[.](go|md|ts|mjs|js|json|html|css|scss|vue|png|svg|plist)$")
	for _, dir := range []string{"cmd", "internal", "tools/release", "frontend", "frontend_h5", "docs", "hms"} {
		walk(dir, func(p string) {
			if allowed.MatchString(p) && !strings.HasPrefix(filepath.ToSlash(p), "cmd/bambu-deck/panel/") && !strings.HasPrefix(filepath.Base(p), ".") {
				files = append(files, p)
			}
		})
	}
	private := regexp.MustCompile("(?i)-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|sk-[a-z0-9_-]{24,}|open[.]feishu[.]cn/open-apis/bot/v2/hook/[a-f0-9-]{32,}|/(Users|home)/[a-z0-9_.-]+/|[a-z]:\\\\Users\\\\[a-z0-9_.-]+\\\\|\\b(01P|030)[A-Z0-9]{12}\\b|(BambuClient|token|api[_-]?key|password|access_code)[\"']?\\s*[:=(]\\s*[\"'][a-z0-9_./+=-]{24,}")
	for _, p := range files {
		if private.Match(read(p)) {
			panic("review private data: " + p)
		}
	}
	archive(work, "bambu-deck-source", files, ".")
}
func build(work, target, arch, version string) {
	name := "bambu-deck-" + target + "-" + arch
	root := filepath.Join(work, name)
	env := append(os.Environ(), "GOOS="+target, "GOARCH="+arch)
	flags := "-s -w -X main.buildTime=" + time.Now().UTC().Format(time.RFC3339)
	if version != "" {
		flags += " -X main.releaseVersion=" + version
	}
	dest := filepath.Join(root, "bambu-deck.exe")
	app := ""
	if target == "darwin" {
		env = append(env, "CGO_ENABLED=1")
		app = filepath.Join(root, appBundleName)
		dest = filepath.Join(app, "Contents", "MacOS", "bambu-deck")
		plist := read("tools/release/Info.plist")
		if version != "" {
			numeric := strings.FieldsFunc(version, func(r rune) bool { return r == '-' || r == '+' })[0]
			plist = regexp.MustCompile(`(<key>CFBundleShortVersionString</key><string>)[^<]+`).ReplaceAll(plist, []byte("${1}"+numeric))
		}
		write(filepath.Join(app, "Contents", "Info.plist"), plist)
	} else {
		env = append(env, "CGO_ENABLED=0")
		flags += " -H=windowsgui"
	}
	run(".", env, "go", "build", "-tags=desktop,production", "-trimpath", "-buildvcs=false", "-ldflags="+flags, "-o", dest, "./cmd/bambu-deck")
	for _, p := range append(append([]string{"static/favicon.png", localBuilder, "docs/local-extensions.md", "docs/hms.md", "docs/macos.md", hms.SourcePath}, documents...), helpers...) {
		write(filepath.Join(root, p), read(p))
	}
	copyWebAssets(root)
	for _, p := range []string{"static/element-ui/.vite/manifest.json", "static/h5/index.html"} {
		if len(read(filepath.Join(root, p))) == 0 {
			panic(p)
		}
	}
	// Include the README's local references in the desktop archives.
	for _, p := range []string{
		"CONTRIBUTING.md", "docs/README.md", "docs/api-reference.md", "docs/releasing.md",
		"docs/webhook.md", "docs/hms.md", "docs/macos.md",
		"docs/mcp/README.md", "docs/mcp/state.md", "docs/mcp/tools.md", "docs/mcp/execution.md",
	} {
		write(filepath.Join(root, p), read(p))
	}
	for _, p := range screenshotFiles() {
		write(filepath.Join(root, p), read(p))
	}
	dependencyNotices := notices(env)
	write(filepath.Join(root, "DEPENDENCY_LICENSES.txt"), dependencyNotices)
	if target == "darwin" {
		resources := filepath.Join(app, "Contents", "Resources")
		copyWebAssets(resources)
		for _, p := range append([]string{hms.SourcePath}, helpers...) {
			write(filepath.Join(resources, p), read(p))
		}
		write(filepath.Join(resources, "DEPENDENCY_LICENSES.txt"), dependencyNotices)
		buildMacIcon(work, name, resources)
		run(".", nil, "codesign", "--force", "--deep", "--sign", "-", app)
	}
	var files []string
	walk(root, func(p string) { files = append(files, p) })
	archive(work, name, files, root)
	if target == "darwin" {
		packageMac(work, name, app, arch, version)
	}
}

func copyWebAssets(base string) {
	write(filepath.Join(base, "static", "favicon.png"), read("static/favicon.png"))
	assets := regexp.MustCompile("[.](js|css|html|svg|woff2?|ttf|png|jpg|webp|ico)$")
	for _, dir := range []string{"static/element-ui", "static/h5"} {
		walk(dir, func(p string) {
			if assets.MatchString(p) || filepath.ToSlash(p) == "static/element-ui/.vite/manifest.json" {
				write(filepath.Join(base, p), read(p))
			}
		})
	}
}

func buildMacIcon(work, name, resources string) {
	iconset := filepath.Join(work, name+".iconset")
	check(os.MkdirAll(iconset, 0o700))
	defer os.RemoveAll(iconset)
	for _, icon := range []struct {
		name string
		size int
	}{
		{"icon_16x16.png", 16}, {"icon_16x16@2x.png", 32},
		{"icon_32x32.png", 32}, {"icon_32x32@2x.png", 64},
		{"icon_128x128.png", 128}, {"icon_128x128@2x.png", 256},
		{"icon_256x256.png", 256}, {"icon_256x256@2x.png", 512},
		{"icon_512x512.png", 512}, {"icon_512x512@2x.png", 1024},
	} {
		size := strconv.Itoa(icon.size)
		run(".", nil, "sips", "-z", size, size, appIconSource, "--out", filepath.Join(iconset, icon.name))
	}
	run(".", nil, "iconutil", "-c", "icns", iconset, "-o", filepath.Join(resources, "AppIcon.icns"))
}

func packageMac(work, name, app, arch, version string) {
	dmgStage := filepath.Join(work, name+"-dmg")
	check(os.MkdirAll(dmgStage, 0o755))
	run(".", nil, "ditto", app, filepath.Join(dmgStage, appBundleName))
	check(os.Symlink("/Applications", filepath.Join(dmgStage, "Applications")))
	dmgWork := filepath.Join(work, name+".dmg")
	run(".", nil, "hdiutil", "create", "-quiet", "-ov", "-format", "UDZO", "-volname", "Bambu Deck "+arch, "-srcfolder", dmgStage, dmgWork)
	publishReleaseFile(dmgWork, filepath.Join("release", name+".dmg"))

	pkgRoot := filepath.Join(work, name+"-pkg", "root")
	check(os.MkdirAll(pkgRoot, 0o755))
	run(".", nil, "ditto", app, filepath.Join(pkgRoot, appBundleName))
	pkgWork := filepath.Join(work, name+".pkg")
	run(".", nil, "pkgbuild", "--root", pkgRoot, "--identifier", "cn.bambudeck.go-launcher",
		"--version", pkgVersion(version), "--install-location", "/Applications", pkgWork)
	publishReleaseFile(pkgWork, filepath.Join("release", name+".pkg"))
}

func pkgVersion(version string) string {
	numeric := "1.0.0"
	if version != "" {
		numeric = strings.FieldsFunc(version, func(r rune) bool { return r == '-' || r == '+' })[0]
	}
	buildNumber := "0"
	if match := regexp.MustCompile(`<key>CFBundleVersion</key><string>([0-9]+)</string>`).FindSubmatch(read("tools/release/Info.plist")); len(match) > 1 {
		buildNumber = string(match[1])
	}
	if buildNumber == "" || buildNumber == "0" {
		return numeric
	}
	return numeric + "." + buildNumber
}

func publishHMSManifest(version string) {
	data := read(hms.SourcePath)
	manifest, err := hms.Parse(data)
	if err != nil {
		log.Fatalf("%s: %v", hms.SourcePath, err)
	}
	if version != "" && manifest.Version != "v"+strings.TrimPrefix(version, "v") {
		log.Fatalf("%s 版本 %s 与发布版本 v%s 不一致", hms.SourcePath, manifest.Version, strings.TrimPrefix(version, "v"))
	}
	target := filepath.Join("release", hms.AssetName)
	write(target, data)
	sum := sha256.Sum256(data)
	write(target+".sha256", []byte(fmt.Sprintf("%x  %s\n", sum, hms.AssetName)))
	log.Print(target)
}

func main() {
	ui := flag.Bool("ui-only", false, "build Web and H5 only")
	src := flag.Bool("source-only", false, "create clean source archive only")
	tag := flag.String("version", "", "release tag, for example v1.0.0-rc.3")
	flag.Parse()
	version := strings.TrimPrefix(*tag, "v")
	if *tag != "" && (!regexp.MustCompile(`^\d+\.\d+\.\d+([-+]|$)`).MatchString(version) || !semver.IsValid("v"+version)) {
		log.Fatal("invalid full release version")
	}
	check(os.MkdirAll("release", 0755))
	work, err := os.MkdirTemp("release", ".stage-")
	check(err)
	defer os.RemoveAll(work)
	if *src {
		source(work)
		return
	}
	for _, v := range [][2]string{{"frontend", "build"}, {"frontend_h5", "build:h5"}} {
		dir := v[0]
		if _, err := os.Stat(filepath.Join(dir, "node_modules")); os.IsNotExist(err) {
			run(dir, nil, "npm", "ci")
		}
		if dir == "frontend_h5" {
			run(dir, nil, "npm", "run", "typecheck")
		}
		run(dir, nil, "npm", "run", v[1])
	}
	if *ui {
		return
	}
	run("frontend", nil, "npm", "run", "build:launcher")
	write("cmd/bambu-deck/panel/favicon.png", read("static/favicon.png"))
	source(work)
	publishHMSManifest(version)
	if runtime.GOOS == "darwin" {
		// Ship both Apple Silicon and Intel launchers regardless of the build host.
		build(work, "darwin", "arm64", version)
		build(work, "darwin", "amd64", version)
	}
	build(work, "windows", "amd64", version)
}
