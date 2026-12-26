package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"

	"bambu-deck-go/internal/applog"
	"bambu-deck-go/internal/server"
)

func main() {
	if len(os.Args) == 1 && os.Getenv("BAMBU_DECK_NO_BROWSER") != "1" && desktop != nil {
		if err := desktop(); err != nil {
			log.Fatal(err)
		}
		return
	}
	cfg, err := configFromArgs(os.Args[1:])
	if err != nil {
		log.Printf("invalid command line: %v", err)
		os.Exit(2)
	}
	if err := server.EnsureAdmin(&cfg); err != nil {
		log.Fatal(err)
	}
	logPath := strings.TrimSpace(os.Getenv("BAMBU_DECK_LOG_PATH"))
	if logPath == "" {
		logPath = filepath.Join(cfg.AppRoot, "logs", "bambu-deck.log")
	}
	logFile, logErr := applog.Open(logPath, 10*1024*1024, 5)
	if logErr != nil {
		log.Printf("Bambu Deck log file unavailable (%s): %v", logPath, logErr)
	} else {
		defer logFile.Close()
		log.SetOutput(io.MultiWriter(os.Stdout, logFile))
		log.Printf("Bambu Deck log file: %s", logPath)
	}
	srv := server.New(cfg)
	log.Printf("Bambu Deck app root: %s", cfg.AppRoot)
	log.Printf("Bambu Deck resource root: %s", cfg.ResourceRoot)
	log.Printf("Bambu Deck database: %s", cfg.DatabasePath)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	managed := os.Getenv("BAMBU_DECK_MANAGED") == "1"
	if managed {
		// EOF also stops the backend when its launcher exits unexpectedly.
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	}
	if err := srv.ServeContext(ctx, func() {
		log.Printf("Bambu Deck Go backend listening on http://%s", cfg.Addr())
		if managed {
			fmt.Println(readyLine)
		}
	}); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}

var desktop func() error

const readyLine = "BAMBU_DECK_READY"

func configFromArgs(args []string) (server.Config, error) {
	cfg := server.ConfigFromEnv()
	flags := flag.NewFlagSet("bambu-deck", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	mode := flags.String("env", "", "listen mode: local, lan, or public")
	host := flags.String("host", "", "listen host override")
	port := flags.String("port", "", "listen port override")
	if err := flags.Parse(args); err != nil {
		return cfg, err
	}
	if flags.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(*mode) != "" {
		resolvedHost, err := hostForMode(*mode)
		if err != nil {
			return cfg, err
		}
		cfg.Host = resolvedHost
	}
	if strings.TrimSpace(*host) != "" {
		cfg.Host = strings.TrimSpace(*host)
	}
	if strings.TrimSpace(*port) != "" {
		cfg.Port = strings.TrimSpace(*port)
	}
	return cfg, nil
}

func hostForMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "local", "localhost", "本机":
		return "127.0.0.1", nil
	case "lan", "localnet", "局域网":
		return localIPv4(), nil
	case "public", "公网":
		return localIPv4(), nil
	default:
		return "", fmt.Errorf("unsupported --env=%q, expected local, lan, or public", mode)
	}
}

func localIPv4() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	candidates := []net.IP{}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip := ipNet.IP.To4()
			if ip != nil && !ip.IsLoopback() {
				candidates = append(candidates, ip)
			}
		}
	}
	for _, ip := range candidates {
		if isPrivateIPv4(ip) {
			return ip.String()
		}
	}
	if len(candidates) > 0 {
		return candidates[0].String()
	}
	return "127.0.0.1"
}

func isPrivateIPv4(ip net.IP) bool {
	ip = ip.To4()
	if ip == nil {
		return false
	}
	return ip[0] == 10 || (ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) || (ip[0] == 192 && ip[1] == 168)
}
