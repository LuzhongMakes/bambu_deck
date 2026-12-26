package hms

import (
	"os"
	"strings"
	"testing"
)

func TestParseNormalizesAndValidatesManifest(t *testing.T) {
	raw := `{
		"schema": 1,
		"version": "v1.0.0-rc.6",
		"updated_at": "2026-12-26",
		"mappings": {
			"hms_0300-1000-0002-0001": {
				"title": " X 轴共振频率偏低 ",
				"description": " 同步带预紧力可能不足。 ",
				"suggestion": " 检查并重新张紧同步带后校准。 "
			}
		}
	}`
	manifest, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := manifest.Mappings["HMS_0300_1000_0002_0001"]
	if !ok || entry.Title != "X 轴共振频率偏低" || entry.Description != "同步带预紧力可能不足。" || entry.Suggestion != "检查并重新张紧同步带后校准。" {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}
}

func TestParseRejectsInvalidManifest(t *testing.T) {
	base := `{"schema":1,"version":"v1.0.0-rc.6","mappings":{"HMS_0300_1000_0002_0001":{"title":"ok","description":"","suggestion":""}}}`
	for name, raw := range map[string]string{
		"empty":       ``,
		"extra":       `{"schema":1,"version":"v1.0.0-rc.6","mappings":{},"extra":true}`,
		"schema":      strings.Replace(base, `"schema":1`, `"schema":2`, 1),
		"version":     strings.Replace(base, `v1.0.0-rc.6`, `dev`, 1),
		"code":        strings.Replace(base, `HMS_0300_1000_0002_0001`, `HMS_BAD`, 1),
		"empty title": strings.Replace(base, `"title":"ok"`, `"title":" "`, 1),
		"duplicate":   `{"schema":1,"version":"v1.0.0-rc.6","mappings":{"HMS_0300_1000_0002_0001":{"title":"a","description":"","suggestion":""},"hms_0300_1000_0002_0001":{"title":"b","description":"","suggestion":""}}}`,
		"trailing":    base + `{}`,
	} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("%s manifest accepted", name)
		}
	}
}

func TestRepositoryManifestIsValid(t *testing.T) {
	data, err := os.ReadFile("../../" + SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "v1.0.0-rc.9" || len(manifest.Mappings) == 0 {
		t.Fatalf("unexpected repository manifest: %#v", manifest)
	}
}
