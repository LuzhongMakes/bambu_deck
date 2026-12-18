package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// EnsureAdmin only initializes a fresh installation. Never replace an operator's configuration.
func EnsureAdmin(cfg *Config) error {
	if !cfg.AuthEnabled || cfg.AuthPasswordHash != "" {
		return nil
	}
	dir := filepath.Join(cfg.AppRoot, "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	password := rand.Text()
	salt := make([]byte, 16)
	rand.Read(salt)
	hash := pbkdf2Key([]byte(password), salt, 600000, 32, sha256.New)
	encoded := fmt.Sprintf("pbkdf2_sha256$600000$%s$%s", base64.RawURLEncoding.EncodeToString(salt), base64.RawURLEncoding.EncodeToString(hash))
	path := filepath.Join(dir, ".env")
	config, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("请检查 data/.env 的 AUTH_PASSWORD_HASH 配置: %w", err)
	}
	defer config.Close()
	initial := filepath.Join(dir, "initial-password.txt")
	f, err := os.OpenFile(initial, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		os.Remove(path)
		return err
	}
	defer f.Close()
	if _, err = fmt.Fprintln(f, password); err == nil {
		_, err = fmt.Fprintln(config, "AUTH_PASSWORD_HASH="+encoded)
	}
	if err != nil {
		os.Remove(path)
		os.Remove(initial)
		return err
	}
	cfg.AuthPasswordHash = encoded
	log.Print("首次启动：请读取 data/initial-password.txt，妥善保存密码后删除该文件。")
	return nil
}
