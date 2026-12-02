<!-- Output of scripts/simd-acceptance.sh in a rux macos:xcode guest, 2026-11-30. -->

# rox-simd acceptance, 2026-11-30T08:56:53Z

- macOS 26.6.2 (25G83), Xcode 27.2 Build version 27B52 
- Apple M5 (Virtual), 6 CPUs, 12 GiB
- rox-simd v0.0.0-dev+20261130

```
rox-simd v0.0.0-dev+20261130, Xcode 27.2 (27B52), macOS 26.6.2
developer dir: /Applications/Xcode_27.2.app/Contents/Developer
gui-session ok
lifecycle ok  xcrun simctl
coresimulator ok  SimServiceContext, SimDeviceSet
frames ok  SimScreen, SimDisplayIOSurfaceRenderable
input ok  SimDeviceLegacyHIDClient, IndigoHIDMessageFor{MouseNSEvent,KeyboardArbitrary,Button,HIDArbitrary}
snapshot ok  AXPTranslator, -[SimDevice sendAccessibilityRequestAsync:…]
```

## 1. Boot
- ✅ booted iPhone 17 (FEA761A5-CDF7-4648-80D8-637F2B2BEFAE) in 30509 ms, settled: True
- screen (w, h, scale): (1206, 2622, 3)
## 2. Home screen
- ✅ snapshot of com.apple.SpringBoard lists 12 labelled buttons, Settings among them (783 ms)
## 3. Settings
- launch: {"bundle":"com.apple.Preferences","frontmost":true,"ok":true,"pid":20249}
- ✅ tapped General at (603, 958); About is present (snapshot 1344 ms in the server, 1387 ms end to end)
## 4. Stream

| stream | fps | bytes/s | capture→client p50 / p95 ms | rox-simd CPU (% of a core) |
|---|---|---|---|---|
| format=jpeg&fps=30 | 17.8 | 3649178 | 14.5 / 71.2 | 25 |
| format=jpeg&fps=30&max_width=600 | 23.9 | 1827671 | 9.3 / 49.4 | 26 |
| format=h264&fps=30 | 23.5 | 292414 | 23.4 / 69.9 | 30 |
| format=jpeg&fps=1 | 0.2 | 39889 | 32.9 / 32.9 | 0 |

- ✅ no encoder running after the last viewer left
- rox-simd CPU with no viewers: 0.0 % of a core
## 5. Safari
- key → frame at the client (input, iOS redraw, capture, encode, delivery): {'max': 106.745, 'min': 13.26725, 'n': 10, 'p50': 39.821} ms
- ✅ untypable text refused: Can't type "ï" (U+00EF) with a US keyboard layout. Nothing was typed.
- ✅ typed example.com and pressed enter; the page shows it (safari.png)
## 6. Shutdown
- ✅ shut down

All steps passed.

Notes: fps under swiping is below the 30 cap because frames are produced only when the screen changes, and the swipe driver pauses between swipes (one simctl-free socket call per swipe). On a still screen the stream sends one frame on connect and then nothing. The key → frame time includes iOS's own redraw; the capture → client column is rox-simd's share.
