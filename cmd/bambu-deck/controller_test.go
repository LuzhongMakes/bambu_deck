package main

import (
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"bambu-deck-go/internal/server"
)

// Run the real service entrypoint in the managed child, not another test runner.
func TestMain(m *testing.M) {
	if os.Getenv("BAMBU_DECK_MANAGED") == "1" && len(os.Args) == 3 && os.Args[1] == "--host=127.0.0.1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestManagedLifecycle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BAMBU_DECK_APP_ROOT", root)
	t.Setenv("DATABASE_PATH", root+"/test.sqlite3")
	t.Setenv("BAMBU_DECK_LOG_PATH", root+"/service.log")
	t.Setenv("GLOBAL_AUTO_REFRESH_ENABLED", "false")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	n := network{"local", ln.Addr().(*net.TCPAddr).Port}
	c := newController(server.ConfigFromEnv())
	defer c.control("quit", network{})
	wait := func(state string) {
		t.Helper()
		end := time.Now().Add(10 * time.Second)
		for time.Now().Before(end) {
			if c.read(-1).State == state {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("expected %s, got %s: %s", state, c.read(-1).State, c.read(-1).Error)
	}
	control := func(action string) {
		t.Helper()
		if e := c.control(action, n); e != nil {
			t.Fatal(e)
		}
	}
	control("apply")
	wait("failed")
	if c.read(-1).Error == "" {
		t.Fatal("port conflict not reported")
	}
	if newController(server.ConfigFromEnv()).read(-1).Network != n {
		t.Fatal("settings lost")
	}
	ln.Close()
	for _, action := range []string{"start", "restart"} {
		control(action)
		wait("running")
		client := http.Client{Timeout: 2 * time.Second}
		res, e := client.Get("http://" + c.read(-1).Address + "/healthz")
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.Status)
		}
	}
	if c.control("apply", network{"local", 70000}) == nil || c.read(-1).State != "running" {
		t.Fatal("invalid port disrupted running service")
	}
	control("stop")
	wait("stopped")
	again, err := net.Listen("tcp", c.read(-1).Address)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}
