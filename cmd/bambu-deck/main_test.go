package main

import (
	"net"
	"testing"
)

func TestConfigFromArgsEnvLocal(t *testing.T) {
	t.Setenv("BAMBU_DECK_HOST", "192.168.1.20")
	t.Setenv("BAMBU_DECK_PORT", "9000")
	cfg, err := configFromArgs([]string{"--env=local"})
	if err != nil {
		t.Fatalf("configFromArgs failed: %v", err)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatalf("expected local host, got %q", cfg.Host)
	}
	if cfg.Port != "9000" {
		t.Fatalf("expected env port to remain, got %q", cfg.Port)
	}
}

func TestConfigFromArgsHostOverridesEnvMode(t *testing.T) {
	cfg, err := configFromArgs([]string{"--env=local", "--host=192.168.31.100", "--port=8013"})
	if err != nil {
		t.Fatalf("configFromArgs failed: %v", err)
	}
	if cfg.Host != "192.168.31.100" {
		t.Fatalf("expected explicit host override, got %q", cfg.Host)
	}
	if cfg.Port != "8013" {
		t.Fatalf("expected explicit port override, got %q", cfg.Port)
	}
}

func TestConfigFromArgsRejectsUnknownEnv(t *testing.T) {
	_, err := configFromArgs([]string{"--env=office"})
	if err == nil {
		t.Fatal("expected unknown env to fail")
	}
}

func TestPrivateIPv4(t *testing.T) {
	cases := map[string]bool{
		"10.0.0.1":     true,
		"172.16.0.1":   true,
		"172.31.0.1":   true,
		"172.32.0.1":   false,
		"192.168.1.10": true,
		"8.8.8.8":      false,
	}
	for raw, expected := range cases {
		if got := isPrivateIPv4(net.ParseIP(raw)); got != expected {
			t.Fatalf("isPrivateIPv4(%s)=%v, want %v", raw, got, expected)
		}
	}
}
