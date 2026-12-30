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
static NSInteger sharedUnreadCount = 0;

static NSString *openMailXTooltip(NSInteger count) {
    if (count <= 0) {
        return @"OpenMailX";
    }
    if (count == 1) {
        return @"OpenMailX — 1 unread message";
    }
    return [NSString stringWithFormat:@"OpenMailX — %ld unread messages", (long)count];
}

static NSAttributedString *openMailXUnreadTitle(NSInteger count) {
    NSString *text = count > 99 ? @"99+"
                                : [NSString stringWithFormat:@"%ld", (long)count];
    NSDictionary<NSAttributedStringKey, id> *attributes = @{
        NSFontAttributeName : [NSFont monospacedDigitSystemFontOfSize:11
                                                               weight:NSFontWeightSemibold],
        NSForegroundColorAttributeName : [NSColor systemRedColor],
    };
    return [[NSAttributedString alloc] initWithString:text attributes:attributes];
}

// applyUnreadOnMainThread is the macOS new-mail reminder: the menu bar item
// shows a red unread count next to its template image and the Dock tile mirrors
// the count as a badge, matching how native macOS apps surface unread mail.
static void applyUnreadOnMainThread(void) {
    if (sharedTrayTarget == nil) {
        return;
    }

    NSStatusItem *statusItem = sharedTrayTarget.statusItem;
    NSStatusBarButton *button = statusItem.button;
    NSInteger count = sharedUnreadCount;
    if (count > 0) {
        statusItem.length = NSVariableStatusItemLength;
        button.attributedTitle = openMailXUnreadTitle(count);
    } else {
        button.attributedTitle = [[NSAttributedString alloc] initWithString:@""];
        statusItem.length = NSSquareStatusItemLength;
    }

    NSString *tooltip = openMailXTooltip(count);
    button.toolTip = tooltip;
    [button setAccessibilityLabel:tooltip];
    NSApp.dockTile.badgeLabel =
        count > 0 ? [NSString stringWithFormat:@"%ld", (long)count] : nil;
}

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
    applyUnreadOnMainThread();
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
    NSApp.dockTile.badgeLabel = nil;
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

void openmailx_menubar_set_unread(int count) {
    sharedUnreadCount = count > 0 ? count : 0;
    if ([NSThread isMainThread]) {
        applyUnreadOnMainThread();
        return;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        applyUnreadOnMainThread();
    });
}
