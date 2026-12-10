package nativeterm

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit
#import <AppKit/AppKit.h>

// The keys of Terminal.app's profile, in ANSI order: the eight colors, then their bright forms.
static NSString *const lithe_ansi_keys[16] = {
	@"ANSIBlackColor", @"ANSIRedColor", @"ANSIGreenColor", @"ANSIYellowColor",
	@"ANSIBlueColor", @"ANSIMagentaColor", @"ANSICyanColor", @"ANSIWhiteColor",
	@"ANSIBrightBlackColor", @"ANSIBrightRedColor", @"ANSIBrightGreenColor", @"ANSIBrightYellowColor",
	@"ANSIBrightBlueColor", @"ANSIBrightMagentaColor", @"ANSIBrightCyanColor", @"ANSIBrightWhiteColor",
};

// lithe_terminal_ansi_from_prefs fills rgb (16 × 3 bytes) and set (16 flags) from the
// selected Terminal.app profile dictionary. It returns 0 when no valid default profile exists.
static int lithe_terminal_ansi_from_prefs(id name, id profiles, unsigned char *rgb, unsigned char *set) {
	if (![name isKindOfClass:[NSString class]] || ![profiles isKindOfClass:[NSDictionary class]]) {
		return 0;
	}
	id profile = ((NSDictionary *)profiles)[name];
	if (![profile isKindOfClass:[NSDictionary class]]) {
		return 0;
	}
	NSColorSpace *srgb = [NSColorSpace sRGBColorSpace];
	for (int i = 0; i < 16; i++) {
		set[i] = 0;
		id data = ((NSDictionary *)profile)[lithe_ansi_keys[i]];
		if (![data isKindOfClass:[NSData class]]) {
			continue;
		}
		NSError *error = nil;
		NSKeyedUnarchiver *unarchiver = [[NSKeyedUnarchiver alloc] initForReadingFromData:data error:&error];
		if (unarchiver == nil) {
			continue;
		}
		// Terminal.app archived these colors before secure coding; they are plain NSColors.
		unarchiver.requiresSecureCoding = NO;
		id color = [unarchiver decodeObjectForKey:NSKeyedArchiveRootObjectKey];
		[unarchiver finishDecoding];
		if (![color isKindOfClass:[NSColor class]]) {
			continue;
		}
		NSColor *converted = [(NSColor *)color colorUsingColorSpace:srgb];
		if (converted == nil) {
			continue;
		}
		CGFloat channels[3] = {converted.redComponent, converted.greenComponent, converted.blueComponent};
		for (int c = 0; c < 3; c++) {
			CGFloat value = channels[c] < 0 ? 0 : (channels[c] > 1 ? 1 : channels[c]);
			rgb[i * 3 + c] = (unsigned char)(value * 255.0 + 0.5);
		}
		set[i] = 1;
	}
	return 1;
}

// lithe_terminal_ansi fills rgb (16 × 3 bytes) and set (16 flags) from the default profile of
// Terminal.app. It returns 0 when the preferences hold no default profile.
static int lithe_terminal_ansi(unsigned char *rgb, unsigned char *set) {
	@autoreleasepool {
		CFStringRef domain = CFSTR("com.apple.Terminal");
		id name = CFBridgingRelease(CFPreferencesCopyAppValue(CFSTR("Default Window Settings"), domain));
		id profiles = CFBridgingRelease(CFPreferencesCopyAppValue(CFSTR("Window Settings"), domain));
		return lithe_terminal_ansi_from_prefs(name, profiles, rgb, set);
	}
}

// lithe_terminal_ansi_from_plist parses an in-memory Terminal.app preferences plist and reads
// its default profile's ANSI colors without touching the user's real preferences.
static int lithe_terminal_ansi_from_plist(const void *bytes, size_t length, unsigned char *rgb, unsigned char *set) {
	@autoreleasepool {
		if (bytes == NULL || length == 0) {
			return 0;
		}
		NSData *data = [NSData dataWithBytesNoCopy:(void *)bytes length:(NSUInteger)length freeWhenDone:NO];
		NSError *error = nil;
		id prefs = [NSPropertyListSerialization propertyListWithData:data options:NSPropertyListImmutable format:NULL error:&error];
		if (![prefs isKindOfClass:[NSDictionary class]]) {
			return 0;
		}
		NSDictionary *dict = (NSDictionary *)prefs;
		return lithe_terminal_ansi_from_prefs(dict[@"Default Window Settings"], dict[@"Window Settings"], rgb, set);
	}
}
*/
import "C"

import "unsafe"

func unpackANSI(rgb [48]byte, set [16]byte) Colors {
	var colors Colors
	for i := range 16 {
		colors.ANSI[i] = [3]uint8{rgb[i*3], rgb[i*3+1], rgb[i*3+2]}
		colors.Set[i] = set[i] != 0
	}
	return colors
}

func read() (Colors, bool) {
	var rgb [48]byte
	var set [16]byte
	if C.lithe_terminal_ansi((*C.uchar)(unsafe.Pointer(&rgb[0])), (*C.uchar)(unsafe.Pointer(&set[0]))) == 0 {
		return Colors{}, false
	}
	return unpackANSI(rgb, set), true
}

func readPlist(data []byte) (Colors, bool) {
	if len(data) == 0 {
		return Colors{}, false
	}
	var rgb [48]byte
	var set [16]byte
	if C.lithe_terminal_ansi_from_plist(unsafe.Pointer(&data[0]), C.size_t(len(data)), (*C.uchar)(unsafe.Pointer(&rgb[0])), (*C.uchar)(unsafe.Pointer(&set[0]))) == 0 {
		return Colors{}, false
	}
	return unpackANSI(rgb, set), true
}
