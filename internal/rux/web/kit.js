// rux ui-kit renderer (spike; docs/research/bespoke-ui.md §4). It draws a rux-ui/2 document that
// internal/rux/uikit has already validated and expanded to atoms, so it knows only the atoms in
// uikit/atoms.go, the runtime expressions ($state, $item, $cond, …) and Each. Molecules, organisms
// and templates never reach it. Everything is built with DOM APIs (no innerHTML); agents send
// data, never markup or code. Styles are web/kit.css, written against the primitives (uikit.TokensCSS).
"use strict";
(function () {
  const SVG = "http://www.w3.org/2000/svg";

  // ---- expressions ----
  const ptr = (obj, path) => {
    if (!path || path === "/") return obj;
    let cur = obj;
    for (const raw of String(path).replace(/^\//, "").split("/")) {
      if (cur == null) return undefined;
      cur = cur[raw.replace(/~1/g, "/").replace(/~0/g, "~")];
    }
    return cur;
  };
  const setPtr = (obj, path, v) => {
    const parts = String(path).replace(/^\//, "").split("/");
    let cur = obj;
    parts.slice(0, -1).forEach((p) => { if (cur[p] == null || typeof cur[p] !== "object") cur[p] = {}; cur = cur[p]; });
    cur[parts[parts.length - 1]] = v;
  };
  const dot = (obj, path) => String(path).split(".").reduce((o, k) => (o == null ? undefined : o[k]), obj);
  const truthy = (v) => !(v == null || v === false || v === "" || v === 0 || (Array.isArray(v) && v.length === 0));

  // ctx: {store, items: [{as, value, index}]}
  function itemOf(ctx, path) {
    const segs = String(path).split(".");
    for (let i = ctx.items.length - 1; i >= 0; i--) if (ctx.items[i].as === segs[0]) return segs.length === 1 ? ctx.items[i].value : dot(ctx.items[i].value, segs.slice(1).join("."));
    const top = ctx.items[ctx.items.length - 1];
    return top ? dot(top.value, path) : undefined;
  }
  function ev(v, ctx) {
    if (Array.isArray(v)) return v.map((x) => ev(x, ctx));
    if (!v || typeof v !== "object") return v;
    if ("$state" in v) return ptr(ctx.store.state, v.$state);
    if ("$bindState" in v) return ptr(ctx.store.state, v.$bindState);
    if ("$item" in v) { const r = itemOf(ctx, v.$item); return r === undefined ? v.default : r; }
    if ("$bindItem" in v) return itemOf(ctx, v.$bindItem);
    if ("$index" in v) { const top = ctx.items[ctx.items.length - 1]; return top ? top.index : 0; }
    if ("$cond" in v) return truthy(ev(v.$cond, ctx)) ? ev(v.$then, ctx) : ev(v.$else, ctx);
    if ("$eq" in v) { const [a, b] = ev(v.$eq, ctx); return a === b; }
    if ("$neq" in v) { const [a, b] = ev(v.$neq, ctx); return a !== b; }
    if ("$not" in v) return !truthy(ev(v.$not, ctx));
    if ("$and" in v) return ev(v.$and, ctx).every(truthy);
    if ("$or" in v) return ev(v.$or, ctx).some(truthy);
    if ("$concat" in v) return ev(v.$concat, ctx).map((x) => (x == null ? "" : String(x))).join("");
    if ("$len" in v) { const x = ev(v.$len, ctx); return x == null ? 0 : x.length; }
    if ("$template" in v) return String(v.$template).replace(/\$\{([^}]+)\}/g, (_, p) => { const x = p.startsWith("/") ? ptr(ctx.store.state, p) : itemOf(ctx, p); return x == null ? "" : String(x); });
    if ("$fmt" in v) return fmt(v.$fmt, ev(v.of, ctx));
    const out = {};
    for (const k in v) out[k] = ev(v[k], ctx);
    return out;
  }
  function fmt(kind, x) {
    if (kind === "money") return x == null ? "–" : "$" + Number(x).toFixed(2);
    if (kind === "count") return x == null ? "0" : Number(x).toLocaleString();
    if (kind === "ago") { const s = (Date.now() - new Date(x).getTime()) / 1000; return s < 60 ? "now" : s < 3600 ? Math.round(s / 60) + "m" : s < 86400 ? Math.round(s / 3600) + "h" : Math.round(s / 86400) + "d"; }
    return x == null ? "" : String(x);
  }
  // A binding prop ({"$bindState": path}) gives a setter; anything else is read-only.
  function binder(raw, ctx) {
    if (raw && typeof raw === "object" && "$bindState" in raw) return (v) => ctx.store.set(raw.$bindState, v, true);
    return null;
  }

  // ---- actions ----
  function run(action, ctx, opts) {
    if (!action) return;
    if (Array.isArray(action)) return action.forEach((a) => run(a, ctx, opts));
    const a = ev(action, ctx);
    if (a.set) ctx.store.set(a.set, a.value);
    else if (a.toggle) ctx.store.set(a.toggle, !truthy(ptr(ctx.store.state, a.toggle)));
    else if (a.go) { if (/^#\//.test(a.go)) (opts.onGo || ((h) => { location.hash = h; }))(a.go); }
    else if (a.action) (opts.onAction || (() => {}))(a.action, a.params || {}, ctx.store.state);
  }

  // ---- DOM helpers ----
  function h(tag, cls, kids) {
    const el = document.createElement(tag);
    if (cls) el.className = cls;
    for (const k of [].concat(kids || [])) if (k != null && k !== false) el.append(k);
    return el;
  }
  const ICONS = {
    calendar: "M8 2v4M16 2v4M3 10h18M5 4h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z",
    list: "M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01",
    tree: "M6 3a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM18 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM18 15a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM9 6h3a3 3 0 0 1 3 3v3M9 6c3 0 6 2 6 12",
    sidebar: "M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zM9 3v18M15 9l-3 3 3 3",
    search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM21 21l-4.3-4.3",
    folder: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
    "folder-plus": "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM12 10v6M9 13h6",
    spark: "M12 2v5M12 17v5M2 12h5M17 12h5M4.9 4.9l3.5 3.5M15.6 15.6l3.5 3.5M4.9 19.1l3.5-3.5M15.6 8.4l3.5-3.5",
    pulse: "M22 12h-4l-3 9L9 3l-3 9H2",
    gear: "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z",
    compose: "M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z",
    more: "M5 12h.01M12 12h.01M19 12h.01",
    info: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM12 16v-4M12 8h.01",
    back: "M15 18l-6-6 6-6", chevron: "M9 18l6-6-6-6", "chevron-down": "M6 9l6 6 6-6",
    paperclip: "M21.4 11.1l-9.2 9.2a6 6 0 0 1-8.5-8.5l9.2-9.2a4 4 0 0 1 5.7 5.7l-9.2 9.2a2 2 0 0 1-2.8-2.8l8.5-8.5",
    "arrow-up": "M12 19V5M5 12l7-7 7 7", stop: "M6 6h12v12H6z", check: "M20 6L9 17l-5-5", x: "M18 6L6 18M6 6l12 12",
    sliders: "M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6",
    contrast: "M12 2a10 10 0 1 0 0 20zM12 2a10 10 0 0 1 0 20",
    sparkle: "M12 3l1.9 5.8L20 10l-6.1 1.9L12 18l-1.9-6.1L4 10l6.1-1.2z",
    users: "M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2M9 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM23 21v-2a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8",
    play: "M6 4l14 8-14 8z", pause: "M7 4h3v16H7zM14 4h3v16h-3z", plus: "M12 5v14M5 12h14", minus: "M5 12h14",
    expand: "M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7", dollar: "M12 1v22M17 5H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6", split: "M3 3h18v18H3zM12 3v18",
  };
  function icon(name, size) {
    const px = { sm: 14, md: 16, lg: 18, xl: 22 }[size || "md"];
    const s = document.createElementNS(SVG, "svg");
    for (const [k, v] of Object.entries({ width: px, height: px, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": 2, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" })) s.setAttribute(k, v);
    const p = document.createElementNS(SVG, "path");
    p.setAttribute("d", ICONS[name] || ICONS.more);
    s.append(p);
    return s;
  }
  // Inline markdown: `code`, **bold**, [text](#/route or https://…). Text nodes only.
  function md(text) {
    const out = [];
    const re = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)\s]+)\)/g;
    let last = 0, m;
    const s = String(text ?? "");
    while ((m = re.exec(s))) {
      if (m.index > last) out.push(s.slice(last, m.index));
      if (m[1] != null) out.push(h("code", "k-code", m[1]));
      else if (m[2] != null) out.push(h("b", null, m[2]));
      else { const a = h("a", "k-link tone-accent", m[3]); if (/^(#\/|https:\/\/)/.test(m[4])) a.href = m[4]; out.push(a); }
      last = re.lastIndex;
    }
    if (last < s.length) out.push(s.slice(last));
    return out;
  }
  const tone = (el, t, prop) => { if (t) el.style[prop || "color"] = `var(--${t})`; };

  // ---- atoms ----
  const W = { sidebar: "264px", details: "264px", nav: "220px", reading: "760px", composer: "760px", wide: "952px", tile: "16px" };
  const A = {
    Box(p, kids, ctx, opts) {
      const el = h(p.as && p.as !== "div" ? p.as : "div", "k-box");
      const st = el.style;
      if (p.dir === "row") el.classList.add("row");
      if (p.dir === "grid") { el.classList.add("grid"); st.gridTemplateColumns = p.cols ? `repeat(${p.cols}, minmax(${p.minCol ? Math.min(p.minCol, 260) + "px" : "0"}, 1fr))` : `repeat(auto-fit, minmax(${p.minCol || 200}px, 1fr))`; }
      if (p.gap != null) st.gap = `var(--s${p.gap})`;
      if (p.pad != null) st.padding = `var(--s${p.pad})`;
      if (p.padx != null) st.paddingInline = `var(--s${p.padx})`;
      if (p.pady != null) st.paddingBlock = `var(--s${p.pady})`;
      if (p.align) st.alignItems = { start: "flex-start", end: "flex-end" }[p.align] || p.align;
      if (p.justify) st.justifyContent = { start: "flex-start", end: "flex-end", between: "space-between" }[p.justify] || p.justify;
      if (p.wrap) st.flexWrap = "wrap";
      if (p.grow) el.classList.add("grow");
      if (p.surface && p.surface !== "none") st.background = `var(--${p.surface})`;
      if (p.border && p.border !== "none") {
        const b = `1px solid var(--${p.border})`;
        if (!p.edge) st.border = b;
        else if (p.edge === "y") { st.borderTop = b; st.borderBottom = b; }
        else st["border" + p.edge[0].toUpperCase() + p.edge.slice(1)] = b;
      }
      if (p.radius) st.borderRadius = `var(--r-${p.radius})`;
      if (p.width && p.width !== "auto") { if (p.width === "full") st.width = "100%"; else { st[p.width === "reading" || p.width === "composer" || p.width === "wide" ? "maxWidth" : "width"] = W[p.width]; if (p.width === "reading" || p.width === "composer" || p.width === "wide") st.width = "100%"; else st.flex = "none"; } }
      if (p.height === "full") el.classList.add("hfull");
      if (p.height === "screen") el.classList.add("hscreen");
      if (p.scroll) el.classList.add("scroll");
      if (p.center) st.marginInline = "auto";
      if (p.sticky) el.classList.add("sticky-" + p.sticky);
      if (p.shadow && p.shadow !== "none") el.classList.add("sh-" + p.shadow);
      if (p.hideOn) el.classList.add("hide-" + p.hideOn);
      if (p.selected) el.classList.add("sel");
      if (p.dots) el.classList.add("dots");
      if (p.rail) { st.borderLeft = `1px solid var(--${p.rail})`; }
      if (p.press) { el.classList.add("press"); el.tabIndex = 0; el.addEventListener("click", (e) => { e.stopPropagation(); run(p.press, ctx, opts); }); }
      el.append(...kids());
      return el;
    },
    Spacer: () => h("div", "k-spacer"),
    Divider(p) { const el = h("div", "k-divider" + (p.text ? " text" : "")); if (p.text) el.append(h("span", null, md(p.text))); return el; },
    Text(p) {
      const el = h("span", "k-text t-" + (p.step || "body"));
      if (p.weight) el.classList.add("w-" + p.weight);
      tone(el, p.tone);
      if (p.mono) el.classList.add("mono");
      if (p.truncate) el.classList.add("trunc");
      if (p.nowrap) el.classList.add("nowrap");
      if (p.upper) el.classList.add("upper");
      if (p.wrap) el.classList.add("wrap");
      if (p.grow) el.classList.add("grow");
      if (p.hand) el.classList.add("hand");
      if (p.align) el.style.textAlign = p.align;
      el.append(...(p.md ? md(p.text) : [String(p.text ?? "")]));
      return el;
    },
    Icon(p) { const el = h("span", "k-icon" + (p.spin ? " spin" : ""), icon(p.name, p.size)); tone(el, p.tone); return el; },
    Badge(p) { const el = h("span", "k-badge " + (p.variant || "soft") + (p.mono ? " mono" : "")); el.style.setProperty("--t", `var(--${p.tone || "muted"})`); if (p.dot) el.append(h("i")); el.append(String(p.text ?? "")); return el; },
    Dot(p) { return h("span", "k-dot " + (p.status || "muted") + (p.size === "md" ? " md" : "")); },
    Avatar(p) { const el = h("span", "k-avatar " + (p.shape || "circle") + " " + (p.size || "md"), String(p.text ?? "").slice(0, 2)); el.style.setProperty("--t", `var(--${p.tone || "accent"})`); return el; },
    Kbd: (p) => h("kbd", "k-kbd", String(p.text)),
    Link(p, _k, ctx, opts) {
      const el = h("a", "k-link t-" + (p.step || "body"), String(p.text ?? ""));
      tone(el, p.tone);
      if (p.href && /^(#\/|https:\/\/)/.test(p.href)) el.href = p.href;
      if (p.press) el.addEventListener("click", (e) => { e.preventDefault(); run(p.press, ctx, opts); });
      return el;
    },
    Code: (p) => h(p.block ? "pre" : "code", "k-code" + (p.block ? " block" : ""), String(p.code ?? "")),
    Caret: () => h("span", "k-caret"),
    Button(p, _k, ctx, opts) {
      const el = h("button", "k-btn " + (p.variant || "default") + " " + (p.size || "md") + (p.round ? " round" : "") + (p.full ? " full" : ""));
      el.type = "button";
      if (p.label) el.append(String(p.label));
      if (p.icon) el.append(icon(p.icon, "sm"));
      if (p.press) el.addEventListener("click", () => run(p.press, ctx, opts));
      return el;
    },
    IconButton(p, _k, ctx, opts) {
      const el = h("button", "k-ibtn " + (p.size || "md") + (p.selected ? " sel" : "") + (p.surface ? " filled" : ""), icon(p.icon, { sm: "md", md: "lg", lg: "xl" }[p.size || "md"]));
      el.type = "button";
      el.setAttribute("aria-label", p.label || p.icon);
      el.title = p.label || "";
      tone(el, p.selected ? "accent" : p.tone);
      if (p.surface) el.style.background = `var(--${p.surface})`;
      if (p.press) el.addEventListener("click", () => run(p.press, ctx, opts));
      return el;
    },
    Input(p, _k, ctx, _o, raw) {
      const el = document.createElement(p.multiline ? "textarea" : "input");
      el.className = "k-input t-" + (p.step || "body") + (p.mono ? " mono" : "");
      if (p.multiline) el.rows = p.rows || 3;
      if (p.placeholder) el.placeholder = p.placeholder;
      el.value = p.value ?? "";
      const set = binder(raw.value, ctx);
      if (set) el.addEventListener("input", () => set(el.value));
      return el;
    },
    Toggle(p, _k, ctx, _o, raw) {
      const el = h("button", "k-toggle" + (truthy(p.value) ? " on" : ""), h("i"));
      el.type = "button"; el.setAttribute("role", "switch"); el.setAttribute("aria-checked", truthy(p.value));
      if (p.label) el.setAttribute("aria-label", p.label);
      el.addEventListener("click", () => { const set = binder(raw.value, ctx); if (set) { set(!truthy(p.value)); ctx.store.rerender(); } });
      return el;
    },
    Checkbox(p, _k, ctx, _o, raw) {
      const el = h("button", "k-check" + (truthy(p.value) ? " on" : ""), truthy(p.value) ? icon("check", "sm") : null);
      el.type = "button"; el.setAttribute("role", "checkbox"); el.setAttribute("aria-checked", truthy(p.value));
      el.addEventListener("click", () => { const set = binder(raw.value, ctx); if (set) { set(!truthy(p.value)); ctx.store.rerender(); } });
      return el;
    },
    Segmented(p, _k, ctx, _o, raw) {
      const el = h("div", "k-seg " + (p.size || "md"));
      for (const o of p.options || []) {
        const v = typeof o === "object" ? o.value : o, label = typeof o === "object" ? o.label ?? o.value : o;
        const b = h("button", null, p.icons ? icon(label) : String(label));
        b.type = "button"; b.setAttribute("aria-pressed", String(v === p.value));
        b.addEventListener("click", () => { const set = binder(raw.value, ctx); if (set) { set(v); ctx.store.rerender(); } });
        el.append(b);
      }
      return el;
    },
    Select(p, _k, ctx, _o, raw) {
      if (p.plain) {
        const el = h("button", "k-pick", [p.label ? h("span", "k-text tone-muted", p.label + " ") : null, h("b", null, String(p.value ?? "")), icon("chevron-down", "sm")]);
        el.type = "button";
        return el;
      }
      const el = h("select", "k-select");
      for (const o of p.options || []) { const v = typeof o === "object" ? o.value : o; const op = h("option", null, String(typeof o === "object" ? o.label ?? v : o)); op.value = v; op.selected = v === p.value; el.append(op); }
      const set = binder(raw.value, ctx);
      if (set) el.addEventListener("change", () => set(el.value));
      return el;
    },
    ProgressBar(p) {
      const el = h("div", "k-bar " + (p.size || "md"), h("i"));
      el.firstChild.style.width = Math.max(0, Math.min(1, (p.value || 0) / (p.max || 1))) * 100 + "%";
      el.firstChild.style.background = `var(--${p.tone || "accent"})`;
      return el;
    },
    ProgressRing(p) {
      const f = Math.max(0, Math.min(1, (p.value || 0) / (p.max || 1))), C = 2 * Math.PI * 15.5;
      const s = document.createElementNS(SVG, "svg");
      s.setAttribute("viewBox", "0 0 36 36"); s.setAttribute("class", "k-ring");
      const c = (stroke, dash) => { const e = document.createElementNS(SVG, "circle"); for (const [k, v] of Object.entries({ cx: 18, cy: 18, r: 15.5, fill: "none", stroke, "stroke-width": 3.5, "stroke-linecap": "round", transform: "rotate(-90 18 18)" })) e.setAttribute(k, v); if (dash) e.setAttribute("stroke-dasharray", dash); return e; };
      s.append(c("var(--line)"), c(`var(--${p.tone || "ok"})`, `${f * C} ${C}`));
      return h("span", "k-ringwrap", [s, p.label ? h("span", "k-ringlabel", String(p.label)) : null]);
    },
    Chart(p) {
      const series = p.series || [], labels = p.labels || [], H = p.height || 180, W0 = 720, padL = 46, padB = 26;
      const data = series[0]?.data || [], max = Math.max(1, ...series.flatMap((s) => s.data || []));
      const s = document.createElementNS(SVG, "svg");
      s.setAttribute("viewBox", `0 0 ${W0} ${H + padB}`); s.setAttribute("class", "k-chart"); s.setAttribute("preserveAspectRatio", "none");
      const add = (tag, attrs, text) => { const e = document.createElementNS(SVG, tag); for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v); if (text != null) e.textContent = text; s.append(e); };
      const ticks = p.yTicks || 4;
      for (let i = 0; i <= ticks; i++) {
        const y = H - (H * i) / ticks + 4, v = (max * i) / ticks;
        add("line", { x1: padL, x2: W0, y1: y, y2: y, stroke: "var(--line)", "stroke-width": 1 });
        add("text", { x: padL - 8, y: y + 4, "text-anchor": "end", class: "k-axis" }, Number.isInteger(v) ? v : v.toFixed(2).replace(/0$/, ""));
      }
      const bw = (W0 - padL) / Math.max(1, data.length);
      data.forEach((d, i) => { const hh = (H * d) / max; add("rect", { x: padL + i * bw + bw * 0.12, y: H - hh + 4, width: bw * 0.76, height: hh, fill: "var(--accent)", opacity: 0.85 }); });
      labels.forEach((l, i) => { if (l) add("text", { x: padL + i * bw + bw / 2, y: H + padB - 2, "text-anchor": "middle", class: "k-axis" }, l); });
      return h("div", "k-chartwrap", s);
    },
    Table(p) {
      const cols = (p.columns || []).map((c) => (typeof c === "string" ? { key: c, label: c } : c));
      const t = h("table", "k-table");
      const hr = h("tr");
      cols.forEach((c) => { const th = h("th", c.align === "right" ? "r" : null, c.label ?? c.key); hr.append(th); });
      t.append(h("thead", null, hr));
      const tb = h("tbody");
      for (const r of p.rows || []) { const tr = h("tr"); cols.forEach((c, i) => tr.append(h("td", (c.align === "right" ? "r" : "") + (c.mono ? " mono" : ""), String((Array.isArray(r) ? r[i] : r[c.key]) ?? "")))); tb.append(tr); }
      t.append(tb);
      return h("div", "k-tablewrap", t);
    },
    NodeMap(p) {
      const wrap = h("div", "k-nodemap"), layer = h("div", "k-nodelayer");
      const CW = 240, CX = 390, RY = 118, pos = {};
      const svg = document.createElementNS(SVG, "svg");
      svg.setAttribute("class", "k-nodeedges");
      layer.append(svg);
      for (const n of p.nodes || []) {
        const x = n.col * CX, y = n.row * RY;
        pos[n.id] = { x, y };
        const card = h("div", "k-node" + (n.selected ? " sel" : ""), [
          h("div", "k-node-t", [h("span", "k-dot " + (n.status || "ok")), h("b", null, n.title)]),
          n.sub ? h("div", "k-node-s" + (n.warn ? " warn" : ""), n.sub) : null,
          n.meta ? h("div", "k-node-s", n.meta) : null,
        ]);
        card.style.left = x + "px"; card.style.top = y + "px"; card.style.width = CW + "px";
        layer.append(card);
      }
      for (const e of p.edges || []) {
        const a = pos[e.from], b = pos[e.to];
        if (!a || !b) continue;
        const x1 = a.x + CW, y1 = a.y + 41, x2 = b.x, y2 = b.y + 41, mx = (x1 + x2) / 2;
        const path = document.createElementNS(SVG, "path");
        path.setAttribute("d", `M${x1} ${y1} C${mx} ${y1} ${mx} ${y2} ${x2} ${y2}`);
        path.setAttribute("fill", "none"); path.setAttribute("stroke", "var(--line3)"); path.setAttribute("stroke-width", "1.5");
        svg.append(path);
      }
      wrap.append(layer);
      // Centre the first node, as the app's tree view does.
      requestAnimationFrame(() => {
        const first = (p.nodes || [])[0];
        if (!first) return;
        const r = wrap.getBoundingClientRect();
        layer.style.transform = `translate(${r.width / 2 - (pos[first.id].x + CW / 2)}px, ${r.height / 2 - (pos[first.id].y + 41)}px)`;
      });
      return wrap;
    },
  };

  function node(n, ctx, opts) {
    if (n.visible !== undefined && !truthy(ev(n.visible, ctx))) return [];
    const raw = n.props || {};
    if (n.type === "Each") {
      const list = ev(raw.of, ctx) || [];
      const out = [];
      list.forEach((item, index) => {
        const c = { store: ctx.store, items: [...ctx.items, { as: raw.as || "item", value: item, index }] };
        for (const k of n.children || []) out.push(...node(k, c, opts));
      });
      if (!list.length && raw.empty) out.push(h("div", "k-text tone-muted", String(ev(raw.empty, ctx))));
      return out;
    }
    const fn = A[n.type];
    if (!fn) return [h("div", "k-err", "unknown atom " + n.type)];
    const p = {};
    for (const k in raw) p[k] = k === "press" ? raw[k] : ev(raw[k], ctx);
    const kids = () => (n.children || []).flatMap((k) => node(k, ctx, opts));
    const el = fn(p, kids, ctx, opts, raw);
    if (n.from && el.dataset) el.dataset.kit = n.from.join(" ");
    return [el];
  }

  // render(expanded, {onAction(name, params, state), onGo(hash)}) → element. State changes from
  // controls redraw; typing into a bound input updates state without redrawing.
  function render(doc, opts = {}) {
    const host = h("div", "k-root");
    const store = {
      state: structuredClone(doc.state || {}),
      set(path, v, quiet) { setPtr(this.state, path, v); if (!quiet) this.rerender(); },
      rerender() { host.replaceChildren(...node(doc.root, { store, items: [] }, opts)); },
      patch(p) { merge(this.state, p); this.rerender(); },
    };
    store.rerender();
    host.kit = store;
    return host;
  }
  // RFC 7396 merge patch: what `rux ui patch` sends.
  function merge(target, patch) {
    for (const k in patch) {
      if (patch[k] === null) delete target[k];
      else if (typeof patch[k] === "object" && !Array.isArray(patch[k]) && target[k] && typeof target[k] === "object") merge(target[k], patch[k]);
      else target[k] = patch[k];
    }
  }
  window.ruxKit = { render, atoms: Object.keys(A).concat("Each") };
})();
