#import "SimBridge.h"

#import <AppKit/AppKit.h>
#import <dlfcn.h>
#import <objc/message.h>
#import <objc/runtime.h>

NSString *const RSDErrorDomain = @"rox-simd";

static NSString *const kCoreSimulatorPath = @"/Library/Developer/PrivateFrameworks/CoreSimulator.framework/CoreSimulator";
static NSString *const kAXTranslationPath =
    @"/System/Library/PrivateFrameworks/AccessibilityPlatformTranslation.framework/AccessibilityPlatformTranslation";

// IndigoHIDMessageForButton etc. return calloc'd messages; prototypes from the assert strings in SimulatorKit.
typedef void *(*RSDMouseFn)(CGPoint *, CGPoint *, uint32_t target, NSUInteger eventType, CGSize size, uint32_t edge);
typedef void *(*RSDKeyFn)(uint32_t usage, uint32_t op);
typedef void *(*RSDButtonFn)(uint32_t code, uint32_t op, uint32_t target);
typedef void *(*RSDHIDArbitraryFn)(uint32_t target, uint32_t page, uint32_t usage, uint32_t op);

// IndigoHIDButtonOp
static const uint32_t kOpDown = 1, kOpUp = 2;
// NSEventType values IndigoHIDMessageForMouseNSEvent switches on.
static const NSUInteger kLeftMouseDown = 1, kLeftMouseUp = 2, kLeftMouseDragged = 6;

static NSError *RSDError(RSDErrorCode code, NSString *fmt, ...) NS_FORMAT_FUNCTION(2, 3);
static NSError *RSDError(RSDErrorCode code, NSString *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    NSString *msg = [[NSString alloc] initWithFormat:fmt arguments:ap];
    va_end(ap);
    return [NSError errorWithDomain:RSDErrorDomain code:code userInfo:@{NSLocalizedDescriptionKey : msg}];
}

static NSString *XcodeVersion(void) {
    static NSString *v;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
      NSString *dev = NSProcessInfo.processInfo.environment[@"DEVELOPER_DIR"];
      NSString *plist = [[dev ?: @"" stringByDeletingLastPathComponent] stringByAppendingPathComponent:@"version.plist"];
      NSDictionary *d = [NSDictionary dictionaryWithContentsOfFile:plist];
      v = d[@"CFBundleShortVersionString"] ? [NSString stringWithFormat:@"Xcode %@ (%@)", d[@"CFBundleShortVersionString"], d[@"ProductBuildVersion"]]
                                           : @"this Xcode";
    });
    return v;
}

static NSError *Unsupported(NSString *what) {
    return RSDError(RSDErrorUnsupported, @"%@ is missing or changed in %@; rox-simd doesn't support this Xcode for this feature.", what,
                    XcodeVersion());
}

// Sends a selector after checking the receiver responds to it. Returns NO (and sets *err) if not.
static BOOL Responds(id obj, NSString *className, const char *sel, NSError **err) {
    if (obj && [obj respondsToSelector:sel_registerName(sel)]) return YES;
    if (err) *err = Unsupported([NSString stringWithFormat:@"-[%@ %s]", className, sel]);
    return NO;
}

static id Get(id obj, const char *sel) { return ((id(*)(id, SEL))objc_msgSend)(obj, sel_registerName(sel)); }

#define RSD_TRY(errp, body)                                                                                          \
    @try {                                                                                                           \
        body                                                                                                         \
    } @catch (NSException * ex) {                                                                                    \
        if (errp) *errp = RSDError(RSDErrorUnsupported, @"%@ raised %@: %@", XcodeVersion(), ex.name, ex.reason);  \
    }

@implementation RSDScreen
@end
@implementation RSDElement
@end
@implementation RSDSnapshot
@end

// The accessibility translator calls back into this for every request; we forward them to the device.
@interface RSDAXBridge : NSObject
@property(nonatomic, strong) NSMutableDictionary<NSString *, id> *devices;  // token -> SimDevice
@property(nonatomic) NSTimeInterval timeout;
@end

@implementation RSDAXBridge
- (instancetype)init {
    if ((self = [super init])) {
        _devices = [NSMutableDictionary new];
        _timeout = 3;
    }
    return self;
}
- (id)accessibilityTranslationDelegateBridgeCallbackWithToken:(NSString *)token {
    id device;
    @synchronized(self) {
        device = self.devices[token];
    }
    NSTimeInterval timeout = self.timeout;
    return ^id(id request) {
      Class respClass = NSClassFromString(@"AXPTranslatorResponse");
      if (!device) {
          if (getenv("ROX_SIMD_DEBUG")) fprintf(stderr, "ax request for unknown token %s\n", token.UTF8String);
          return Get(respClass, "emptyResponse");
      }
      __block id response = nil;
      dispatch_semaphore_t sem = dispatch_semaphore_create(0);
      @try {
          ((void (*)(id, SEL, id, id, id))objc_msgSend)(device, sel_registerName("sendAccessibilityRequestAsync:completionQueue:completionHandler:"),
                                                       request, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^(id r) {
                                                         response = r;
                                                         dispatch_semaphore_signal(sem);
                                                       });
      } @catch (NSException *ex) {
          return Get(respClass, "emptyResponse");
      }
      CFAbsoluteTime t0 = CFAbsoluteTimeGetCurrent();
      long timedOut = dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(timeout * NSEC_PER_SEC)));
      if (getenv("ROX_SIMD_DEBUG"))
          fprintf(stderr, "ax request type=%lu attr=%lu %s %.0f ms%s resp.error=%ld result=%s\n",
                  [request respondsToSelector:sel_registerName("requestType")] ? ((NSUInteger(*)(id, SEL))objc_msgSend)(request, sel_registerName("requestType")) : 0,
                  [request respondsToSelector:sel_registerName("attributeType")] ? ((NSUInteger(*)(id, SEL))objc_msgSend)(request, sel_registerName("attributeType")) : 0,
                  token.UTF8String, (CFAbsoluteTimeGetCurrent() - t0) * 1000, timedOut ? " TIMEOUT" : "",
                  [response respondsToSelector:sel_registerName("error")] ? ((long (*)(id, SEL))objc_msgSend)(response, sel_registerName("error")) : -1,
                  [[[Get(response, "resultData") description] substringToIndex:MIN(60, [[Get(response, "resultData") description] length])] UTF8String] ?: "nil");
      if (timedOut) return Get(respClass, "emptyResponse");
      return response ?: Get(respClass, "emptyResponse");
    };
}
- (CGRect)accessibilityTranslationConvertPlatformFrameToSystem:(CGRect)rect withToken:(NSString *)token {
    return rect;
}
- (id)accessibilityTranslationRootParentWithToken:(NSString *)token {
    return nil;
}
@end

@interface RSDBridge ()
@property(nonatomic, strong) id serviceContext;
@property(nonatomic, strong) id deviceSet;
@property(nonatomic) void *simulatorKit;
@property(nonatomic, strong) NSMutableDictionary<NSString *, id> *hidClients;  // udid -> SimDeviceLegacyHIDClient
@property(nonatomic, strong) RSDAXBridge *axBridge;
@property(nonatomic, strong) NSLock *axLock;
@end

@implementation RSDBridge

+ (nullable instancetype)bridgeWithDeveloperDir:(NSString *)developerDir error:(NSError **)error {
    RSDBridge *b = [RSDBridge new];
    b.hidClients = [NSMutableDictionary new];
    b.axLock = [NSLock new];
    if (!dlopen(kCoreSimulatorPath.UTF8String, RTLD_NOW)) {
        if (error) *error = Unsupported(@"CoreSimulator.framework");
        return nil;
    }
    NSString *sk = [developerDir stringByAppendingPathComponent:@"../SharedFrameworks/SimulatorKit.framework/SimulatorKit"];
    b.simulatorKit = dlopen(sk.stringByStandardizingPath.UTF8String, RTLD_NOW);
    dlopen(kAXTranslationPath.UTF8String, RTLD_NOW);  // optional: snapshot reports it if missing

    Class ctxClass = NSClassFromString(@"SimServiceContext");
    if (!Responds(ctxClass, @"SimServiceContext", "sharedServiceContextForDeveloperDir:error:", error)) return nil;
    __block NSError *err = nil;
    RSD_TRY(&err, {
        b.serviceContext = ((id(*)(id, SEL, id, NSError **))objc_msgSend)(
            ctxClass, sel_registerName("sharedServiceContextForDeveloperDir:error:"), developerDir, &err);
        if (b.serviceContext && Responds(b.serviceContext, @"SimServiceContext", "defaultDeviceSetWithError:", &err))
            b.deviceSet = ((id(*)(id, SEL, NSError **))objc_msgSend)(b.serviceContext, sel_registerName("defaultDeviceSetWithError:"), &err);
    })
    if (!b.deviceSet) {
        if (error) *error = err ?: RSDError(RSDErrorInternal, @"CoreSimulator returned no device set");
        return nil;
    }
    return b;
}

#pragma mark - devices

- (nullable id)deviceForUDID:(NSString *)udid error:(NSError **)error {
    NSUUID *uuid = [[NSUUID alloc] initWithUUIDString:udid];
    id dev = nil;
    if (uuid) {
        RSD_TRY(error, {
            if (Responds(self.deviceSet, @"SimDeviceSet", "devicesByUDID", error)) dev = Get(self.deviceSet, "devicesByUDID")[uuid];
        })
    }
    if (!dev && error && !*error) *error = RSDError(RSDErrorNotFound, @"No simulator with udid %@. `rux sim devices` lists them.", udid);
    return dev;
}

- (NSInteger)stateForUDID:(NSString *)udid {
    id dev = [self deviceForUDID:udid error:NULL];
    if (!dev || ![dev respondsToSelector:sel_registerName("state")]) return -1;
    @try {
        return (NSInteger)((NSUInteger(*)(id, SEL))objc_msgSend)(dev, sel_registerName("state"));
    } @catch (NSException *ex) {
        return -1;
    }
}

- (nullable id)bootedDeviceForUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self deviceForUDID:udid error:error];
    if (!dev) return nil;
    NSInteger st = [self stateForUDID:udid];
    if (st != 3) {
        if (error) *error = RSDError(RSDErrorNotBooted, @"Simulator %@ isn't booted. Boot it first (`rux sim boot`).", udid);
        return nil;
    }
    return dev;
}

- (nullable NSDictionary<NSString *, NSNumber *> *)deviceTypeScreenForUDID:(NSString *)udid {
    id dev = [self deviceForUDID:udid error:NULL];
    @try {
        id type = dev ? Get(dev, "deviceType") : nil;
        if (![type respondsToSelector:sel_registerName("mainScreenSize")] || ![type respondsToSelector:sel_registerName("mainScreenScale")])
            return nil;
        CGSize size = ((CGSize(*)(id, SEL))objc_msgSend)(type, sel_registerName("mainScreenSize"));
        float scale = ((float (*)(id, SEL))objc_msgSend)(type, sel_registerName("mainScreenScale"));
        return @{@"w" : @(size.width), @"h" : @(size.height), @"scale" : @(scale)};
    } @catch (NSException *ex) {
        return nil;
    }
}

#pragma mark - screen

// The descriptor of the device's main display port (displayClass 0).
- (nullable id)mainDisplayForDevice:(id)dev error:(NSError **)error {
    id found = nil;
    RSD_TRY(error, {
        if (!Responds(dev, @"SimDevice", "io", error)) return nil;
        id io = Get(dev, "io");
        if (!Responds(io, @"SimDeviceIOClient", "ioPorts", error)) return nil;
        for (id port in Get(io, "ioPorts")) {
            if (![port respondsToSelector:sel_registerName("descriptor")]) continue;
            id desc = Get(port, "descriptor");
            if (![desc conformsToProtocol:NSProtocolFromString(@"SimDisplayIOSurfaceRenderable")] ||
                ![desc respondsToSelector:sel_registerName("state")])
                continue;
            id state = Get(desc, "state");
            if (![state respondsToSelector:sel_registerName("displayClass")]) continue;
            if (((unsigned short (*)(id, SEL))objc_msgSend)(state, sel_registerName("displayClass")) == 0) {
                found = desc;
                break;
            }
        }
        if (!found && error && !*error) *error = Unsupported(@"A SimDisplayIOSurfaceRenderable port with displayClass 0");
    })
    return found;
}

- (nullable RSDScreen *)screenForUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return nil;
    id desc = [self mainDisplayForDevice:dev error:error];
    if (!desc) return nil;
    RSDScreen *s = nil;
    RSD_TRY(error, {
        if (!Responds(desc, @"SimScreen", "screenProperties", error)) return nil;
        id props = Get(desc, "screenProperties");
        for (NSString *sel in @[ @"pixelSize", @"screenID", @"screenType", @"uiOrientation" ])
            if (!Responds(props, @"SimScreenProperties", sel.UTF8String, error)) return nil;
        s = [RSDScreen new];
        s.pixelSize = ((CGSize(*)(id, SEL))objc_msgSend)(props, sel_registerName("pixelSize"));
        s.screenID = ((uint32_t(*)(id, SEL))objc_msgSend)(props, sel_registerName("screenID"));
        s.orientation = ((uint32_t(*)(id, SEL))objc_msgSend)(props, sel_registerName("uiOrientation"));
        NSUInteger type = ((NSUInteger(*)(id, SEL))objc_msgSend)(props, sel_registerName("screenType"));
        // How SimulatorKit picks the IndigoHID target for a screen: types 1 and 2 use target 1, other
        // screens their screenID with bit 30 set.
        s.hidTarget = (type == 1 || type == 2) ? 1 : (s.screenID | 0x40000000);
    })
    return s;
}

- (nullable IOSurfaceRef)copyFramebufferForUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return NULL;
    id desc = [self mainDisplayForDevice:dev error:error];
    if (!desc) return NULL;
    IOSurfaceRef surf = NULL;
    RSD_TRY(error, {
        if (!Responds(desc, @"SimDisplayIOSurfaceRenderable", "framebufferSurface", error)) return NULL;
        id obj = Get(desc, "framebufferSurface");
        if (obj && CFGetTypeID((__bridge CFTypeRef)obj) == IOSurfaceGetTypeID()) surf = (IOSurfaceRef)CFRetain((__bridge CFTypeRef)obj);
        else if (error) *error = RSDError(RSDErrorInternal, @"The simulator has no framebuffer surface yet (still booting?)");
    })
    return surf;
}

- (nullable NSUUID *)registerScreenCallbacksForUDID:(NSString *)udid
                                              queue:(dispatch_queue_t)queue
                                              frame:(void (^)(void))frame
                                    surfacesChanged:(void (^)(void))surfacesChanged
                                  propertiesChanged:(void (^)(void))propertiesChanged
                                              error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return nil;
    id desc = [self mainDisplayForDevice:dev error:error];
    if (!desc) return nil;
    const char *sel = "registerScreenCallbacksWithUUID:callbackQueue:frameCallback:surfacesChangedCallback:propertiesChangedCallback:";
    if (!Responds(desc, @"SimScreen", sel, error)) return nil;
    NSUUID *token = [NSUUID UUID];
    BOOL ok = NO;
    RSD_TRY(error, {
        ((void (*)(id, SEL, id, id, id, id, id))objc_msgSend)(desc, sel_registerName(sel), token, queue, frame, ^(id _) {
          surfacesChanged();
        }, ^(id _) {
          propertiesChanged();
        });
        ok = YES;
    })
    return ok ? token : nil;
}

- (void)unregisterScreenCallbacksForUDID:(NSString *)udid token:(NSUUID *)token {
    id dev = [self deviceForUDID:udid error:NULL];
    if (!dev) return;
    id desc = [self mainDisplayForDevice:dev error:NULL];
    @try {
        if ([desc respondsToSelector:sel_registerName("unregisterScreenCallbacksWithUUID:")])
            ((void (*)(id, SEL, id))objc_msgSend)(desc, sel_registerName("unregisterScreenCallbacksWithUUID:"), token);
    } @catch (NSException *ex) {
    }
}

#pragma mark - HID

- (void *)symbol:(const char *)name error:(NSError **)error {
    void *p = self.simulatorKit ? dlsym(self.simulatorKit, name) : NULL;
    if (!p && error) *error = Unsupported([NSString stringWithFormat:@"SimulatorKit's %s", name]);
    return p;
}

- (nullable id)hidClientForUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return nil;
    @synchronized(self.hidClients) {
        id client = self.hidClients[udid];
        if (client) return client;
        Class cls = NSClassFromString(@"SimulatorKit.SimDeviceLegacyHIDClient");
        if (!cls) {
            if (error) *error = Unsupported(@"SimulatorKit.SimDeviceLegacyHIDClient");
            return nil;
        }
        if (![cls instancesRespondToSelector:sel_registerName("initWithDevice:error:")] ||
            ![cls instancesRespondToSelector:sel_registerName("sendWithMessage:freeWhenDone:completionQueue:completion:")]) {
            if (error) *error = Unsupported(@"-[SimDeviceLegacyHIDClient initWithDevice:error:] or -sendWithMessage:freeWhenDone:completionQueue:completion:");
            return nil;
        }
        NSError *err = nil;
        RSD_TRY(&err, { client = ((id(*)(id, SEL, id, NSError **))objc_msgSend)([cls alloc], sel_registerName("initWithDevice:error:"), dev, &err); })
        if (!client) {
            if (error) *error = err ?: RSDError(RSDErrorInternal, @"SimDeviceLegacyHIDClient failed to start");
            return nil;
        }
        self.hidClients[udid] = client;
        return client;
    }
}

// Sends a calloc'd message and waits for the simulator to take it. The client frees it.
- (BOOL)send:(void *)message udid:(NSString *)udid error:(NSError **)error {
    id client = [self hidClientForUDID:udid error:error];
    if (!client) {
        free(message);
        return NO;
    }
    __block NSError *sendErr = nil;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    BOOL sent = NO;
    RSD_TRY(error, {
        ((void (*)(id, SEL, void *, BOOL, id, id))objc_msgSend)(client, sel_registerName("sendWithMessage:freeWhenDone:completionQueue:completion:"),
                                                               message, YES, dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^(NSError *e) {
                                                                 sendErr = e;
                                                                 dispatch_semaphore_signal(sem);
                                                               });
        sent = YES;
    })
    if (!sent) return NO;
    if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC)) != 0) {
        // The HID session may have reset (reboot); drop the client so the next call makes a new one.
        @synchronized(self.hidClients) {
            [self.hidClients removeObjectForKey:udid];
        }
        if (error) *error = RSDError(RSDErrorTimeout, @"The simulator didn't take the input event within 2 s");
        return NO;
    }
    if (sendErr) {
        @synchronized(self.hidClients) {
            [self.hidClients removeObjectForKey:udid];
        }
        if (error) *error = RSDError(RSDErrorInternal, @"Sending input failed: %@", sendErr.localizedDescription);
        return NO;
    }
    return YES;
}

- (BOOL)touchUDID:(NSString *)udid phase:(RSDTouchPhase)phase x:(double)x y:(double)y error:(NSError **)error {
    RSDScreen *screen = [self screenForUDID:udid error:error];
    if (!screen) return NO;
    RSDMouseFn fn = (RSDMouseFn)[self symbol:"IndigoHIDMessageForMouseNSEvent" error:error];
    if (!fn) return NO;
    NSUInteger type = phase == RSDTouchDown ? kLeftMouseDown : phase == RSDTouchUp ? kLeftMouseUp : kLeftMouseDragged;
    CGPoint p = CGPointMake(x, y);
    void *m = fn(&p, NULL, screen.hidTarget, type, screen.pixelSize, 0);
    if (!m) {
        if (phase == RSDTouchMove) return NO;  // coalesced by SimulatorKit
        if (error) *error = RSDError(RSDErrorInternal, @"IndigoHIDMessageForMouseNSEvent returned no message");
        return NO;
    }
    return [self send:m udid:udid error:error];
}

- (BOOL)keyUDID:(NSString *)udid usage:(uint32_t)usage down:(BOOL)down error:(NSError **)error {
    RSDKeyFn fn = (RSDKeyFn)[self symbol:"IndigoHIDMessageForKeyboardArbitrary" error:error];
    if (!fn) return NO;
    if (![self bootedDeviceForUDID:udid error:error]) return NO;
    void *m = fn(usage, down ? kOpDown : kOpUp);
    if (!m) {
        if (error) *error = RSDError(RSDErrorInternal, @"IndigoHIDMessageForKeyboardArbitrary returned no message");
        return NO;
    }
    return [self send:m udid:udid error:error];
}

- (BOOL)buttonUDID:(NSString *)udid name:(NSString *)name down:(BOOL)down error:(NSError **)error {
    RSDScreen *screen = [self screenForUDID:udid error:error];
    if (!screen) return NO;
    uint32_t op = down ? kOpDown : kOpUp;
    void *m = NULL;
    // Codes SimulatorKit's chrome buttons send (see the provenance log).
    NSDictionary<NSString *, NSNumber *> *buttons = @{@"home" : @0x0, @"lock" : @0x1, @"side" : @0x1, @"siri" : @0xbb8};
    // Volume goes as consumer-page usages.
    NSDictionary<NSString *, NSNumber *> *consumer = @{@"volumeup" : @0xe9, @"volumedown" : @0xea};
    if (buttons[name]) {
        RSDButtonFn fn = (RSDButtonFn)[self symbol:"IndigoHIDMessageForButton" error:error];
        if (!fn) return NO;
        m = fn(buttons[name].unsignedIntValue, op, screen.hidTarget);
    } else if (consumer[name]) {
        RSDHIDArbitraryFn fn = (RSDHIDArbitraryFn)[self symbol:"IndigoHIDMessageForHIDArbitrary" error:error];
        if (!fn) return NO;
        m = fn(screen.hidTarget, 0x0c, consumer[name].unsignedIntValue, op);
    } else {
        if (error) *error = RSDError(RSDErrorNotFound, @"Unknown button %@", name);
        return NO;
    }
    if (!m) {
        if (error) *error = RSDError(RSDErrorInternal, @"SimulatorKit built no message for button %@", name);
        return NO;
    }
    return [self send:m udid:udid error:error];
}

#pragma mark - accessibility

static NSString *StringValue(id v) {
    if (!v || v == NSNull.null) return nil;
    if ([v isKindOfClass:NSString.class]) {
        NSString *s = [(NSString *)v stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
        return s.length ? s : nil;
    }
    if ([v isKindOfClass:NSAttributedString.class]) return [(NSAttributedString *)v string].length ? [(NSAttributedString *)v string] : nil;
    if ([v isKindOfClass:NSNumber.class]) return [(NSNumber *)v stringValue];
    return [v description];
}

- (void)collect:(id)element depth:(NSInteger)depth into:(NSMutableArray<RSDElement *> *)out {
    if (depth > 64 || out.count > 5000) return;
    RSDElement *e = [RSDElement new];
    e.role = StringValue([element accessibilityRole]) ?: @"AXUnknown";
    e.subrole = StringValue([element accessibilitySubrole]);
    e.label = StringValue([element accessibilityLabel]);
    e.value = StringValue([element accessibilityValue]);
    e.identifier = StringValue([element accessibilityIdentifier]);
    e.enabled = [element respondsToSelector:@selector(isAccessibilityEnabled)] ? [element isAccessibilityEnabled] : YES;
    e.selected = [element respondsToSelector:@selector(isAccessibilitySelected)] ? [element isAccessibilitySelected] : NO;
    e.frame = [element accessibilityFrame];
    e.depth = depth;
    [out addObject:e];
    for (id child in [element accessibilityChildren] ?: @[]) [self collect:child depth:depth + 1 into:out];
}

// Sets up the shared translator once and returns it, or nil with an unsupported error. Call with axLock held.
- (nullable id)translatorForDevice:(id)dev error:(NSError **)error {
    Class trClass = NSClassFromString(@"AXPTranslator");
    if (!trClass) {
        if (error) *error = Unsupported(@"AccessibilityPlatformTranslation's AXPTranslator");
        return nil;
    }
    if (!Responds(dev, @"SimDevice", "sendAccessibilityRequestAsync:completionQueue:completionHandler:", error)) return nil;
    if (!Responds(trClass, @"AXPTranslator", "sharedInstance", error)) return nil;
    id tr = Get(trClass, "sharedInstance");
    for (NSString *sel in @[
             @"setBridgeTokenDelegate:", @"setSupportsDelegateTokens:", @"setAccessibilityEnabled:",
             @"frontmostApplicationWithDisplayId:bridgeDelegateToken:", @"macPlatformElementFromTranslation:"
         ])
        if (!Responds(tr, @"AXPTranslator", sel.UTF8String, error)) return nil;
    if (!self.axBridge) {
        self.axBridge = [RSDAXBridge new];
        ((void (*)(id, SEL, id))objc_msgSend)(tr, sel_registerName("setBridgeTokenDelegate:"), self.axBridge);
        ((void (*)(id, SEL, BOOL))objc_msgSend)(tr, sel_registerName("setSupportsDelegateTokens:"), YES);
        ((void (*)(id, SEL, BOOL))objc_msgSend)(tr, sel_registerName("setAccessibilityEnabled:"), YES);
    }
    return tr;
}

// The token is the device's own accessibilityPlatformTranslationToken (its UDID on Xcode 27): SimDevice
// stamps it on every translation object it decodes, so elements always come back asking with it. Any
// other token works for the first request only.
- (NSString *)axTokenForDevice:(id)dev udid:(NSString *)udid {
    NSString *token = nil;
    if ([dev respondsToSelector:sel_registerName("accessibilityPlatformTranslationToken")]) {
        id t = Get(dev, "accessibilityPlatformTranslationToken");
        if ([t isKindOfClass:NSString.class] && [t length]) token = t;
    }
    if (!token) token = udid.uppercaseString;
    @synchronized(self.axBridge) {
        self.axBridge.devices[token] = dev;
    }
    return token;
}

- (int)frontmostPIDForUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return -1;
    int pid = -1;
    [self.axLock lock];
    RSD_TRY(error, {
        id tr = [self translatorForDevice:dev error:error];
        if (tr) {
            NSString *token = [self axTokenForDevice:dev udid:udid];
            id app = ((id(*)(id, SEL, uint32_t, id))objc_msgSend)(tr, sel_registerName("frontmostApplicationWithDisplayId:bridgeDelegateToken:"), 0, token);
            pid = app && [app respondsToSelector:sel_registerName("pid")] ? ((int (*)(id, SEL))objc_msgSend)(app, sel_registerName("pid")) : 0;
        }
    })
    [self.axLock unlock];
    return pid;
}

- (nullable RSDSnapshot *)snapshotUDID:(NSString *)udid error:(NSError **)error {
    id dev = [self bootedDeviceForUDID:udid error:error];
    if (!dev) return nil;
    RSDSnapshot *snap = nil;
    [self.axLock lock];
    RSD_TRY(error, {
        id tr = [self translatorForDevice:dev error:error];
        if (!tr) {
            [self.axLock unlock];
            return nil;
        }
        NSString *token = [self axTokenForDevice:dev udid:udid];
        id app = ((id(*)(id, SEL, uint32_t, id))objc_msgSend)(tr, sel_registerName("frontmostApplicationWithDisplayId:bridgeDelegateToken:"), 0, token);
        if (app) {
            id root = ((id(*)(id, SEL, id))objc_msgSend)(tr, sel_registerName("macPlatformElementFromTranslation:"), app);
            if (root) {
                snap = [RSDSnapshot new];
                snap.pid = [app respondsToSelector:sel_registerName("pid")] ? ((int (*)(id, SEL))objc_msgSend)(app, sel_registerName("pid")) : 0;
                NSMutableArray *els = [NSMutableArray new];
                [self collect:root depth:0 into:els];
                snap.appName = els.count ? [els[0] label] : nil;
                snap.elements = els;
            }
        }
        if (!snap && error && !*error)
            *error = RSDError(RSDErrorNoFrontmostApp, @"The simulator's accessibility service named no frontmost application");
    })
    [self.axLock unlock];
    return snap;
}

#pragma mark - check

+ (NSArray<NSDictionary<NSString *, id> *> *)checkWithDeveloperDir:(NSString *)developerDir {
    NSMutableArray *out = [NSMutableArray new];
    void (^add)(NSString *, BOOL, NSString *) = ^(NSString *feature, BOOL ok, NSString *detail) {
      [out addObject:@{@"feature" : feature, @"ok" : @(ok), @"detail" : detail ?: @""}];
    };
    NSError *err = nil;
    RSDBridge *b = [RSDBridge bridgeWithDeveloperDir:developerDir error:&err];
    add(@"coresimulator", b != nil, b ? @"SimServiceContext, SimDeviceSet" : err.localizedDescription);
    if (!b) return out;

    // frames: the display port protocol and its selectors
    Protocol *screenP = NSProtocolFromString(@"SimScreen"), *surfP = NSProtocolFromString(@"SimDisplayIOSurfaceRenderable");
    BOOL frames = screenP && surfP;
    NSString *framesDetail = @"SimScreen, SimDisplayIOSurfaceRenderable";
    if (frames) {
        struct objc_method_description d1 = protocol_getMethodDescription(
            screenP, sel_registerName("registerScreenCallbacksWithUUID:callbackQueue:frameCallback:surfacesChangedCallback:propertiesChangedCallback:"), YES, YES);
        struct objc_method_description d2 = protocol_getMethodDescription(surfP, sel_registerName("framebufferSurface"), YES, YES);
        if (!d1.name) frames = NO, framesDetail = @"-[SimScreen registerScreenCallbacksWithUUID:callbackQueue:frameCallback:surfacesChangedCallback:propertiesChangedCallback:]";
        if (!d2.name) frames = NO, framesDetail = @"-[SimDisplayIOSurfaceRenderable framebufferSurface]";
    } else {
        framesDetail = screenP ? @"protocol SimDisplayIOSurfaceRenderable" : @"protocol SimScreen";
    }
    add(@"frames", frames, frames ? framesDetail : [NSString stringWithFormat:@"missing %@", framesDetail]);

    // input
    NSMutableArray *missing = [NSMutableArray new];
    if (!b.simulatorKit) [missing addObject:@"SimulatorKit.framework"];
    for (NSString *sym in @[ @"IndigoHIDMessageForMouseNSEvent", @"IndigoHIDMessageForKeyboardArbitrary", @"IndigoHIDMessageForButton", @"IndigoHIDMessageForHIDArbitrary" ])
        if (b.simulatorKit && !dlsym(b.simulatorKit, sym.UTF8String)) [missing addObject:sym];
    Class hid = NSClassFromString(@"SimulatorKit.SimDeviceLegacyHIDClient");
    if (!hid) [missing addObject:@"SimulatorKit.SimDeviceLegacyHIDClient"];
    else if (![hid instancesRespondToSelector:sel_registerName("sendWithMessage:freeWhenDone:completionQueue:completion:")])
        [missing addObject:@"-[SimDeviceLegacyHIDClient sendWithMessage:freeWhenDone:completionQueue:completion:]"];
    add(@"input", missing.count == 0, missing.count ? [@"missing " stringByAppendingString:[missing componentsJoinedByString:@", "]]
                                                    : @"SimDeviceLegacyHIDClient, IndigoHIDMessageFor{MouseNSEvent,KeyboardArbitrary,Button,HIDArbitrary}");

    // accessibility
    [missing removeAllObjects];
    Class tr = NSClassFromString(@"AXPTranslator");
    if (!tr) [missing addObject:@"AXPTranslator"];
    for (NSString *sel in @[ @"frontmostApplicationWithDisplayId:bridgeDelegateToken:", @"macPlatformElementFromTranslation:", @"setBridgeTokenDelegate:" ])
        if (tr && ![tr instancesRespondToSelector:sel_registerName(sel.UTF8String)]) [missing addObject:[@"-[AXPTranslator " stringByAppendingFormat:@"%@]", sel]];
    Class dev = NSClassFromString(@"SimDevice");
    if (![dev instancesRespondToSelector:sel_registerName("sendAccessibilityRequestAsync:completionQueue:completionHandler:")])
        [missing addObject:@"-[SimDevice sendAccessibilityRequestAsync:completionQueue:completionHandler:]"];
    add(@"snapshot", missing.count == 0, missing.count ? [@"missing " stringByAppendingString:[missing componentsJoinedByString:@", "]]
                                                       : @"AXPTranslator, -[SimDevice sendAccessibilityRequestAsync:…]");
    return out;
}

@end
