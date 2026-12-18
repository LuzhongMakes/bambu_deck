package printers

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type testWrappedErrors []error

func (errs testWrappedErrors) Error() string          { return "wrapped errors" }
func (errs testWrappedErrors) WrappedErrors() []error { return []error(errs) }

func TestSafeStoragePathRejectsTraversal(t *testing.T) {
	for _, value := range []string{"", "../secret", "cache/../../secret", "cache/../secret", "a\x00b"} {
		if _, err := safeStoragePath(value); err == nil {
			t.Fatalf("unsafe path accepted: %q", value)
		}
	}
	for input, expected := range map[string]string{"/cache/model.gcode.3mf": "cache/model.gcode.3mf", "sdcard/models/a.3mf": "sdcard/models/a.3mf"} {
		actual, err := safeStoragePath(input)
		if err != nil || actual != expected {
			t.Fatalf("%q => %q, %v", input, actual, err)
		}
	}
}

func TestDeleteCacheRequiresCache3MF(t *testing.T) {
	transport := NewLocalStorageTransport()
	printer := Printer{}
	for _, value := range []string{"sdcard/a.3mf", "cache/a.gcode", "../cache/a.3mf"} {
		if err := transport.DeleteCache(t.Context(), printer, value); err == nil || err.Error() == "缺少打印机 IP" {
			t.Fatalf("invalid delete reached network validation for %q: %v", value, err)
		}
	}
}

func TestOnlyWrappedEOFAcceptsFTPListCloseEOF(t *testing.T) {
	if !onlyWrappedEOF(testWrappedErrors{io.EOF}) {
		t.Fatal("expected a wrapped EOF to be treated as a normal FTP list ending")
	}
	if !onlyWrappedEOF(testWrappedErrors{testWrappedErrors{io.EOF}}) {
		t.Fatal("expected nested wrapped EOF to be accepted")
	}
	if onlyWrappedEOF(testWrappedErrors{io.EOF, errors.New("control connection failed")}) {
		t.Fatal("expected mixed FTP errors to remain actionable")
	}
}

func TestCompactWrappedErrorRemovesMultierrorFormatting(t *testing.T) {
	message := compactWrappedError(testWrappedErrors{errors.New("连接中断"), errors.New("连接中断"), io.ErrUnexpectedEOF})
	if message != "连接中断；unexpected EOF" {
		t.Fatalf("unexpected compact error: %q", message)
	}
	if strings.Contains(message, "error occurred") || strings.Contains(message, "multierror") {
		t.Fatalf("internal wrapper leaked into public error: %q", message)
	}
}

func TestStorageNameListPathSupportsBaseAndFullNames(t *testing.T) {
	for input, expected := range map[string]string{
		"model.gcode.3mf":     "cache/model.gcode.3mf",
		"cache/model.3mf":     "cache/model.3mf",
		"/cache/nested/a.3mf": "cache/nested/a.3mf",
		"nested\\windows.3mf": "cache/nested/windows.3mf",
	} {
		if actual := storageNameListPath("cache", input); actual != expected {
			t.Fatalf("%q => %q, expected %q", input, actual, expected)
		}
	}
}
