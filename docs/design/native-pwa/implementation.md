# Native PWA implementation

The web app uses the existing Work tree and List views, transcript rendering, task roster, settings controls, and live monitor data. The installable manifest and generated mascot icons use the authority's theme. The service worker continues to bypass APIs and event streams.

## Design gaps

- Thread info uses the thread's existing project, status, guest, account and workspace details. A unified inspector that joins ordinary thread agents, PRs and queued plans is TODO. PR cards still render when the transcript supplies them.
- Task results retain the existing comparison table and decision controls, with a full-screen phone detail view for each agent. The desktop artboard’s selection-driven split pane is TODO.
- Monitor views use the existing dashboard metrics and cards. An adjustable history range and the artboard's exact chart and host-card layouts are TODO.
- Settings uses the existing authority and browser preference controls. Host and account administration in Settings, and an independent system/light/dark appearance preference, are TODO. Light and dark presets are available in Appearance.
