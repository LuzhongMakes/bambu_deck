//go:build desktop && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

static char *chooseInstallFolder(const char *reason) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        [NSApp finishLaunching];
        [NSApp activateIgnoringOtherApps:YES];
        NSOpenPanel *panel = [NSOpenPanel openPanel];
        panel.title = @"Bambu Deck · 选择安装目录";
        panel.message = [NSString stringWithFormat:@"%s\n请选择包含 BambuDeckLauncher.app、static 和 slicer 的可信解压文件夹。将从中读取配置并启动服务。", reason];
        panel.prompt = @"使用此目录";
        panel.canChooseFiles = NO;
        panel.canChooseDirectories = YES;
        panel.allowsMultipleSelection = NO;
        panel.canCreateDirectories = NO;
        if ([panel runModal] != NSModalResponseOK || !panel.URL.isFileURL) return NULL;
        const char *path = panel.URL.fileSystemRepresentation;
        return path ? strdup(path) : NULL;
    }
}
*/
import "C"

import (
	"os"
	"os/exec"
	"unsafe"
)

// Give the modal panel its own AppKit lifecycle. Calling finishLaunching in
// the controller process would swallow the Wails application-started event.
const pickerArg = "--mac-install-folder"

func init() {
	if len(os.Args) == 3 && os.Args[1] == pickerArg {
		desktopPicker(os.Args[2])
		os.Exit(0)
	}
	pickInstallFolder = func(reason string) string {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		path, err := exec.Command(exe, pickerArg, reason).Output()
		if err != nil {
			return ""
		}
		return string(path)
	}
}

func desktopPicker(reason string) {
	message := C.CString(reason)
	defer C.free(unsafe.Pointer(message))
	path := C.chooseInstallFolder(message)
	if path == nil {
		return
	}
	defer C.free(unsafe.Pointer(path))
	_, _ = os.Stdout.WriteString(C.GoString(path))
}
