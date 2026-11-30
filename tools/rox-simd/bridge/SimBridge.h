// SimBridge: the only code in rox-simd that touches Apple's private simulator frameworks.
//
// Every class, selector and C symbol is looked up at run time. A missing one becomes an NSError in
// RSDErrorDomain with code RSDErrorUnsupported whose message names it; Objective-C exceptions are caught
// here too, so Swift never sees one. See docs/research/rox-simd-provenance.md for where each technique
// came from.

#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>
#import <IOSurface/IOSurface.h>

NS_ASSUME_NONNULL_BEGIN

extern NSString *const RSDErrorDomain;

typedef NS_ENUM(NSInteger, RSDErrorCode) {
    RSDErrorUnsupported = 1,
    RSDErrorNotFound = 2,
    RSDErrorNotBooted = 3,
    RSDErrorInternal = 4,
    RSDErrorTimeout = 5,
    RSDErrorNoFrontmostApp = 6,  // the accessibility service answered but named no app
};

typedef NS_ENUM(NSInteger, RSDTouchPhase) {
    RSDTouchDown = 0,
    RSDTouchMove = 1,
    RSDTouchUp = 2,
};

/// The main screen of a booted device, as the simulator's framebuffer reports it.
@interface RSDScreen : NSObject
@property(nonatomic) CGSize pixelSize;  // the framebuffer, always the device's native (portrait) size
@property(nonatomic) uint32_t screenID;
@property(nonatomic) uint32_t orientation;  // UIInterfaceOrientation: 1 portrait, 2 upside down, 3 landscape right, 4 landscape left
@property(nonatomic) uint32_t hidTarget;
@end

/// One accessibility element, frame in points of the device (Swift converts to pixels).
@interface RSDElement : NSObject
@property(nonatomic, copy) NSString *role;
@property(nonatomic, copy, nullable) NSString *subrole;
@property(nonatomic, copy, nullable) NSString *label;
@property(nonatomic, copy, nullable) NSString *value;
@property(nonatomic, copy, nullable) NSString *identifier;
@property(nonatomic) BOOL enabled;
@property(nonatomic) BOOL selected;
@property(nonatomic) CGRect frame;
@property(nonatomic) NSInteger depth;
@end

@interface RSDSnapshot : NSObject
@property(nonatomic) int pid;
@property(nonatomic, copy, nullable) NSString *appName;
@property(nonatomic, copy) NSArray<RSDElement *> *elements;
@end

@interface RSDBridge : NSObject

/// Loads CoreSimulator (and SimulatorKit, AccessibilityPlatformTranslation) for the given developer dir.
+ (nullable instancetype)bridgeWithDeveloperDir:(NSString *)developerDir error:(NSError **)error;

/// Probes every private API rox-simd uses. Each entry: feature, ok (NSNumber BOOL), detail.
+ (NSArray<NSDictionary<NSString *, id> *> *)checkWithDeveloperDir:(NSString *)developerDir;

/// Device type screen info for any device, booted or not: @{ @"w", @"h", @"scale" } in pixels, or nil.
- (nullable NSDictionary<NSString *, NSNumber *> *)deviceTypeScreenForUDID:(NSString *)udid;

/// Device state (CoreSimulator's SimDeviceState: 1 shutdown, 2 booting, 3 booted, 4 shutting down) or -1.
- (NSInteger)stateForUDID:(NSString *)udid;

- (nullable RSDScreen *)screenForUDID:(NSString *)udid error:(NSError **)error;

/// The main screen's framebuffer (BGRA). Retained; the caller locks it to read.
- (nullable IOSurfaceRef)copyFramebufferForUDID:(NSString *)udid error:(NSError **)error CF_RETURNS_RETAINED;

/// Frame callbacks fire on the given queue whenever the screen changes. Returns a token for unregister.
- (nullable NSUUID *)registerScreenCallbacksForUDID:(NSString *)udid
                                              queue:(dispatch_queue_t)queue
                                              frame:(void (^)(void))frame
                                    surfacesChanged:(void (^)(void))surfacesChanged
                                  propertiesChanged:(void (^)(void))propertiesChanged
                                              error:(NSError **)error;
- (void)unregisterScreenCallbacksForUDID:(NSString *)udid token:(NSUUID *)token;

/// Touch at a point in framebuffer pixels. Returns NO with a nil error when the simulator's own move
/// coalescing (about 16 ms) dropped a move; the caller retries later.
- (BOOL)touchUDID:(NSString *)udid phase:(RSDTouchPhase)phase x:(double)x y:(double)y error:(NSError **)error NS_SWIFT_NOTHROW;

/// A key by HID usage (keyboard page 0x07).
- (BOOL)keyUDID:(NSString *)udid usage:(uint32_t)usage down:(BOOL)down error:(NSError **)error;

/// Hardware buttons: home, lock, side, siri, volumeup, volumedown.
- (BOOL)buttonUDID:(NSString *)udid name:(NSString *)name down:(BOOL)down error:(NSError **)error;

/// The frontmost application's pid, from one accessibility request. 0 if there is none. Not on the main thread.
- (int)frontmostPIDForUDID:(NSString *)udid error:(NSError **)error;

/// The frontmost application's accessibility tree. Blocks; never call it on the main thread.
- (nullable RSDSnapshot *)snapshotUDID:(NSString *)udid error:(NSError **)error;

@end

NS_ASSUME_NONNULL_END
