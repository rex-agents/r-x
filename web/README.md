# rux next

A ground-up web app for rux: a themeable design system on React Aria Components, every block
registered in a [json-render](https://github.com/vercel-labs/json-render) catalog, and
[dockview](https://dockview.dev) tiling (split, tabs, float, pop out, maximize, saved layouts).

On first run you connect an agent CLI installed on the host (Claude Code or Codex) and describe
the setup you want. The agent writes a theme plus workspaces of panels from the catalog. The app
validates and repairs the result, so a bad answer never breaks the screen. Change anything later
with ⌘K.

Served by `rux serve` at `/next/`; the classic app at `/` is unchanged.

## Layout

- `src/ds/`: the design system: tokens and theme engine (`theme.ts`, with WCAG contrast
  enforcement), color math, fonts, components (React Aria), styles.
- `src/render/`: the json-render catalog (what the agent may use) and registry (how it renders).
- `src/blocks/`: live rux blocks: threads, chat, fleet, host, spend, theme studio.
- `src/shell/`: workspaces (dockview), onboarding, command bar, the compose prompt and validation.
- `src/app/`: API client, app state (localStorage), the shared agent run.

## Develop

```sh
cd web && npm ci
npm run dev        # http://localhost:5173/next/, API proxied to a running rux serve on :7700
npm run build      # writes ../internal/rux/web/next (commit it); or `make web` from the repo root
```

Links: `?starter=command-center|focus|ops` loads a starter and `?thread=<id>` selects a thread.
Dev only: `#dev-setup` loads `public/dev-setup.txt` (raw agent output) through the real parser, and
`#nolive` skips the live event stream (for headless screenshots).
