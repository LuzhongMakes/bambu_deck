package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"bambu-deck-go/internal/hms"
	farmstorage "bambu-deck-go/internal/storage"
)

const (
	defaultHMSReleaseAPIURL   = "https://api.github.com/repos/LuzhongMakes/bambu_deck/releases?per_page=30"
	defaultHMSDownloadBaseURL = "https://github.com/LuzhongMakes/bambu_deck/releases/download"
	maxHMSReleaseListBytes    = 8 << 20
	maxHMSSidecarBytes        = 2048
)

type hmsReleaseAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type hmsRelease struct {
	Tag        string            `json:"tag_name"`
	Draft      bool              `json:"draft"`
	Prerelease bool              `json:"prerelease"`
	Assets     []hmsReleaseAsset `json:"assets"`
}

func (s *Server) importBundledHMSMappings() {
	path := filepath.Join(s.cfg.resourceRoot(), "hms", "hms-zh.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		log.Printf("读取内置 HMS 中文说明失败 (%s): %v", path, err)
		return
	}
	manifest, err := hms.Parse(data)
	if err != nil {
		log.Printf("内置 HMS 中文说明无效 (%s): %v", path, err)
		return
	}
	sum := sha256.Sum256(data)
	applied, err := s.store.ImportBundledHMSMappings(manifest.Version, hex.EncodeToString(sum[:]), manifest.Mappings)
	if err != nil {
		log.Printf("导入内置 HMS 中文说明失败: %v", err)
		return
	}
	if applied {
		log.Printf("HMS 中文说明内置清单已加载: %s (%d 条)", manifest.Version, len(manifest.Mappings))
	}
}

func (s *Server) dashboard(selectedGroup string) (farmstorage.Dashboard, error) {
	dashboard, err := s.store.Dashboard(selectedGroup)
	if err == nil || errors.Is(err, farmstorage.ErrNoDatabase) {
		s.maybeRequestHMSUpdate(dashboard.Printers)
	}
	return dashboard, err
}

func (s *Server) maybeRequestHMSUpdate(printers []map[string]any) {
	if !s.cfg.HMSUpdateEnabled {
		return
	}
	codes := unknownHMSCodes(printers)
	if len(codes) == 0 {
		return
	}
	s.hmsUpdateMu.Lock()
	if s.hmsUnknownRequested == nil {
		s.hmsUnknownRequested = map[string]bool{}
	}
	trigger := false
	for _, code := range codes {
		if !s.hmsUnknownRequested[code] {
			s.hmsUnknownRequested[code] = true
			trigger = true
		}
	}
	if !trigger || s.hmsUpdateInFlight {
		s.hmsUpdateMu.Unlock()
		return
	}
	s.hmsUpdateInFlight = true
	s.hmsUpdateMu.Unlock()
	go func() {
		defer func() {
			s.hmsUpdateMu.Lock()
			s.hmsUpdateInFlight = false
			s.hmsUpdateMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := s.refreshHMSManifest(ctx); err != nil {
			log.Printf("HMS 中文说明被动更新失败: %v", err)
		}
	}()
}

func unknownHMSCodes(printers []map[string]any) []string {
	seen := map[string]bool{}
	codes := []string{}
	for _, printer := range printers {
		hmsView, _ := printer["hms"].(map[string]any)
		items, _ := hmsView["items"].([]any)
		for _, rawItem := range items {
			item, _ := rawItem.(map[string]any)
			message, _ := item["message"].(map[string]any)
			if message["known"] == true {
				continue
			}
			code := strings.TrimSpace(stringValue(item["hms_code"]))
			if code != "" && !seen[code] {
				seen[code] = true
				codes = append(codes, code)
			}
		}
	}
	sort.Strings(codes)
	return codes
}

func (s *Server) refreshHMSManifest(ctx context.Context) error {
	body, err := s.fetchHMSBytes(ctx, s.cfg.HMSReleaseAPIURL, maxHMSReleaseListBytes)
	if err != nil {
		return fmt.Errorf("请求 GitHub Releases 更新清单失败: %w", err)
	}
	var releases []hmsRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return errors.New("GitHub Releases 更新清单格式无效")
	}
	release, err := selectHMSRelease(releases)
	if err != nil {
		return err
	}
	state, err := s.store.HMSUpdateState()
	if err != nil {
		return err
	}
	if state.AppliedVersion == release.Tag {
		return s.store.RecordHMSUpdateCheck(release.Tag, "")
	}
	if err := s.store.RecordHMSUpdateCheck(release.Tag, ""); err != nil {
		return err
	}
	fail := func(err error) error {
		_ = s.store.RecordHMSUpdateCheck(release.Tag, err.Error())
		return err
	}
	asset, ok := findHMSAsset(release)
	if !ok {
		return fail(fmt.Errorf("发布 %s 未提供 %s", release.Tag, hms.AssetName))
	}
	if asset.Size <= 0 || asset.Size > hms.MaxBytes {
		return fail(errors.New("HMS 中文说明清单大小无效"))
	}
	digest, err := s.resolveHMSDigest(ctx, release.Tag, asset)
	if err != nil {
		return fail(err)
	}
	manifestURL, err := hmsDownloadURL(s.cfg.HMSDownloadBaseURL, release.Tag, hms.AssetName)
	if err != nil {
		return fail(err)
	}
	data, err := s.fetchHMSBytes(ctx, manifestURL, hms.MaxBytes)
	if err != nil {
		return fail(fmt.Errorf("下载 HMS 中文说明清单失败: %w", err))
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return fail(errors.New("HMS 中文说明清单 SHA-256 不匹配"))
	}
	manifest, err := hms.Parse(data)
	if err != nil {
		return fail(err)
	}
	if manifest.Version != release.Tag {
		return fail(fmt.Errorf("HMS 中文说明版本 %s 与发布标签 %s 不一致", manifest.Version, release.Tag))
	}
	if err := s.store.ApplyHMSReleaseMappings(release.Tag, digest, manifest.Mappings); err != nil {
		return fail(err)
	}
	log.Printf("HMS 中文说明清单已更新: %s (%d 条)", release.Tag, len(manifest.Mappings))
	return nil
}

func selectHMSRelease(releases []hmsRelease) (hmsRelease, error) {
	var best hmsRelease
	bestVersion := ""
	for _, release := range releases {
		if release.Draft || !hms.ValidVersion(release.Tag) {
			continue
		}
		if bestVersion == "" || hms.CompareVersion(release.Tag, bestVersion) > 0 {
			best = release
			bestVersion = release.Tag
		}
	}
	if bestVersion == "" {
		return hmsRelease{}, errors.New("没有可用的 GitHub Release 更新清单")
	}
	return best, nil
}

func findHMSAsset(release hmsRelease) (hmsReleaseAsset, bool) {
	for _, asset := range release.Assets {
		if asset.Name != hms.AssetName {
			continue
		}
		if asset.State != "" && asset.State != "uploaded" {
			continue
		}
		return asset, true
	}
	return hmsReleaseAsset{}, false
}

func (s *Server) resolveHMSDigest(ctx context.Context, tag string, asset hmsReleaseAsset) (string, error) {
	if strings.TrimSpace(asset.Digest) != "" {
		raw, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok || !validHexSHA(raw) {
			return "", errors.New("发布清单中的 SHA-256 摘要格式无效")
		}
		return strings.ToLower(raw), nil
	}
	sidecarURL, err := hmsDownloadURL(s.cfg.HMSDownloadBaseURL, tag, hms.AssetName+".sha256")
	if err != nil {
		return "", err
	}
	data, err := s.fetchHMSBytes(ctx, sidecarURL, maxHMSSidecarBytes)
	if err != nil {
		return "", fmt.Errorf("发布清单缺少摘要，且无法读取校验文件: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 || fields[1] != hms.AssetName || !validHexSHA(fields[0]) {
		return "", errors.New("HMS 中文说明清单校验文件无效")
	}
	return strings.ToLower(fields[0]), nil
}

func validHexSHA(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size
}

func hmsDownloadURL(base, tag, name string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", errors.New("HMS 清单下载地址需为不含凭据的 HTTPS 地址")
	}
	return strings.TrimRight(parsed.String(), "/") + "/" + url.PathEscape(tag) + "/" + url.PathEscape(name), nil
}

func (s *Server) fetchHMSBytes(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("版本源地址需为不含凭据的 HTTPS 地址")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Bambu-Deck-HMS-Updater")
	client := s.hmsHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: hmsReleaseRedirect}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("GitHub 更新源拒绝请求或已限流")
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新源响应异常（HTTP %d）", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errors.New("更新清单超过大小限制")
	}
	return body, nil
}

func hmsReleaseRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > 3 || request.URL.Scheme != "https" || request.URL.User != nil {
		return http.ErrUseLastResponse
	}
	switch request.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		return nil
	}
	return http.ErrUseLastResponse
}
