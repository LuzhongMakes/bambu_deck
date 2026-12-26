package storage

import (
	"path/filepath"
	"testing"

	"bambu-deck-go/internal/hms"
)

func TestHMSReleaseDictionaryMergeAndVersionState(t *testing.T) {
	store := Store{DatabasePath: filepath.Join(t.TempDir(), "bambu_deck.sqlite3")}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	const (
		codeA = "HMS_0300_1000_0002_0001"
		codeB = "HMS_0300_1000_0002_0002"
		codeC = "HMS_0300_0F00_0001_0001"
	)
	applied, err := store.ImportBundledHMSMappings("v1.0.0-rc.6", "digest-rc6", map[string]hms.Entry{
		codeA: {Title: "内置标题", Description: "内置说明", Suggestion: "内置建议"},
	})
	if err != nil || !applied {
		t.Fatalf("import bundled: applied=%v err=%v", applied, err)
	}
	if _, err := store.SaveHMSMessageMapping(codeA, "本地标题", "本地说明", "本地建议"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveHMSMessageMapping(codeB, "本地新增", "说明 B", "建议 B"); err != nil {
		t.Fatal(err)
	}
	payload, err := store.HMSMessageMappingsPayload()
	if err != nil {
		t.Fatal(err)
	}
	mappings := payload["mappings"].(map[string]map[string]string)
	if mappings[codeA]["title"] != "本地标题" || mappings[codeA]["source"] != "local" {
		t.Fatalf("local mapping did not override release entry: %#v", mappings[codeA])
	}
	if mappings[codeB]["source"] != "local" {
		t.Fatalf("missing local mapping: %#v", mappings[codeB])
	}

	if err := store.ApplyHMSReleaseMappings("v1.0.0-rc.7", "digest-rc7", map[string]hms.Entry{
		codeA: {Title: "发布标题", Description: "发布说明", Suggestion: "发布建议"},
		codeC: {Title: "新发布条目", Description: "说明 C", Suggestion: "建议 C"},
	}); err != nil {
		t.Fatal(err)
	}
	payload, err = store.HMSMessageMappingsPayload()
	if err != nil {
		t.Fatal(err)
	}
	mappings = payload["mappings"].(map[string]map[string]string)
	if mappings[codeA]["title"] != "本地标题" || mappings[codeA]["source"] != "local" {
		t.Fatalf("release update overwrote local override: %#v", mappings[codeA])
	}
	if mappings[codeC]["title"] != "新发布条目" || mappings[codeC]["source"] != "release" {
		t.Fatalf("missing release mapping: %#v", mappings[codeC])
	}
	sync := payload["sync"].(map[string]any)
	if sync["requested_version"] != "v1.0.0-rc.7" || sync["applied_version"] != "v1.0.0-rc.7" || sync["manifest_sha256"] != "digest-rc7" {
		t.Fatalf("unexpected sync state: %#v", sync)
	}

	applied, err = store.ImportBundledHMSMappings("v1.0.0-rc.6", "digest-old", map[string]hms.Entry{
		codeC: {Title: "旧内置", Description: "旧", Suggestion: "旧"},
	})
	if err != nil || applied {
		t.Fatalf("older bundled dictionary should not replace newer release: applied=%v err=%v", applied, err)
	}
	payload, _ = store.HMSMessageMappingsPayload()
	mappings = payload["mappings"].(map[string]map[string]string)
	if mappings[codeC]["title"] != "新发布条目" {
		t.Fatalf("dictionary regressed after startup import: %#v", mappings[codeC])
	}

	if err := store.RecordHMSUpdateCheck("v1.0.0-rc.8", "network timeout"); err != nil {
		t.Fatal(err)
	}
	state, err := store.HMSUpdateState()
	if err != nil {
		t.Fatal(err)
	}
	if state.RequestedVersion != "v1.0.0-rc.8" || state.AppliedVersion != "v1.0.0-rc.7" || state.LastError != "network timeout" {
		t.Fatalf("unexpected failed check state: %#v", state)
	}
	if err := store.RecordHMSUpdateCheck("", ""); err != nil {
		t.Fatal(err)
	}
	state, _ = store.HMSUpdateState()
	if state.RequestedVersion != "v1.0.0-rc.8" || state.LastError != "" {
		t.Fatalf("empty request version lost remembered version: %#v", state)
	}
}

func TestBuildPrinterViewReportsReleaseHMSDescription(t *testing.T) {
	printer := printerSnapshot{
		Serial: "01PHMS", Name: "测试机", Model: "P1S", Online: true,
		LastStatusPayload: map[string]any{
			"print": map[string]any{"hms": []any{map[string]any{"attr": 0x03001000, "code": 0x00020001}}},
		},
	}
	view := buildPrinterView(printer, map[string]map[string]string{
		"HMS_0300_1000_0002_0001": {
			"title": "X 轴共振频率偏低", "description": "发布词库说明", "suggestion": "建议", "source": "release",
		},
	})
	hmsView := view["hms"].(map[string]any)
	item := hmsView["items"].([]any)[0].(map[string]any)
	message := item["message"].(map[string]any)
	if message["known"] != true || message["source"] != "release" || message["title"] != "X 轴共振频率偏低" {
		t.Fatalf("unexpected HMS message: %#v", message)
	}
}
