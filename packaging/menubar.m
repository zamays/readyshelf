// The ReadyShelf icon in the Mac's menu bar. ReadyShelf starts this program and
// tells it what to show; see tray_darwin.go. It decides nothing itself.
//
// Each line read is one of:
//   {"menu": [{"action": "open", "title": "Open library"}, {}, ...]}
//   {"ask": {"question": "...", "why": "..."}}
// Each line written is the action of what was chosen.

#import <Cocoa/Cocoa.h>

@interface Menu : NSObject
@property(strong) NSStatusItem *icon;
@property BOOL asking;
@end

@implementation Menu

- (instancetype)init {
	self = [super init];
	self.icon = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
	NSImage *books = [NSImage imageWithSystemSymbolName:@"books.vertical.fill" accessibilityDescription:@"ReadyShelf"];
	self.icon.button.image = books;
	if (!books) self.icon.button.title = @"RS";
	self.icon.button.toolTip = @"ReadyShelf is running";
	self.icon.menu = [NSMenu new];
	self.icon.menu.autoenablesItems = NO;
	return self;
}

- (void)say:(NSString *)action {
	printf("%s\n", action.UTF8String);
	fflush(stdout);
}

- (void)chosen:(NSMenuItem *)item {
	[self say:item.representedObject];
}

// Items are changed in place, so that an open menu does not jump.
- (void)show:(NSArray<NSDictionary *> *)lines {
	NSMenu *menu = self.icon.menu;
	for (NSUInteger i = 0; i < lines.count; i++) {
		NSString *title = lines[i][@"title"], *action = lines[i][@"action"];
		NSMenuItem *item = i < (NSUInteger)menu.numberOfItems ? [menu itemAtIndex:i] : nil;
		if (!item || item.isSeparatorItem != !title) {
			if (item) [menu removeItemAtIndex:i];
			item = title ? [NSMenuItem new] : [NSMenuItem separatorItem];
			[menu insertItem:item atIndex:i];
		}
		if (!title) continue;
		item.title = title;
		item.representedObject = action;
		item.enabled = action != nil;
		item.target = action ? self : nil;
		item.action = action ? @selector(chosen:) : nil;
	}
	while ((NSUInteger)menu.numberOfItems > lines.count) [menu removeItemAtIndex:menu.numberOfItems - 1];
}

- (void)ask:(NSDictionary *)about {
	if (self.asking) return;
	self.asking = YES;
	NSAlert *alert = [NSAlert new];
	alert.messageText = about[@"question"];
	alert.informativeText = about[@"why"];
	// The first button is the one that Return presses.
	[alert addButtonWithTitle:@"Keep It Running"];
	[alert addButtonWithTitle:@"Quit Anyway"].hasDestructiveAction = YES;
	[NSApp activateIgnoringOtherApps:YES];
	if ([alert runModal] == NSAlertSecondButtonReturn) [self say:@"quit-sure"];
	self.asking = NO;
}

@end

int main(void) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		NSApp.activationPolicy = NSApplicationActivationPolicyAccessory; // not in the Dock
		Menu *menu = [Menu new];
		[NSThread detachNewThreadWithBlock:^{
			char *line = NULL;
			size_t room = 0;
			ssize_t n;
			while ((n = getline(&line, &room, stdin)) > 0) {
				@autoreleasepool {
					NSData *data = [NSData dataWithBytes:line length:n];
					NSDictionary *told = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
					if (![told isKindOfClass:NSDictionary.class]) continue;
					// Also while the menu or the question is open.
					[NSRunLoop.mainRunLoop performInModes:@[ NSRunLoopCommonModes ] block:^{
						if (told[@"menu"]) [menu show:told[@"menu"]];
						if (told[@"ask"]) [menu ask:told[@"ask"]];
					}];
					CFRunLoopWakeUp(CFRunLoopGetMain());
				}
			}
			_exit(0); // ReadyShelf has ended
		}];
		[NSApp run];
	}
	return 0;
}
