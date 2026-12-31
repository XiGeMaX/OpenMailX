//go:build darwin && cgo

package shelltext

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

// openmailx_shell_preferred_language returns the first entry of the user's
// preferred-language list, the tag macOS localises its own interface with.
static char *openmailx_shell_preferred_language(void) {
    @autoreleasepool {
        NSString *language = nil;
        NSArray<NSString *> *preferred = [NSLocale preferredLanguages];
        if (preferred.count > 0) {
            language = preferred[0];
        }
        if (language == nil) {
            language = [[NSLocale currentLocale] objectForKey:NSLocaleIdentifier];
        }
        if (language == nil) {
            return NULL;
        }
        return strdup(language.UTF8String);
    }
}
*/
import "C"

import "unsafe"

// System returns the desktop-shell locale of the host from the macOS
// preferred-language list.
func System() Locale {
	raw := C.openmailx_shell_preferred_language()
	if raw == nil {
		return English
	}
	defer C.free(unsafe.Pointer(raw))
	return Resolve(C.GoString(raw))
}
