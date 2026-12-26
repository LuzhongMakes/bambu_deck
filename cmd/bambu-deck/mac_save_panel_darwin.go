//go:build desktop && cgo && darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

static char *saveUpdatePackage(const char *filename) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[NSApp finishLaunching];
		[NSApp activateIgnoringOtherApps:YES];
		NSSavePanel *panel = [NSSavePanel savePanel];
		panel.title = @"保存 Bambu Deck 更新安装包";
		panel.message = @"选择 DMG 安装包的保存位置。保存并校验完成后会自动打开，便于拖拽到「应用程序」。";
		panel.prompt = @"保存";
		panel.nameFieldStringValue = [NSString stringWithUTF8String:filename];
		panel.canCreateDirectories = YES;
		NSArray *downloads = NSSearchPathForDirectoriesInDomains(NSDownloadsDirectory, NSUserDomainMask, YES);
		if (downloads.count > 0) {
			panel.directoryURL = [NSURL fileURLWithPath:downloads.firstObject isDirectory:YES];
		}
		if ([panel runModal] != NSModalResponseOK || !panel.URL.isFileURL) return NULL;
		return strdup(panel.URL.fileSystemRepresentation);
	}
}
*/
import "C"

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"unsafe"
)

const saveUpdatePanelArg = "--update-save-panel"

func init() {
	if len(os.Args) == 3 && os.Args[1] == saveUpdatePanelArg {
		desktopSaveUpdatePackage(os.Args[2])
		os.Exit(0)
	}
	pickUpdateSavePath = func(defaultName string) (string, error) {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		output, err := exec.Command(exe, saveUpdatePanelArg, defaultName).Output()
		if err != nil {
			return "", errors.New("无法打开保存文件窗口")
		}
		return strings.TrimRight(string(output), "\r\n"), nil
	}
}

func desktopSaveUpdatePackage(filename string) {
	name := C.CString(filename)
	defer C.free(unsafe.Pointer(name))
	path := C.saveUpdatePackage(name)
	if path == nil {
		return
	}
	defer C.free(unsafe.Pointer(path))
	_, _ = os.Stdout.WriteString(C.GoString(path))
}
