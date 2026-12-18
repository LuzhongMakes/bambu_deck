package printers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	pathpkg "path"
	"sort"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

type StorageFile struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type StorageTransport interface {
	Scan(ctx context.Context, printer Printer, source string) ([]StorageFile, error)
	Download(ctx context.Context, printer Printer, path string) ([]byte, error)
	UploadCache(ctx context.Context, printer Printer, filename string, data []byte) (StorageFile, error)
	DeleteCache(ctx context.Context, printer Printer, path string) error
}

type LocalStorageTransport struct {
	Timeout time.Duration
}

func NewLocalStorageTransport() *LocalStorageTransport {
	return &LocalStorageTransport{Timeout: 30 * time.Second}
}

func (t *LocalStorageTransport) Scan(ctx context.Context, printer Printer, source string) ([]StorageFile, error) {
	connection, err := t.connect(ctx, printer)
	if err != nil {
		return nil, err
	}
	defer connection.Quit()
	roots := []string{"cache"}
	skipCache := false
	if strings.EqualFold(strings.TrimSpace(source), "sd") {
		roots = []string{".", "sdcard"}
		skipCache = true
	}
	seenFiles := map[string]struct{}{}
	visitedDirs := map[string]struct{}{}
	files := []StorageFile{}
	for _, root := range roots {
		if err := t.scanDir(ctx, connection, root, skipCache, 0, visitedDirs, seenFiles, &files); err != nil && root != "sdcard" {
			return nil, err
		}
	}
	sort.SliceStable(files, func(left int, right int) bool { return files[left].Modified > files[right].Modified })
	return files, nil
}

func (t *LocalStorageTransport) Download(ctx context.Context, printer Printer, path string) ([]byte, error) {
	cleanPath, err := safeStoragePath(path)
	if err != nil {
		return nil, err
	}
	connection, err := t.connect(ctx, printer)
	if err != nil {
		return nil, err
	}
	defer connection.Quit()
	response, err := connection.Retr(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("FTPS 下载失败: %w", err)
	}
	defer response.Close()
	data, err := io.ReadAll(io.LimitReader(response, 512*1024*1024+1))
	if err != nil {
		return nil, fmt.Errorf("读取存储卡文件失败: %w", err)
	}
	if len(data) > 512*1024*1024 {
		return nil, fmt.Errorf("存储卡文件超过 512MB 限制")
	}
	return data, nil
}

func (t *LocalStorageTransport) UploadCache(ctx context.Context, printer Printer, filename string, data []byte) (StorageFile, error) {
	cleanName := pathpkg.Base(strings.TrimSpace(strings.ReplaceAll(filename, "\\", "/")))
	if cleanName == "." || cleanName == "" || !strings.HasSuffix(strings.ToLower(cleanName), ".3mf") {
		return StorageFile{}, fmt.Errorf("只支持上传 .3mf 文件")
	}
	if len(data) == 0 {
		return StorageFile{}, fmt.Errorf("上传文件为空")
	}
	connection, err := t.connect(ctx, printer)
	if err != nil {
		return StorageFile{}, err
	}
	defer connection.Quit()
	_ = connection.MakeDir("cache")
	target := "cache/" + cleanName
	if err := connection.Stor(target, bytes.NewReader(data)); err != nil {
		return StorageFile{}, fmt.Errorf("FTPS 上传失败: %w", err)
	}
	return StorageFile{Path: target, Name: cleanName, Kind: "3mf", Size: int64(len(data))}, nil
}

func (t *LocalStorageTransport) DeleteCache(ctx context.Context, printer Printer, path string) error {
	cleanPath, err := safeStoragePath(path)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cleanPath, "cache/") || !strings.HasSuffix(strings.ToLower(cleanPath), ".3mf") {
		return fmt.Errorf("只允许删除 cache 目录中的 .3mf 模型文件")
	}
	connection, err := t.connect(ctx, printer)
	if err != nil {
		return err
	}
	defer connection.Quit()
	if err := connection.Delete(cleanPath); err != nil {
		return fmt.Errorf("FTPS 删除失败: %w", err)
	}
	return nil
}

func (t *LocalStorageTransport) scanDir(ctx context.Context, connection *ftp.ServerConn, directory string, skipCache bool, depth int, visited map[string]struct{}, seen map[string]struct{}, files *[]StorageFile) error {
	if depth > 32 {
		return nil
	}
	cleanDir := strings.TrimPrefix(pathpkg.Clean("/"+directory), "/")
	if cleanDir == "" {
		cleanDir = "."
	}
	if skipCache && (cleanDir == "cache" || strings.HasPrefix(cleanDir, "cache/")) {
		return nil
	}
	if _, exists := visited[cleanDir]; exists {
		return nil
	}
	visited[cleanDir] = struct{}{}
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := connection.List(cleanDir)
	if err != nil && len(entries) == 0 {
		fallbackErr := t.scanNameList(ctx, connection, cleanDir, skipCache, depth, visited, seen, files)
		if fallbackErr == nil {
			return nil
		}
		return fallbackErr
	}
	if err != nil && !onlyWrappedEOF(err) {
		return fmt.Errorf("FTPS 扫描目录 %s 失败: %s", cleanDir, compactWrappedError(err))
	}
	for _, entry := range entries {
		if entry == nil || entry.Name == "." || entry.Name == ".." {
			continue
		}
		fullPath := pathpkg.Join(cleanDir, entry.Name)
		fullPath = strings.TrimPrefix(fullPath, "./")
		if skipCache && (fullPath == "cache" || strings.HasPrefix(fullPath, "cache/")) {
			continue
		}
		if entry.Type == ftp.EntryTypeFolder {
			_ = t.scanDir(ctx, connection, fullPath, skipCache, depth+1, visited, seen, files)
			continue
		}
		if entry.Type != ftp.EntryTypeFile || !strings.HasSuffix(strings.ToLower(fullPath), ".3mf") {
			continue
		}
		if _, exists := seen[fullPath]; exists {
			continue
		}
		seen[fullPath] = struct{}{}
		modified := ""
		if !entry.Time.IsZero() {
			modified = entry.Time.UTC().Format(time.RFC3339)
		}
		*files = append(*files, StorageFile{Path: fullPath, Name: pathpkg.Base(fullPath), Kind: "3mf", Size: int64(entry.Size), Modified: modified})
	}
	return nil
}

func (t *LocalStorageTransport) scanNameList(ctx context.Context, connection *ftp.ServerConn, directory string, skipCache bool, depth int, visited map[string]struct{}, seen map[string]struct{}, files *[]StorageFile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	names, err := connection.NameList(directory)
	if err != nil && !onlyWrappedEOF(err) {
		return fmt.Errorf("FTPS NLST 目录 %s 失败: %s", directory, compactWrappedError(err))
	}
	if err != nil && len(names) == 0 {
		return fmt.Errorf("FTPS NLST 目录 %s 未返回目录项: %s", directory, compactWrappedError(err))
	}
	for _, name := range names {
		fullPath := storageNameListPath(directory, name)
		if fullPath == "" || fullPath == directory || fullPath == "." {
			continue
		}
		if skipCache && (fullPath == "cache" || strings.HasPrefix(fullPath, "cache/")) {
			continue
		}
		if strings.HasSuffix(strings.ToLower(fullPath), ".3mf") {
			if _, exists := seen[fullPath]; exists {
				continue
			}
			seen[fullPath] = struct{}{}
			*files = append(*files, StorageFile{Path: fullPath, Name: pathpkg.Base(fullPath), Kind: "3mf"})
			continue
		}
		if depth < 32 {
			_ = t.scanDir(ctx, connection, fullPath, skipCache, depth+1, visited, seen, files)
		}
	}
	return nil
}

func storageNameListPath(directory string, name string) string {
	cleanDir := strings.TrimPrefix(pathpkg.Clean("/"+directory), "/")
	cleanName := strings.TrimPrefix(pathpkg.Clean("/"+strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))), "/")
	if cleanName == "" || cleanName == "." {
		return ""
	}
	if cleanDir == "" || cleanDir == "." || cleanName == cleanDir || strings.HasPrefix(cleanName, cleanDir+"/") {
		return cleanName
	}
	return pathpkg.Join(cleanDir, cleanName)
}

type wrappedErrors interface {
	WrappedErrors() []error
}

func onlyWrappedEOF(err error) bool {
	if err == nil {
		return false
	}
	if wrapped, ok := err.(wrappedErrors); ok {
		errorsList := wrapped.WrappedErrors()
		if len(errorsList) == 0 {
			return false
		}
		for _, item := range errorsList {
			if !onlyWrappedEOF(item) {
				return false
			}
		}
		return true
	}
	return errors.Is(err, io.EOF)
}

func compactWrappedError(err error) string {
	if err == nil {
		return "未知错误"
	}
	if wrapped, ok := err.(wrappedErrors); ok {
		parts := make([]string, 0, len(wrapped.WrappedErrors()))
		seen := map[string]struct{}{}
		for _, item := range wrapped.WrappedErrors() {
			message := compactWrappedError(item)
			if message == "" {
				continue
			}
			if _, exists := seen[message]; exists {
				continue
			}
			seen[message] = struct{}{}
			parts = append(parts, message)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "；")
		}
	}
	return strings.TrimSpace(err.Error())
}

func (t *LocalStorageTransport) connect(ctx context.Context, printer Printer) (*ftp.ServerConn, error) {
	if strings.TrimSpace(printer.Host) == "" {
		return nil, fmt.Errorf("缺少打印机 IP")
	}
	if strings.TrimSpace(printer.AccessCode) == "" {
		return nil, fmt.Errorf("缺少 Access Code")
	}
	timeout := durationOr(t.Timeout, 30*time.Second)
	connectCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		connectCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	connection, err := ftp.Dial(net.JoinHostPort(printer.Host, "990"), ftp.DialWithContext(connectCtx), ftp.DialWithTimeout(timeout), ftp.DialWithTLS(localTLSConfig()))
	if err != nil {
		return nil, fmt.Errorf("FTPS 连接失败: %w", err)
	}
	if err := connection.Login("bblp", printer.AccessCode); err != nil {
		_ = connection.Quit()
		return nil, fmt.Errorf("FTPS 登录失败: %w", err)
	}
	return connection, nil
}

func safeStoragePath(value string) (string, error) {
	raw := strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if raw == "" || strings.Contains(raw, "\x00") {
		return "", fmt.Errorf("存储卡路径为空")
	}
	clean := strings.TrimPrefix(pathpkg.Clean("/"+strings.TrimLeft(raw, "/")), "/")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(raw, "../") {
		return "", fmt.Errorf("存储卡路径无效")
	}
	return clean, nil
}
