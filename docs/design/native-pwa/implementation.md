# Native PWA implementation

The web app uses the existing Work tree and List views, transcript rendering, task roster, settings controls, and live monitor data. The installable manifest and generated mascot icons use the authority's theme. The service worker continues to bypass APIs and event streams.

## Design gaps

- Thread info uses the thread's existing project, status, guest, account and workspace details. For tasks, it lists agents and links to the task PR when reported. A unified list of related PRs and queued plans is TODO. PR cards still render when the transcript supplies them.
- Task results retain the existing comparison table and decision controls, with a full-screen phone detail view for each agent. Desktop Results opens with an agent list and selection-driven detail pane. Compare fields opens the existing comparison table.
- Monitor views use the existing dashboard metrics and cards. The Overview uses separate daily and project charts and Hosts has a host selector. An adjustable history range and per-host guest filtering are TODO.
- Settings uses the existing authority and browser preference controls. Host and account administration in Settings, and an independent system/light/dark appearance preference, are TODO. Light and dark presets are available in Appearance.
