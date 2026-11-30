# Research: a live voice assistant in rux (web app and TUI)

*2026-11-30. Research spike, no code changed. Sources were read on this date. "Unverified" marks anything I found only in third-party write-ups or couldn't confirm in vendor docs.*

**Question:** can rux get a live voice assistant in the web app and/or the TUI, using Claude, Codex or Antigravity?

**Short answer:** yes, but not the way the question frames it. Claude Code, Codex CLI and Antigravity all have voice modes now, but each one lives inside its own UI and none can be driven from a third-party app. rux can get live voice in two ways:

1. **A speech-to-speech "voice front" model.** OpenAI's Realtime API or Google's Gemini Live, using an API key, sits in front of the lead and drives rux through the same tools threads use.
2. **A cascade.** Speech-to-text, then the existing Claude Code or Codex thread unchanged, then text-to-speech. This keeps subscriptions working, because the text loop doesn't change.

The web app is the right first surface. The TUI can do it, with caveats.

## 1. What each vendor offers (late 2026)

### Anthropic

- **Claude API: no audio in or out, and no realtime endpoint.** The API features overview lists text, vision (images) and PDFs, plus tools, MCP and so on. It lists no audio modality ([platform.claude.com features overview](https://platform.claude.com/docs/en/build-with-claude/overview), read 2026-11-30). One blog claims a `/v1/audio/stream` endpoint ([datastudios.org](https://www.datastudios.org/post/claude-voice-conversation-features-explained-with-capabilities-limits-and-real-world-use-cases)). It contradicts the docs and every other source, so treat it as false.
- **Claude Code `/voice`.** Launched 2026-03-03 and later rolled out to all paid plans. It is push-to-talk dictation into the prompt (hold Space), speech-to-text only, with no spoken replies. It needs a Claude.ai sign-in and does not use tokens. Anthropic said it is a Claude Code feature for people, not for the SDK or API ([TechCrunch 2026-03-03](https://techcrunch.com/2026/03/03/claude-code-rolls-out-a-voice-mode-capability/); [claudelog](https://claudelog.com/faqs/what-is-voice-mode-in-claude-code/)). rux runs `claude -p` headless in guests, so there is nothing to hook into there.
- **Claude apps.** The consumer apps have had voice mode since May 2025. It isn't exposed to developers.
- **Subscriptions in third-party apps.** Since 2026-02-19, Anthropic's terms forbid using Free, Pro or Max OAuth tokens outside Claude Code and Claude.ai. Later 2026 wording reportedly allows the *unmodified Claude Code binary* signed in with the user's own subscription, even when a platform hosts it, which is what rux's threads do. Building a voice layer *on* a subscription token is not allowed ([WinBuzzer 2026-02-19](https://winbuzzer.com/2026/02/19/anthropic-bans-claude-subscription-oauth-in-third-party-apps-xcxwbn/); [zbuild timeline](https://www.zbuild.io/resources/news/opencode-blocked-anthropic-2026), whose later entries are unverified). **Upshot:** Claude can be the *brain* behind voice, either as the lead thread or through an API key with a cascade, but it can't be the voice.

### OpenAI

- **Realtime API (GA).** The current model is `gpt-realtime-2.1` (text, audio and image in; text and audio out; 128k context; function calling). A `gpt-realtime-2.1-mini` also exists. Older `gpt-realtime`, `gpt-realtime-mini` and `gpt-4o-realtime` shut down on **2027-01-20**. Pricing for 2.1, per 1M tokens: audio $32 in, $0.40 cached, $64 out; text $4 in, $24 out ([model page](https://developers.openai.com/api/docs/models/gpt-realtime-2.1); [deprecations](https://developers.openai.com/api/docs/deprecations)). Mini is reported at $10 in and $20 out for audio ([MarkTechPost 2026-07-06](https://www.marktechpost.com/2026/07/06/openai-gpt-realtime-2-1-mini-reasoning-realtime-api/), unverified against the pricing page).
- **Transports** ([WebRTC guide](https://developers.openai.com/api/docs/guides/realtime-webrtc)):
  - The browser uses WebRTC to `POST /v1/realtime/calls`. It can authenticate in two ways:
    - an **ephemeral client secret** that the server mints with `POST /v1/realtime/client_secrets` (TTL 10 s to 2 h, default 600 s, per [forasoft](https://www.forasoft.com/blog/article/openai-realtime-api-webrtc-sip-websockets-integration)), or
    - the **unified interface**, where the browser sends its SDP to *our* server and the server posts it to OpenAI with the real key. The browser never holds any credential.
  - A **sideband WebSocket** (`wss://api.openai.com/v1/realtime?call_id=…`) lets the server attach to the same call, then update instructions and **answer tool calls server-side** ([server-side controls](https://developers.openai.com/api/docs/guides/voice-server-controls)).
  - WebSocket from a server is also supported.
- **Tools.** Function tools are supported, and so is `type: "mcp"` with remote MCP servers (allow-list and `require_approval`) ([Realtime with tools](https://developers.openai.com/api/docs/guides/realtime-mcp)). OpenAI's cloud calls MCP servers itself, so they must be reachable from the internet. rux's MCP is tailnet-only, so it has to use **function tools answered over the sideband**.
- **GPT-Live** (`gpt-live-1.1`, `/v1/live/sessions`) is a newer voice layer that hands tools off to a Responses model. It is reported at about $0.05/min for the voice layer, billed per second, with 15 s billed up front ([tech-insider](https://tech-insider.org/openai-realtime-api-gpt-live-1-setup-2026/), unverified). It's an alternative, but Realtime is simpler for a tool-driving assistant.
- **Speech-to-text and text-to-speech for a cascade:**
  - Speech-to-text: `gpt-transcribe` (reported $0.0045/min) and `gpt-live-transcribe` ($0.017/min). `whisper-1`, `gpt-4o-transcribe` and `gpt-4o-mini-transcribe` shut down **2027-02-26**.
  - Text-to-speech: `tts-1`, `tts-1-hd` and `gpt-4o-mini-tts` shut down **2027-01-06**. The replacement OpenAI names is `gpt-realtime-2.1-mini`, so OpenAI TTS now effectively means the Realtime API ([deprecations](https://developers.openai.com/api/docs/deprecations); prices via [developersdigest](https://www.developersdigest.tech/models/speech/openai), unverified).
- **Codex CLI voice.** Dictation arrived in 0.105 and was removed in 0.118. 0.155 (2026-09-17) added experimental `/voice` *conversations*, and 0.156 (2026-09-22) turned them on by default (F8; turn off with `features.realtime_conversation = false`) ([Daniel Vaughan 2026-09-22](https://codex.danielvaughan.com/2026/09/22/voice-on-by-default-v0156-codex-cli-identity-shift/); [codex-trace #303](https://github.com/PixelPaw-Labs/codex-trace/issues/303)).
  - **ChatGPT sign-in:** reportedly, when signed in with ChatGPT, Codex places WebRTC calls at `chatgpt.com/backend-api/codex/realtime/calls`, billed to the plan, and the WebSocket transport needs an API key. Several third-party projects drive this through the Codex app-server (`thread/realtime`) ([t3code-voice PR #55](https://github.com/thomaseude/t3code-voice/pull/55); [nuaai #15](https://github.com/tylerdotai/nuaai/issues/15)). **Unverified and undocumented.** It is a private backend, and I would not build on it before OpenAI documents it. rux's `rux codex-bridge` uses `codex exec`, not the app-server.
  - **The public Realtime API needs an OpenAI API key.** A ChatGPT sign-in doesn't work for it.

### Google: Antigravity and Gemini Live

- **Antigravity** is Google's agentic coding IDE and CLI (`agy`). **Voice mode** shipped in v2.29 (2026-11-06; CLI 1.5.0+, `/voice live` or F6). It is powered by **Gemini Live**:
  - you can steer, interrupt, and approve permission prompts by voice, but destructive actions need an on-screen click;
  - it works only in local conversations, one at a time, and not in print mode;
  - `agy mic-serve` with `ANTIGRAVITY_MIC` forwards a local mic to an SSH session.

  It signs in with your account and plan limits ([docs](https://antigravity.google/docs/voice-mode/); [blog](https://antigravity.google/blog/antigravity-voice-mode/); [Thurrott](https://www.thurrott.com/dev/343617/google-antigravity-gets-remote-agents-voice-mode-more)). **No API or SDK exposes voice to third-party apps.** The Antigravity SDK is for custom Python agents, and its docs don't connect it to voice. rux doesn't run Antigravity as an engine today in any case.
- **Gemini Live API** is the realistic Google option:
  - Models: `gemini-3.8-live` (GA 2026-09-15), `gemini-3.8-live-extended-thinking` and `gemini-3.1-flash-live-preview`.
  - Price on the paid tier: audio $3/1M in (**$0.005/min**) and $12/1M out (**$0.018/min**). There is also a free tier ([pricing](https://aistudio.google.com/docs/pricing)).
  - **Ephemeral tokens** (`POST /v1beta/auth_tokens`) are WebSocket-only and Live-API-only. They expire after 30 min by default, must start a session within 1 min, and allow one use by default. They can lock the model and config (`liveConnectConstraints`), so system instructions stay server-side ([ephemeral tokens](https://aistudio.google.com/docs/live-api/ephemeral-tokens)).
  - Sessions reconnect about every 10 min through `sessionResumption`.
  - Function calling is supported. There's no sideband, so the *browser* receives tool calls and has to relay them to the authority.
  - A Google account or Gemini subscription can't be used from a third-party app; it needs an API key (`GEMINI_API_KEY`, already a rux harness provider).

### Comparison

| | Speech-to-speech API for 3rd parties | Tools from voice | Keys off the client | Subscription usable from rux | ~Cost/min (published or derived) |
| --- | --- | --- | --- | --- | --- |
| Claude API | **No** (text, images, PDF only) | n/a | n/a | No (ToS) | cascade only |
| Claude Code `/voice` | No (dictation in its own TUI, no speech out) | n/a | n/a | Only inside Claude Code | free |
| OpenAI Realtime 2.1 | **Yes** (WebRTC, WebSocket, SIP) | function + remote MCP; **sideband** runs tools on our server | unified interface (no client secret) or ephemeral secret | No for the public API; Codex's ChatGPT path is undocumented | ~$0.10 (2.1), ~$0.03 (mini); derived from token prices, rises with long contexts |
| Codex CLI `/voice` | No API (TUI and app-server only) | inside Codex | n/a | Yes, inside Codex (unverified, private backend) | plan quota |
| Antigravity voice | No API (app and CLI only) | inside Antigravity | n/a | Inside Antigravity only | plan limits |
| Gemini Live 3.8 | **Yes** (WebSocket) | function calling, relayed by the client | ephemeral tokens, config-locked | No (API key) | **$0.005 in + $0.018 out** (published) |
| Cascade (STT → thread → TTS) | n/a | the thread's own tools | STT and TTS keys at the authority | **Yes**: the thread still runs Claude Code or Codex on the subscription | STT $0.003–0.017 + TTS; zero with on-device |

## 2. Architectures for rux

What rux already gives us:

- `server.callManagerTool(mgr, name, raw)` in `internal/rux/manager.go` is the tool dispatcher behind `/mcp`. It covers `start_thread`, `list_threads`, `send_message`, `read_thread`, `interrupt_thread` and more.
- Lead-scoped local sessions exist (`internal/rux/localsession.go`).
- The vault can return an `openai` credential (`internal/rux/authority_proxy.go`).
- `github.com/coder/websocket` is already a dependency.
- The web app is served over `tailscale serve`, so it is **HTTPS with a real certificate**. That is a secure context, so `getUserMedia` and WebRTC are allowed. `http://127.0.0.1:7700` is also a secure context.
- `index.html` sets no CSP of its own, so the browser can reach `api.openai.com` today. Add a CSP later with `connect-src` for the vendor.

### 2a. Web app: realtime voice front (recommended)

```
phone mic ──WebRTC audio──────────────▶ api.openai.com (gpt-realtime-2.1[-mini])
   │  SDP offer                                  ▲ sideband WS (call_id), real key
   └──HTTPS──▶ authority POST /api/voice/call ───┘   tool calls → callManagerTool(lead scope)
```

1. The browser creates an RTCPeerConnection with the mic track and posts the SDP to `POST /api/voice/call`.
2. The authority posts it to `/v1/realtime/calls` with the real key from the vault (the unified interface), using a session config it sets: instructions, voice, and the tool list. It returns the SDP answer.
3. The authority then opens the sideband WebSocket and answers every `function_call` there with `callManagerTool` under a voice-session scope (like the lead). **No key or token reaches the phone**, and tool execution never runs in the browser.
4. Audio goes straight from the phone to OpenAI, so latency stays at speech-to-speech levels (sub-second).

Design notes:

- **The voice agent is a front, not the worker.** It should be a thin dispatcher with the tools `send_message` (to the lead or a thread), `read_thread`, `list_threads`, `thread_stats`, `start_thread`, and maybe `interrupt_thread`. Coding stays in the threads.
- When a thread finishes a turn, the authority can push a short summary into the live session with `conversation.item.create` over the sideband, so the assistant can say "the tests pass on branch x".
- A Gemini Live variant works the same way, except the authority mints a config-locked ephemeral token and the browser opens the WebSocket. The browser then has to forward `toolCall` messages to `POST /api/voice/tool`, and audio needs PCM worklets, not WebRTC. That is more client code and a weaker trust boundary, but about 4–5x cheaper per minute.

**Mobile Safari and PWA constraints:**

- iOS PWAs support `getUserMedia` (since 13.4), but **Home Screen apps re-prompt for the mic on every launch**, an open WebKit bug filed 2026-10-12 ([sanad-agent #422](https://github.com/EastStarAI/sanad-agent/issues/422), citing WebKit 327237).
- Start the mic from a tap. Create or resume the AudioContext in the same gesture, and reuse one capture stream ([Sam Eddy](https://samueleddy.com/writing/ios-safari-audio-sessions/)).
- **No background audio or mic.** Locking the phone or switching apps ends the session ([MagicBell](https://www.magicbell.com/blog/pwa-ios-limitations-safari-support-complete-guide)). Design for "talk while the app is open", and let push notifications cover the rest.
- In the EU, iOS PWAs open in Safari tabs.
- The vendor connection (`api.openai.com`) comes from the phone's own network. That's fine, but it means the phone needs internet, not just the tailnet.

### 2b. Cascade: STT → existing thread → TTS

Steps:

1. **Speech-to-text.** Pick one:
   - Web Speech API: free, but flaky in standalone iOS PWAs, so test it.
   - Browser-recorded audio (MediaRecorder) posted to the authority, which calls `gpt-transcribe` ($0.0045/min) or a local whisper.cpp or MLX server.
2. **The text goes into the existing composer path**, `sendToLead()` or `POST /api/threads/{id}/messages`, unchanged.
3. **Text-to-speech.** Pick one:
   - the browser's `speechSynthesis`, free and on-device, with Apple voices on iOS;
   - authority-side TTS: OpenAI's standalone TTS shuts down 2027-01-06, so the options are Gemini TTS, ElevenLabs, or local (Piper, Kokoro, macOS `say`).
4. Speak only the final assistant text, or a one-line summary that a cheap model writes.

Trade-offs:

- **Pro:** this works with **Claude Code and Codex subscriptions**, because nothing changes for the agent. It is also the smallest change: a mic button on the composer, plus a speak toggle.
- **Con:** latency is the agent's turn time, seconds to minutes, not conversation speed. There's no barge-in. It's walkie-talkie, not live.

### 2c. TUI

- **Builds:** release builds are `CGO_ENABLED=0` (`.goreleaser.yaml`), so cgo audio libraries (PortAudio, malgo/miniaudio) are out unless the macOS build changes.
- **Capture and playback:** shell out instead:
  - capture with `sox`/`rec` or `ffmpeg -f avfoundation -i :0`;
  - play with `afplay`, or `ffplay`/`play`;
  - or a small optional helper binary, like Antigravity's `agy mic-serve`.
- **Mic permission:** macOS attributes it to the **terminal app** (Terminal, iTerm, Ghostty), which asks once. Over SSH, the mic belongs to the remote machine, so a forwarding helper is needed.
- **Push-to-talk:** Bubble Tea v1.3 (go.mod) gets no key-release events, so hold-to-talk isn't possible. Use toggle-to-talk (press to start, press to stop) or voice activity detection.
- **Transport:** in a realtime design, the TUI streams 24 kHz PCM over the Realtime WebSocket. The authority can be the relay, and the tools path is the same sideband or relay as above.
- **Fit:** the cascade is the natural fit, with a key in `authtui/chat.go` that records, transcribes and drops the text into the composer. Realtime voice in the TUI is feasible but second priority.

### 2d. Local and private

- **Speech-to-text:**
  - whisper.cpp server (`--port`, OpenAI-compatible `/inference`), or `mlx-whisper` / Lightning-Whisper-MLX on Apple silicon (near real time on M-series);
  - macOS on-device recognition through the Speech framework (needs a small Swift helper; Go has no binding).
- **Text-to-speech:** Piper, Kokoro, or macOS `say`. The authority already runs on the Mac.
- **Brain:** any model, including the `ollama` and `lmstudio` providers rux already has.
- **The result is the cascade (2b)** with zero cloud audio, higher latency, and no barge-in. A fully local speech-to-speech model exists only as research-grade options, and I didn't evaluate them.

## 3. Recommendation

**First prototype, about one week: web app, OpenAI Realtime voice front, sideband tools, the lead as the brain.**

Day by day:

1. **Days 1–2:** add `internal/rux/voice.go`:
   - `POST /api/voice/call` (SDP in, SDP out; owner only, through the same `--allow-user` and tailnet checks as the rest of the app; not on the members or guest mux);
   - a sideband client on `coder/websocket`;
   - a session config with instructions that use the authority name ("You are jarvis…"), a voice, and function tools mapped to a **voice tool allow-list** that calls `callManagerTool` with the lead as `mgr`.
2. **Day 3:** in `internal/rux/web/index.html`, add a mic button beside send in `composer()` and a voice sheet (connect, level meter, live transcript, hang-up). It shows the `oai-events` transcript deltas.
3. **Day 4:** push thread wake-ups for the lead's children into the live session as short system items. Add a cost meter from `response.done` usage.
4. **Day 5:** iOS testing (permission re-prompts, AudioContext gesture, lock-screen teardown) and a doc page under `docs/rux/`.

**Also cheap, and worth doing in the same week:** the cascade mic button.

- Web Speech, or MediaRecorder posting to the authority's speech-to-text, fills the composer.
- An optional `speechSynthesis` read-out of replies.

It works for subscription-only users, who have no OpenAI API key.

**Code areas:**

- `internal/rux/voice.go` (new): the call endpoint, sideband, tool mapping.
- `authority_proxy.go`: reuse the vault `Credential(ctx, "voice", "openai")`. Note that the `local` source may fall back to Codex's saved auth, which is a ChatGPT token and won't work for Realtime, so require a real `OPENAI_API_KEY`.
- `manager.go`: a voice scope for `callManagerTool`.
- `index.html`: the mic UI.
- Later: `authtui/chat.go` for the TUI cascade.
- `harness.json`: a `voice_model` setting.

**Security:**

- **Mic:** capture only after an explicit tap, with a visible "live" state and auto-hangup after N minutes idle. No background capture is possible on iOS anyway.
- **Credentials:** with the unified interface plus sideband, the phone holds *no* credential. If we use ephemeral client secrets or Gemini tokens instead:
  - give them TTL ≤ 60 s to start a session and one use;
  - lock the model, instructions and tools in the token config;
  - mint only for the owner login, never for members or shared links.
- **Tool permissions:** start with read and message tools only (`list_threads`, `read_thread`, `thread_stats`, `send_message`). Gate `start_thread`, `interrupt_thread` and `remove_thread` behind a spoken confirmation plus an on-screen tap, like Antigravity's rule for destructive actions. **Never** expose `remove_thread` by voice alone.
  - Treat transcripts as untrusted input: anyone near the phone can talk to it, and thread output read aloud can carry prompt injection back into the voice agent.
  - Log every voice-originated tool call into the lead's events (`rux_voice_tool`).
- **Data:** audio goes to OpenAI or Google under API terms. Say so in settings. Offer the local cascade for private projects (zones).
- **Cost:** realtime sessions re-bill the growing context on every response, so cap session length and show the meter. Mini is about 3x cheaper and probably good enough for a dispatcher.

**Rough cost per minute of conversation:**

- `gpt-realtime-2.1`: about $0.10/min, derived from $32/$64 per 1M at about 600 input and 1,200 output audio tokens a minute.
- `gpt-realtime-2.1-mini`: about $0.03/min.
- Gemini 3.8 Live: about $0.023/min, published.
- Cascade with `gpt-transcribe`: about $0.005/min plus TTS, plus the thread's normal model cost; on-device speech is free.

**Open questions for the user:**

1. Do you have, or want, an OpenAI or Gemini **API key** for voice? Realtime voice can't run on a Claude, ChatGPT or Google subscription from rux. Subscription-only means the cascade.
2. Live conversation (Realtime: a front agent that dispatches) or dictate-and-listen (cascade: talk to the lead or thread directly)? Or both, as tiers?
3. Should the voice agent *be* the lead, or a front that relays to the lead? Relaying keeps one source of truth, and the lead stays Claude.
4. Which tools may voice use without a tap? Is `start_thread` by voice acceptable?
5. Priority between phone and TUI? Does the TUI need realtime, or is dictation enough?
6. OpenAI or Gemini? Gemini is about 4x cheaper, but tools run through the browser. OpenAI has the sideband and cleaner key handling.
7. Is it acceptable to send audio to a vendor, or must some projects stay local-only?
8. Is the undocumented Codex ChatGPT-plan realtime path worth watching, in case OpenAI documents it for app-server clients?
