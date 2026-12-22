//go:build darwin

#import <Cocoa/Cocoa.h>
#import "tray_darwin.h"

extern void openmailxMenuBarShow(void);
extern void openmailxMenuBarHide(void);
extern void openmailxMenuBarQuit(void);

@interface OpenMailXTrayTarget : NSObject
@property(nonatomic, strong) NSStatusItem *statusItem;
@property(nonatomic, strong) NSMenu *menu;
- (void)showWindow:(id)sender;
- (void)hideWindow:(id)sender;
- (void)quitApplication:(id)sender;
@end

@implementation OpenMailXTrayTarget

- (void)showWindow:(id)sender {
    openmailxMenuBarShow();
}

- (void)hideWindow:(id)sender {
    openmailxMenuBarHide();
}

- (void)quitApplication:(id)sender {
    openmailxMenuBarQuit();
}

@end

static OpenMailXTrayTarget *sharedTrayTarget = nil;

static void installOnMainThread(NSData *imageData, NSString *tooltip) {
    if (sharedTrayTarget != nil) {
        return;
    }

    NSImage *image = [[NSImage alloc] initWithData:imageData];
    if (image == nil) {
        return;
    }
    [image setTemplate:YES];
    [image setSize:NSMakeSize(18, 18)];

    NSStatusItem *statusItem =
        [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    statusItem.button.image = image;
    statusItem.button.toolTip = tooltip;
    [statusItem.button setAccessibilityLabel:tooltip];

    NSMenu *menu = [[NSMenu alloc] initWithTitle:@"OpenMailX"];
    [menu setAutoenablesItems:NO];

    OpenMailXTrayTarget *target = [[OpenMailXTrayTarget alloc] init];
    NSMenuItem *showItem =
        [[NSMenuItem alloc] initWithTitle:@"Show OpenMailX"
                                  action:@selector(showWindow:)
                           keyEquivalent:@""];
    showItem.target = target;
    [menu addItem:showItem];

    NSMenuItem *hideItem =
        [[NSMenuItem alloc] initWithTitle:@"Hide OpenMailX"
                                  action:@selector(hideWindow:)
                           keyEquivalent:@""];
    hideItem.target = target;
    [menu addItem:hideItem];

    [menu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *quitItem =
        [[NSMenuItem alloc] initWithTitle:@"Quit OpenMailX"
                                  action:@selector(quitApplication:)
                           keyEquivalent:@""];
    quitItem.target = target;
    [menu addItem:quitItem];

    target.menu = menu;
    target.statusItem = statusItem;
    statusItem.menu = menu;
    sharedTrayTarget = target;
}

static void removeOnMainThread(void) {
    if (sharedTrayTarget == nil) {
        return;
    }

    NSStatusItem *statusItem = sharedTrayTarget.statusItem;
    statusItem.menu = nil;
    [[NSStatusBar systemStatusBar] removeStatusItem:statusItem];
    sharedTrayTarget.statusItem = nil;
    sharedTrayTarget.menu = nil;
    sharedTrayTarget = nil;
}

void openmailx_menubar_install(
    const void *iconBytes,
    size_t iconLength,
    const char *tooltip
) {
    if (iconBytes == NULL || iconLength == 0) {
        return;
    }

    NSData *imageData = [[NSData alloc] initWithBytes:iconBytes length:iconLength];
    NSString *tooltipText =
        tooltip == NULL ? @"OpenMailX" : [NSString stringWithUTF8String:tooltip];
    if (tooltipText == nil) {
        tooltipText = @"OpenMailX";
    }

    if ([NSThread isMainThread]) {
        installOnMainThread(imageData, tooltipText);
        return;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        installOnMainThread(imageData, tooltipText);
    });
}

void openmailx_menubar_remove(void) {
    if ([NSThread isMainThread]) {
        removeOnMainThread();
        return;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        removeOnMainThread();
    });
}
