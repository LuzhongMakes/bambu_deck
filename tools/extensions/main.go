// Standalone, local-only extension builder. Requires no Go modules outside stdlib.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var join = filepath.Join

const windows = runtime.GOOS == "windows"

func file(path string) bool { s, e := os.Stat(path); return e == nil && s.Mode().IsRegular() }
func first(paths ...string) string {
	for _, p := range paths {
		if file(p) {
			return p
		}
	}
	return ""
}
func program(name string) string {
	if windows {
		return name + ".exe"
	}
	return name
}
func command(dir, bin string, args ...string) error {
	c := exec.Command(bin, args...)
	c.Dir = dir
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	c.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	return c.Run()
}

func plugin() string {
	override := os.Getenv("CLOUD_PRINT_PLUGIN_PATH")
	if windows {
		return first(override, join(os.Getenv("APPDATA"), "BambuStudio", "plugins", "bambu_networking.dll"), join(os.Getenv("ProgramFiles"), "Bambu Studio", "plugins", "bambu_networking.dll"))
	}
	home, _ := os.UserHomeDir()
	return first(override, join(home, "Library", "Application Support", "BambuStudio", "plugins", "libbambu_networking.dylib"))
}
func sslRoot() string {
	paths := []string{os.Getenv("OPENSSL_ROOT_DIR"), os.Getenv("OPENSSL_PREFIX")}
	if windows {
		for _, p := range []string{"OpenSSL-Win64", "OpenSSL"} {
			paths = append(paths, join(os.Getenv("ProgramFiles"), p))
		}
	} else {
		paths = append(paths, "/opt/homebrew/opt/openssl@3", "/usr/local/opt/openssl@3")
	}
	for _, p := range paths {
		if p != "" && file(join(p, "include", "openssl", "ssl.h")) {
			return p
		}
	}
	return ""
}

type build struct {
	src, app, py, ssl string
	kinds             []string
	replace           bool
}

func (b build) check() error {
	var missing []error
	need := func(ok bool, label string) {
		if !ok {
			missing = append(missing, fmt.Errorf("缺少 %s", label))
		}
	}
	tool := func(name string) { _, e := exec.LookPath(name); need(e == nil, name) }
	for _, k := range b.kinds {
		fmt.Println("检查", k)
		if k == "cloud-print" {
			need(file(join(b.src, "cloud_print_bridge.cpp")), "cloud_print_bridge.cpp（本地自研源码）")
			need(plugin() != "", "本机 Bambu Studio 网络插件，请在 Studio 中安装或设置 CLOUD_PRINT_PLUGIN_PATH")
			if !windows {
				tool("clang++")
			}
		} else {
			for _, p := range []string{"cloud_camera_native_bridge.py", "cloud_camera_native/dtls_pipe.c", "cloud_camera_native/probe_kalay_av.py", "cloud_camera_native/probe_kalay_dtls.py", "cloud_camera_native/probe_kalay_relay.py", "cloud_camera_native/kalay_codec.py", "cloud_camera_native/kalay_control.py", "cloud_camera_native/kalay_relay.py"} {
				need(file(join(b.src, p)), p)
			}
			need(b.ssl != "", "OpenSSL 3 开发文件，请设置 OPENSSL_ROOT_DIR")
			need(exec.Command(b.py, "-I", "-B", "-m", "PyInstaller", "--version").Run() == nil, "可用的 Python 和 PyInstaller，请设置 PYTHON_BIN")
			if !windows {
				tool("cc")
			}
		}
	}
	if windows {
		tool("cl")
	} else {
		tool("codesign")
	}
	return errors.Join(missing...)
}

func (b build) compile(work, k string) error {
	dir := join(work, k)
	if e := os.Mkdir(dir, 0700); e != nil {
		return e
	}
	bin := join(dir, program(k+"-bridge"))
	if k == "cloud-print" {
		src := join(b.src, "cloud_print_bridge.cpp")
		if windows {
			return command(work, "cl", "/nologo", "/std:c++17", "/EHsc", "/O2", "/Fe:"+bin, src)
		}
		if e := command(work, "clang++", "-std=c++17", "-O2", src, "-o", bin); e != nil {
			return e
		}
		return command(work, "codesign", "--force", "--sign", "-", bin)
	}
	native := join(b.src, "cloud_camera_native")
	if e := command(work, b.py, "-I", "-B", "-m", "PyInstaller", "--onefile", "--noupx", "--log-level", "WARN", "--name", "cloud-camera-bridge", "--paths", native, "--distpath", dir, "--workpath", join(work, "temp"), "--specpath", work, join(b.src, "cloud_camera_native_bridge.py")); e != nil {
		return e
	}
	helper := join(dir, program("dtls-pipe"))
	lib := join(b.ssl, "lib")
	inc := join(b.ssl, "include")
	src := join(native, "dtls_pipe.c")
	if windows {
		if nested := join(lib, "VC", "x64", "MD"); file(join(nested, "libssl.lib")) {
			lib = nested
		}
		for _, dll := range []string{"libssl-3", "libcrypto-3"} {
			if first(join(b.ssl, "bin", dll+"-x64.dll"), join(b.ssl, "bin", dll+".dll")) == "" {
				return fmt.Errorf("缺少 %s 运行库", dll)
			}
			if _, e := exec.LookPath(dll + "-x64.dll"); e != nil {
				if _, e = exec.LookPath(dll + ".dll"); e != nil {
					return fmt.Errorf("请将 %s 加入系统 PATH 后重启启动器", join(b.ssl, "bin"))
				}
			}
		}
		return command(work, "cl", "/nologo", "/O2", "/D_CRT_SECURE_NO_WARNINGS", "/I"+inc, src, "/Fe:"+helper, "/link", "/LIBPATH:"+lib, "libssl.lib", "libcrypto.lib", "ws2_32.lib", "crypt32.lib")
	}
	if e := command(work, "cc", "-O2", "-I"+inc, src, "-L"+lib, "-Wl,-rpath,"+lib, "-lssl", "-lcrypto", "-o", helper); e != nil {
		return e
	}
	return command(work, "codesign", "--force", "--sign", "-", helper)
}

// Only swap directories produced by this tool. Keep prior builds available for rollback.
func (b build) install(work string) error {
	var swapped []string
	previous, e := os.MkdirTemp(b.app, ".extensions-backup-")
	if e != nil {
		return e
	}
	defer os.Remove(previous)
	undo := func(err error) error {
		for i := len(swapped) - 1; i >= 0; i-- {
			k := swapped[i]
			if e := os.Rename(join(b.app, k), join(work, k)); e != nil {
				err = errors.Join(err, e)
				continue
			}
			if _, e := os.Stat(join(previous, k)); e == nil {
				err = errors.Join(err, os.Rename(join(previous, k), join(b.app, k)))
			}
		}
		return err
	}
	for _, k := range b.kinds {
		target := join(b.app, k)
		old := join(previous, k)
		if info, e := os.Lstat(target); e == nil {
			if !b.replace || !info.IsDir() || !file(join(target, ".deck-local")) {
				return undo(fmt.Errorf("保留已有目录 %s；仅支持用 -replace 更新本工具生成的目录", target))
			}
			if e = os.Rename(target, old); e != nil {
				return undo(e)
			}
			fmt.Println("上个版本备份:", old)
		} else if !os.IsNotExist(e) {
			return undo(e)
		}
		if e := os.Rename(join(work, k), target); e != nil {
			if _, exists := os.Stat(old); exists == nil {
				e = errors.Join(e, os.Rename(old, target))
			}
			return undo(e)
		}
		swapped = append(swapped, k)
	}
	return nil
}
func run() error {
	src := flag.String("src", os.Getenv("BAMBU_DECK_EXTENSION_SOURCE"), "本地自研源码目录（含 scripts 或直接指向 scripts）")
	app := flag.String("app", ".", "已解压的 Bambu Deck 目录")
	kind := flag.String("kind", "all", "print / camera / all")
	check := flag.Bool("check", false, "只检查构建依赖")
	replace := flag.Bool("replace", false, "备份并替换由本工具生成的扩展")
	flag.Parse()
	if !windows && runtime.GOOS != "darwin" {
		return errors.New("仅支持 macOS 和 Windows 本机编译")
	}
	if *src == "" || flag.NArg() != 0 {
		return errors.New("请用 -src 指定可信的本地自研源码目录；仅安装 Studio 不包含桥接源码")
	}
	root, e := filepath.Abs(*src)
	if e != nil {
		return e
	}
	if s, e := os.Stat(join(root, "scripts")); e == nil && s.IsDir() {
		root = join(root, "scripts")
	}
	dest, e := filepath.Abs(*app)
	if e != nil {
		return e
	}
	b := build{src: root, app: dest, py: os.Getenv("PYTHON_BIN"), ssl: sslRoot(), replace: *replace}
	if b.py == "" {
		b.py = "python3"
		if windows {
			b.py = "python"
		}
	} else if strings.ContainsAny(b.py, "/\\") {
		b.py, e = filepath.Abs(b.py)
		if e != nil {
			return e
		}
	}
	switch *kind {
	case "all":
		b.kinds = []string{"cloud-print", "cloud-camera"}
	case "print", "camera":
		b.kinds = []string{"cloud-" + *kind}
	default:
		return errors.New("-kind 仅支持 all、print、camera")
	}
	if e = b.check(); e != nil {
		return e
	}
	if *check {
		fmt.Println("本机依赖初检通过")
		return nil
	}
	launcher := join(dest, "BambuDeckLauncher.app", "Contents", "MacOS", "bambu-deck")
	if windows {
		launcher = join(dest, "bambu-deck.exe")
	}
	if !file(launcher) {
		return errors.New("-app 必须是解压后含启动器的目录")
	}
	work, e := os.MkdirTemp(dest, ".extensions-build-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(work)
	for _, k := range b.kinds {
		fmt.Println("本机编译", k)
		if e = b.compile(work, k); e != nil {
			return fmt.Errorf("%s: %w", k, e)
		}
		if !file(join(work, k, program(k+"-bridge"))) {
			return fmt.Errorf("%s 未生成", k)
		}
		if e = os.WriteFile(join(work, k, ".deck-local"), []byte(runtime.GOOS+"/"+runtime.GOARCH+"\n"), 0600); e != nil {
			return e
		}
	}
	if e = b.install(work); e != nil {
		return e
	}
	fmt.Println("本地扩展已生成，请重启 Bambu Deck 服务：", dest)
	return nil
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
