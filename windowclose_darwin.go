//go:build darwin && !server

package main

/*
#cgo CFLAGS: -mmacosx-version-min=10.13 -x objective-c
#cgo LDFLAGS: -framework Cocoa

#include <Cocoa/Cocoa.h>

// agentsSetActivationPolicy switches between a regular app (Dock tile + application menu)
// and an accessory app (menu bar status item only). Both calls are hopped to the main
// thread, and returning to regular also brings the app forward so the window reappears in
// front of whatever was focused.
static void agentsSetActivationPolicy(int policy) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp setActivationPolicy:(NSApplicationActivationPolicy)policy];
        if (policy == NSApplicationActivationPolicyRegular) {
            [NSApp activateIgnoringOtherApps:YES];
        }
    });
}

// agentsSetDockIcon replaces the Dock tile image, or restores the bundle's own when length is
// zero. The bytes belong to Go, so they are copied before the block that outlives this call.
static void agentsSetDockIcon(const void *bytes, int length) {
    NSData *data = length > 0 ? [[NSData alloc] initWithBytes:bytes length:length] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        NSImage *image = data ? [[NSImage alloc] initWithData:data] : nil;
        [NSApp setApplicationIconImage:image];
        [image release];
        [data release];
    });
}
*/
import "C"

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"unsafe"
)

// setDockIconVisible shows or hides the Dock tile. Hiding switches to the accessory policy,
// which also drops the application menu but keeps the menu bar status item.
func setDockIconVisible(visible bool) {
	policy := C.NSApplicationActivationPolicyAccessory
	if visible {
		policy = C.NSApplicationActivationPolicyRegular
	}
	C.agentsSetActivationPolicy(C.int(policy))
}

// setDockIcon shows a PNG as the Dock tile. Empty data restores the application's own icon.
func setDockIcon(png []byte) {
	if len(png) == 0 {
		C.agentsSetDockIcon(nil, 0)
		return
	}
	C.agentsSetDockIcon(unsafe.Pointer(&png[0]), C.int(len(png)))
}

// installWindowCloseBehavior turns the window's close button into "hide to the menu bar":
// the event is cancelled (so the window is not destroyed), the Dock icon disappears, and
// the app keeps running so the tray can bring the window back.
func installWindowCloseBehavior(window *application.WebviewWindow) {
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		setDockIconVisible(false)
		window.Hide()
	})
}
