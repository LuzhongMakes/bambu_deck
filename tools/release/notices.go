package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func notices(env []string) []byte {
	var out bytes.Buffer
	collect := func(name, dir string) {
		fmt.Fprintf(&out, "\n==== %s ====\n", name)
		entries, err := os.ReadDir(dir)
		check(err)
		found := false
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			base, _, _ := strings.Cut(strings.ToLower(e.Name()), ".")
			base, _, _ = strings.Cut(base, "-")
			switch base {
			case "license", "licence", "notice", "copyright", "copying":
				out.Write(read(filepath.Join(dir, e.Name())))
				out.WriteByte('\n')
				found = true
			}
		}
		if !found {
			// Preserve provenance even when npm shipped only a license identifier.
			var pkg struct{ License string }
			if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(data, &pkg) == nil && pkg.License != "" {
				fmt.Fprintf(&out, "Declared in package.json: %s\n", pkg.License)
			}
			fmt.Fprintln(&out, "REVIEW: no top-level license text found")
		}
	}
	collect("Go runtime", runtime.GOROOT())
	cmd := exec.Command("go", "list", "-tags=desktop,production", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}", "./cmd/bambu-deck")
	cmd.Env = env
	b, err := cmd.Output()
	check(err)
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		name, dir, ok := strings.Cut(line, "|")
		if ok && !seen[name] {
			collect(name, dir)
			seen[name] = true
		}
	}
	for _, dir := range []string{"frontend", "frontend_h5"} {
		var lock struct {
			Packages map[string]struct {
				Version string
				Dev     bool
			}
		}
		check(json.Unmarshal(read(filepath.Join(dir, "package-lock.json")), &lock))
		var keys []string
		for k, p := range lock.Packages {
			if !p.Dev && strings.HasPrefix(k, "node_modules/") && filepath.IsLocal(k) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			p := filepath.Join(dir, key)
			if info, err := os.Lstat(p); err == nil && info.IsDir() {
				collect(dir+": "+key+" "+lock.Packages[key].Version, p)
			}
		}
	}
	return out.Bytes()
}
