package cloudcamera

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMJPEGParserHandlesSplitFrames(t *testing.T) {
	parser := &mjpegParser{}
	first := []byte{0xff, 0xd8, 'a', 0xff, 0xd9}
	second := []byte{0xff, 0xd8, 'b', 0xff, 0xd9}
	if frames := parser.Feed(append([]byte("noise"), first[:3]...)); len(frames) != 0 {
		t.Fatalf("unexpected early frames: %d", len(frames))
	}
	frames := parser.Feed(append(first[3:], second...))
	if len(frames) != 2 || !bytes.Equal(frames[0], first) || !bytes.Equal(frames[1], second) {
		t.Fatalf("unexpected parsed frames: %#v", frames)
	}
}

func TestResolveBridgeCommandUsesBundledSidecar(t *testing.T) {
	root := t.TempDir()
	name := "cloud-camera-bridge"
	if runtimeName := runtimeBridgeName(); runtimeName != "" {
		name = runtimeName
	}
	path := filepath.Join(root, "cloud-camera", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bridge"), 0o755); err != nil {
		t.Fatal(err)
	}
	command := ResolveBridgeCommand(root, "")
	if len(command) != 1 || command[0] != path {
		t.Fatalf("unexpected command: %#v", command)
	}
}

func TestResolveBridgeCommandWithoutRuntime(t *testing.T) {
	if command := ResolveBridgeCommand(t.TempDir(), ""); len(command) != 0 {
		t.Fatalf("unexpected command: %v", command)
	}
}

func runtimeBridgeName() string {
	if runtime.GOOS == "windows" {
		return "cloud-camera-bridge.exe"
	}
	return "cloud-camera-bridge"
}
