package hms

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	SchemaVersion = 1
	AssetName     = "bambu-deck-hms-zh.json"
	SourcePath    = "hms/hms-zh.json"
	MaxBytes      = 8 << 20
)

var (
	codePattern = regexp.MustCompile(`^HMS_[0-9A-F]{4}_[0-9A-F]{4}_[0-9A-F]{4}_[0-9A-F]{4}$`)
)

// Entry is the localized explanation stored for one HMS code.
type Entry struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Suggestion  string `json:"suggestion"`
}

// Manifest is the maintained Chinese HMS dictionary published with a release.
type Manifest struct {
	Schema    int              `json:"schema"`
	Version   string           `json:"version"`
	UpdatedAt string           `json:"updated_at,omitempty"`
	Mappings  map[string]Entry `json:"mappings"`
}

func NormalizeCode(value string) string {
	clean := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToUpper(strings.TrimSpace(value)))
	parts := []string{}
	for _, part := range strings.Split(clean, "_") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "_")
}

func ValidVersion(value string) bool {
	return strings.HasPrefix(value, "v") && semver.IsValid(value) && semver.Canonical(value) == value
}

// CompareVersion compares two v-prefixed semantic versions.
func CompareVersion(a, b string) int {
	if a == b {
		return 0
	}
	if !semver.IsValid(a) {
		return -1
	}
	if !semver.IsValid(b) {
		return 1
	}
	return semver.Compare(a, b)
}

func Parse(data []byte) (Manifest, error) {
	var manifest Manifest
	if len(data) == 0 {
		return manifest, errors.New("HMS 中文说明清单为空")
	}
	if len(data) > MaxBytes {
		return manifest, errors.New("HMS 中文说明清单超过大小限制")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("HMS 中文说明清单格式无效: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return manifest, errors.New("HMS 中文说明清单包含多余内容")
	}
	if manifest.Schema != SchemaVersion {
		return manifest, fmt.Errorf("不支持的 HMS 中文说明清单版本: %d", manifest.Schema)
	}
	if !ValidVersion(manifest.Version) {
		return manifest, errors.New("HMS 中文说明清单缺少有效版本号")
	}
	if len(manifest.Mappings) > 20000 {
		return manifest, errors.New("HMS 中文说明条目过多")
	}
	normalized := make(map[string]Entry, len(manifest.Mappings))
	for rawCode, entry := range manifest.Mappings {
		code := NormalizeCode(rawCode)
		if !codePattern.MatchString(code) {
			return manifest, fmt.Errorf("HMS 错误代码格式无效: %q", rawCode)
		}
		if _, exists := normalized[code]; exists {
			return manifest, fmt.Errorf("HMS 错误代码重复: %s", code)
		}
		entry.Title = strings.TrimSpace(entry.Title)
		entry.Description = strings.TrimSpace(entry.Description)
		entry.Suggestion = strings.TrimSpace(entry.Suggestion)
		if entry.Title == "" {
			return manifest, fmt.Errorf("HMS 错误代码 %s 缺少中文标题", code)
		}
		if len([]rune(entry.Title)) > 120 || len([]rune(entry.Description)) > 1000 || len([]rune(entry.Suggestion)) > 1000 {
			return manifest, fmt.Errorf("HMS 错误代码 %s 的说明过长", code)
		}
		normalized[code] = entry
	}
	manifest.Version = strings.TrimSpace(manifest.Version)
	manifest.UpdatedAt = strings.TrimSpace(manifest.UpdatedAt)
	manifest.Mappings = normalized
	return manifest, nil
}
