# rox-simd provenance log

Where each non-obvious technique in `tools/rox-simd` came from. rox-simd is a clean-room implementation of
[rox-simd-spec.md](rox-simd-spec.md). Its author didn't read leaf's code, skills, issues or binaries, didn't read
`leaf-and-review-host.md` or `review-host-phase1.md`, and didn't consult facebook/idb or WebDriverAgent. The only
prior research it used is [ios-sim-feasibility.md](ios-sim-feasibility.md), which has measurements and no code.

All inspection was done on the guest itself: macOS 26.6.2 (25G83), Xcode 27.2 (27B52), iOS 27.2 runtime, with
tools written for the purpose in `/tmp` (not committed):

- `dump`: loads a framework with `dlopen`, then lists every Objective-C class in the image with its properties and
  methods and their type encodings (`objc_copyClassNamesForImage`, `class_copyMethodList`, `class_copyPropertyList`).
  It's a run-time class-dump.
- `proto`: lists protocols matching a pattern with their method descriptions (`objc_copyProtocolList`,
  `protocol_copyMethodDescriptionList`).
- `otool -tV` disassembly of SimulatorKit, `nm -gU` for exported C symbols, and `strings` for its assert messages.

| Technique | Source | Notes |
|---|---|---|
| Getting a `SimDevice`: `+[SimServiceContext sharedServiceContextForDeveloperDir:error:]`, `-defaultDeviceSetWithError:`, `-devicesByUDID` | `dump` of CoreSimulator.framework | Lifecycle itself stays on public `simctl`. |
| Device type screen size and scale (`-[SimDeviceType mainScreenSize]`, `mainScreenScale`) | `dump` of CoreSimulator | Used for `devices` on shut-down devices. `profile.plist` in the device type bundle has no screen size. |
| Display ports: `-[SimDevice io]` → `ioPorts` → `-descriptor`. The main display is the descriptor conforming to `SimDisplayIOSurfaceRenderable` whose `-state` has `displayClass == 0` | `dump` and `proto`, then a probe printing each port's class and protocol conformances on a booted iPhone 17 | The ports are `ROCKRemoteProxy` objects, which aren't KVC-compliant. Call methods with `objc_msgSend`, never `valueForKey:`. There are four `com.apple.framebuffer.display` ports: LCD (class 0, screenID 1, 1206×2622) plus TVOut, Wireless and Resizable (class 1). |
| Frames: `-[SimDisplayIOSurfaceRenderable framebufferSurface]` (a BGRA IOSurface) and `-[SimScreen registerScreenCallbacksWithUUID:callbackQueue:frameCallback:surfacesChangedCallback:propertiesChangedCallback:]` | `proto` (the `SimScreen` protocol), then a probe counting callbacks | `frameCallback` fires only when the screen changes: 0 calls in 3 s on a still home screen. That gives "no steady frame rate when still" for free. Reading the IOSurface needs no Screen Recording permission. |
| Screen geometry: `-[SimScreen screenProperties]` → `pixelSize`, `screenID`, `screenType`, `uiOrientation` | `proto` (`SimScreenProperties`) | |
| HID client: `SimulatorKit.SimDeviceLegacyHIDClient` `-initWithDevice:error:` and `-sendWithMessage:freeWhenDone:completionQueue:completion:` | `dump` of SimulatorKit | The method's type encoding spells out the whole `IndigoHIDMessageStruct` layout. rox-simd doesn't build messages itself; it calls SimulatorKit's own builders. |
| Message builders and their prototypes: `IndigoHIDMessageForMouseNSEvent(CGPoint *, CGPoint *, IndigoHIDTarget, NSEventType, NSSize, IndigoHIDEdge)`, `IndigoHIDMessageForKeyboardArbitrary(uint32_t, IndigoHIDButtonOp)`, `IndigoHIDMessageForButton(IndigoHIDButtonKeyCode, IndigoHIDButtonOp, IndigoHIDTarget)`, `IndigoHIDMessageForHIDArbitrary(IndigoHIDTarget, uint32_t, uint32_t, IndigoHIDButtonOp)` | `nm -gU` for the names; the prototypes are in SimulatorKit's assert strings (`strings`) | |
| `IndigoHIDButtonOp`: 1 down, 2 up | Disassembly of `IndigoHIDMessageForModifierKeyBit` (`cinc w10, w23, eq`: down → 1, up → 2) | |
| Touch phases: NSEventType 1 (left mouse down), 2 (up), 6 (dragged) | Disassembly of `IndigoHIDMessageForMouseNSEvent` (bit masks 0xa, 0x14, 0xc0 over the event type) | The point is divided by the `NSSize`, so pixels with the pixel size work. The builder returns NULL for a drag less than ~16 ms (0xf423ff ns) after its previous message. rox-simd treats that as "coalesced" and retries the latest move. |
| `IndigoHIDTarget` for a screen: `screenType` 1 or 2 → 1, otherwise `screenID \| 0x40000000` (0x40000001 for the iPhone LCD) | Disassembly of the SimulatorKit function that logs "Failed to determine IndigoHID target because screen properties are not available." | Confirmed: target 1 did nothing on the LCD, while 0x40000001 opened Settings. |
| Button codes: home 0, lock/side 1, Siri 3000 (0xbb8); volume as consumer-page usages 0xe9/0xea through `IndigoHIDMessageForHIDArbitrary` | Disassembly of SimulatorKit's chrome-button handler, which maps consumer usages 0x40 (menu), 0x30 (power) and 0x95 to `IndigoHIDMessageForButton` codes and sends the rest through `HIDArbitrary` | home 0 verified (Settings → home screen). The handler sends 0x191 for home on some devices (a flag in the view); 0 works on iPhone 17. Siri and volume aren't verified visually. |
| Accessibility: `AXPTranslator` (`+sharedInstance`, `-setBridgeTokenDelegate:`, `-setSupportsDelegateTokens:`, `-frontmostApplicationWithDisplayId:bridgeDelegateToken:`, `-macPlatformElementFromTranslation:`) plus a delegate implementing `AXPTranslationTokenDelegateHelper`, whose request callback forwards each `AXPTranslatorRequest` to `-[SimDevice sendAccessibilityRequestAsync:completionQueue:completionHandler:]` | `dump` of AccessibilityPlatformTranslation.framework and CoreSimulator. The delegate protocol was found with `proto`. `SimulatorKit.SimAccessibilityManager` implements the same three methods, which suggested the wiring. | The result is an `NSAccessibilityElement` tree (`AXPMacPlatformElement`) read with public NSAccessibility getters. Frames are in device points. |
| AX calls must not run on the main thread, and the main run loop must be running | A first probe that called from `main` timed out; the same call from a background queue with `CFRunLoopRun()` on main returned in 215 ms | |
| The bridge token is the device's own `-[SimDevice accessibilityPlatformTranslationToken]` (the UDID on Xcode 27) | Debugging: with any other token, the first request works. Later ones, after an app switch, came back empty. Logging showed that the platform elements' translations carried the bare UDID as their token, so the element requests reached the delegate with a token it didn't know. `SimDevice` stamps its own token on the translation objects it decodes. | An earlier "fresh token per snapshot" design failed for the same reason. Checked: alternating Settings, Safari and SpringBoard snapshots all return full trees. |
| AX requests run with the main run loop running (`CFRunLoopRun`, not `dispatchMain`) | Matches the probe that worked. Not shown to be required on its own. | Kept as the safe choice. |
| Frontmost app's bundle id: `simctl spawn <udid> launchctl list`, label `UIKitApplication:<bundle>[…]` for the pid | Reading `launchctl list` output in the simulator | Public simctl. Cached per pid. |
| H.264: VideoToolbox `VTCompressionSession`, AVCC → Annex B with SPS/PPS from the format description | Apple's VideoToolbox and CoreMedia documentation | Public API. |
| WebSocket | RFC 6455 | |
