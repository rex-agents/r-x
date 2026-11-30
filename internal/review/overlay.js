// rux review host overlay. Injected by internal/review into every HTML page of the app under
// review. A reviewer pins notes on elements, draws on the page, or leaves page notes; each is
// POSTed to /__review/feedback and lands in the thread's review queue for the developer. Notes on
// the same path are drawn back as pins for every reviewer.
//
// Everything lives in a closed shadow root, styled with a constructed stylesheet and built
// without innerHTML, so the app's CSS can't reach it and strict CSP / Trusted Types pages work.
(() => {
  if (window.__reviewHost) return;
  window.__reviewHost = true;
  const API = "/__review/";
  const CSS = `
    :host{all:initial}
    *{box-sizing:border-box;font:14px/1.35 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
    .bar{position:fixed;right:16px;bottom:16px;display:flex;gap:6px;padding:6px;background:#111827;border-radius:999px;box-shadow:0 6px 24px #0005;align-items:center}
    .bar button{border:0;border-radius:999px;padding:8px 14px;background:#1f2937;color:#f9fafb;cursor:pointer}
    .bar button.on{background:#f43f5e}
    .bar .who{color:#9ca3af;font-size:12px;padding:0 6px 0 10px;max-width:140px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
    .count{display:inline-block;min-width:20px;padding:0 6px;border-radius:999px;background:#f43f5e;margin-left:6px;font-size:12px}
    .hidden .bar{opacity:.25}
    .hidden .layer,.hidden .ink{display:none}
    .hl{position:absolute;pointer-events:none;outline:2px solid #f43f5e;background:#f43f5e14;border-radius:3px}
    .pin{position:absolute;width:28px;height:28px;margin:-28px 0 0 -2px;border-radius:14px 14px 14px 2px;background:#f43f5e;color:#fff;
      display:flex;align-items:center;justify-content:center;font-weight:700;font-size:13px;box-shadow:0 2px 8px #0006;cursor:pointer}
    .pin.closed{background:#9ca3af}
    .tip{position:absolute;width:max-content;max-width:260px;padding:8px 10px;margin:4px 0 0 30px;background:#111827;color:#f9fafb;border-radius:8px;font-size:13px;box-shadow:0 4px 16px #0005;white-space:pre-wrap}
    .pop{position:absolute;width:300px;max-width:calc(100vw - 24px);padding:10px;background:#fff;color:#111827;border-radius:10px;box-shadow:0 10px 40px #0006;border:1px solid #e5e7eb}
    .pop .what{font-size:12px;color:#6b7280;margin-bottom:6px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
    .pop textarea{width:100%;height:84px;resize:vertical;border:1px solid #d1d5db;border-radius:6px;padding:6px}
    .pop .row{display:flex;justify-content:flex-end;gap:6px;margin-top:8px}
    .pop button{border:0;border-radius:6px;padding:6px 12px;cursor:pointer;background:#e5e7eb}
    .pop button.send{background:#f43f5e;color:#fff}
    canvas{position:fixed;inset:0;cursor:crosshair;touch-action:none}
    svg{position:absolute;left:0;top:0;pointer-events:none;overflow:visible}
    .toast{position:fixed;left:50%;bottom:76px;transform:translateX(-50%);background:#111827;color:#fff;padding:8px 14px;border-radius:8px}
    .list{position:fixed;right:16px;bottom:70px;width:320px;max-width:calc(100vw - 32px);max-height:60vh;overflow:auto;background:#fff;color:#111827;border-radius:10px;box-shadow:0 10px 40px #0006;padding:6px}
    .list .item{padding:8px;border-bottom:1px solid #f3f4f6}
    .list .item b{color:#f43f5e;margin-right:6px}
    .list .meta{font-size:12px;color:#6b7280}
    .list .closed{opacity:.55}
    .list .round{font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:#6b7280;padding:10px 8px 4px}
    .banner{position:fixed;left:50%;top:16px;transform:translateX(-50%);max-width:calc(100vw - 32px);width:max-content;background:#111827;color:#f9fafb;padding:10px 14px;border-radius:10px;box-shadow:0 6px 24px #0005;display:flex;gap:10px;align-items:center}
    .banner button{border:0;border-radius:6px;padding:4px 10px;background:#374151;color:#fff;cursor:pointer}
  `;
  // h builds an element: h("div", {class: "x", onclick: fn}, child, "text", ...).
  const h = (tag, attrs = {}, ...kids) => {
    const el = tag === "svg" || tag === "polyline" ? document.createElementNS("http://www.w3.org/2000/svg", tag) : document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
      else if (k === "class") el.setAttribute("class", v);
      else el.setAttribute(k, v);
    }
    for (const kid of kids) if (kid != null) el.append(kid);
    return el;
  };

  const host = document.createElement("div");
  host.setAttribute("data-review-host", "");
  host.style.cssText = "position:absolute;left:0;top:0;width:0;height:0;z-index:2147483647";
  const root = host.attachShadow({ mode: "closed" });
  const sheet = new CSSStyleSheet();
  sheet.replaceSync(CSS);
  root.adoptedStyleSheets = [sheet];
  const shell = h("div");
  const ink = h("svg", { class: "ink" });
  const layer = h("div", { class: "layer" });
  const count = h("span", { class: "count" }, "0");
  const who = h("span", { class: "who" });
  const buttons = {
    pin: h("button", { "data-m": "pin", title: "Click anything to comment on it" }, "📍 Comment"),
    draw: h("button", { "data-m": "draw", title: "Draw on the page" }, "✏️ Draw"),
    note: h("button", { "data-m": "note", title: "A note about the whole page" }, "📝 Note"),
    list: h("button", { "data-m": "list", title: "All notes" }, "Notes", count),
  };
  const bar = h("div", { class: "bar" }, who, ...Object.values(buttons));
  shell.append(ink, layer, bar);
  root.append(shell);
  document.documentElement.appendChild(host);

  let mode = null, notes = [], hl = null, pop = null, canvas = null, list = null, round = 0;
  const viewport = () => ({ w: innerWidth, h: innerHeight, dpr: devicePixelRatio });
  const pageXY = (e) => ({ x: e.clientX + scrollX, y: e.clientY + scrollY });
  const ours = (el) => el === host || host.contains(el);
  const box = (el) => { const r = el.getBoundingClientRect(); return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height }; };
  const closed = (n) => n.status === "done" || n.status === "sent";
  // Done notes were acted on (the agent ran rux review again): checked. Sent ones are with it now.
  // A drawn check: a glyph would depend on the reviewer's fonts.
  const check = () => h("svg", { viewBox: "0 0 14 14", width: "14", height: "14", style: "position:static;overflow:visible;vertical-align:-2px" },
    h("polyline", { points: "2.5,7.5 5.5,10.5 11.5,3.5", fill: "none", stroke: "currentColor", "stroke-width": "2.2", "stroke-linecap": "round", "stroke-linejoin": "round" }));
  const mark = (n) => (n.status === "done" ? check() : "…");
  const stateText = (n) => (n.status === "done" ? "done: check it" : "with the agent");

  fetch(API + "me").then((r) => r.json()).then((me) => {
    round = me.round || 0;
    if (me.name) who.textContent = me.name + (me.title ? " · " + me.title : "") + (round ? " · round " + (round + 1) : "");
    newRound(me);
    render();
  }).catch(() => {});

  // The first visit in a new round says what changed, once per browser.
  function newRound(me) {
    if (!round) return;
    const key = "rx-review-round:" + me.review;
    try { if (+localStorage.getItem(key) >= round) return; localStorage.setItem(key, String(round)); } catch { return; }
    const ok = h("button", {}, "OK");
    const b = h("div", { class: "banner" }, `Round ${round + 1}: the agent made changes. Grey pins with a check were acted on: try them, and leave new notes.`, ok);
    ok.onclick = () => b.remove();
    shell.append(b); setTimeout(() => b.remove(), 15000);
  }

  // React development builds keep a fiber on each DOM node: the components around the element,
  // and where its JSX is (_debugSource, React 18 and earlier). Anything else gives nothing.
  function reactInfo(el) {
    try {
      let f = null;
      for (let n = el; n && !f; n = n.parentElement) {
        const key = Object.keys(n).find((k) => k.startsWith("__reactFiber$") || k.startsWith("__reactInternalInstance$"));
        if (key) f = n[key];
      }
      const components = []; let source = "";
      for (let i = 0; f && i < 200 && components.length < 6; f = f.return, i++) {
        const s = f._debugSource;
        if (!source && s && s.fileName) source = s.fileName + ":" + s.lineNumber + (s.columnNumber ? ":" + s.columnNumber : "");
        const t = f.type;
        if (!t || typeof t === "string") continue;
        const name = t.displayName || t.name || (t.render && (t.render.displayName || t.render.name)) || (t.type && (t.type.displayName || t.type.name));
        if (name && components[components.length - 1] !== name) components.push(String(name));
      }
      return components.length || source ? { components, source } : {};
    } catch { return {}; }
  }

  // A selector that finds the element again: an id or test id when there is one, otherwise a
  // short nth-of-type path.
  function selector(el) {
    const parts = [];
    for (let n = el; n && n.nodeType === 1 && n !== document.documentElement; n = n.parentElement) {
      if (n.id && !/\d{3,}/.test(n.id)) { parts.unshift("#" + CSS_escape(n.id)); break; }
      const tid = n.getAttribute("data-testid");
      if (tid) { parts.unshift(`[data-testid="${CSS_escape(tid)}"]`); break; }
      let i = 1;
      for (let s = n.previousElementSibling; s; s = s.previousElementSibling) if (s.tagName === n.tagName) i++;
      parts.unshift(n.tagName.toLowerCase() + (i > 1 ? `:nth-of-type(${i})` : ""));
      if (parts.length >= 6) break;
    }
    return parts.join(" > ");
  }
  function CSS_escape(s) { return window.CSS && window.CSS.escape ? window.CSS.escape(s) : s.replace(/[^\w-]/g, "\\$&"); }

  function setMode(m) {
    if (m === "list") { toggleList(); return; }
    mode = mode === m ? null : m;
    for (const [k, b] of Object.entries(buttons)) b.classList.toggle("on", k === mode);
    closePop(); clearHL();
    if (canvas) { canvas.remove(); canvas = null; }
    if (mode === "draw") startDraw();
    if (mode === "note") {
      mode = null; buttons.note.classList.remove("on");
      openPop({ kind: "note" }, innerWidth / 2 - 150 + scrollX, innerHeight / 3 + scrollY, "Note about this page");
    }
  }
  bar.addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) setMode(b.dataset.m); });
  addEventListener("keydown", (e) => {
    if (e.altKey && (e.key === "r" || e.key === "®")) { shell.classList.toggle("hidden"); e.preventDefault(); }
    if (e.key === "Escape" && (mode || pop)) setMode(mode);
  }, true);

  // Comment mode: highlight under the pointer, click or tap to pin.
  function clearHL() { if (hl) { hl.remove(); hl = null; } }
  document.addEventListener("pointermove", (e) => {
    if (mode !== "pin" || pop) return;
    const el = document.elementFromPoint(e.clientX, e.clientY);
    if (!el || ours(el)) return clearHL();
    if (!hl) { hl = h("div", { class: "hl" }); layer.append(hl); }
    const b = box(el);
    Object.assign(hl.style, { left: b.x + "px", top: b.y + "px", width: b.w + "px", height: b.h + "px" });
  }, true);
  document.addEventListener("click", (e) => {
    if (mode !== "pin" || ours(e.target)) return;
    e.preventDefault(); e.stopPropagation();
    if (pop) return;
    const el = e.target, b = box(el), p = pageXY(e);
    const element = {
      selector: selector(el), tag: el.tagName.toLowerCase(),
      text: (el.innerText || el.textContent || "").trim().slice(0, 500),
      html: el.outerHTML.slice(0, 2000), rect: b,
      offset: { x: b.w ? (p.x - b.x) / b.w : 0, y: b.h ? (p.y - b.y) / b.h : 0 },
      ...reactInfo(el),
    };
    openPop({ kind: "pin", point: p, element }, p.x, p.y, `<${element.tag}> ${element.selector}`);
  }, true);

  // Draw mode: a full-window canvas; strokes are kept in page coordinates.
  function startDraw() {
    canvas = h("canvas");
    canvas.width = innerWidth * devicePixelRatio; canvas.height = innerHeight * devicePixelRatio;
    canvas.style.width = innerWidth + "px"; canvas.style.height = innerHeight + "px";
    shell.insertBefore(canvas, bar);
    const g = canvas.getContext("2d");
    g.scale(devicePixelRatio, devicePixelRatio);
    g.strokeStyle = "#f43f5e"; g.lineWidth = 4; g.lineCap = g.lineJoin = "round";
    const strokes = []; let cur = null;
    canvas.addEventListener("pointerdown", (e) => { cur = [pageXY(e)]; strokes.push(cur); g.beginPath(); g.moveTo(e.clientX, e.clientY); canvas.setPointerCapture(e.pointerId); });
    canvas.addEventListener("pointermove", (e) => { if (!cur) return; cur.push(pageXY(e)); g.lineTo(e.clientX, e.clientY); g.stroke(); });
    canvas.addEventListener("pointerup", () => {
      cur = null;
      const last = strokes[strokes.length - 1].at(-1);
      openPop({ kind: "drawing", strokes }, last.x, last.y, `${strokes.length} stroke(s): what should change here?`);
    });
  }

  function openPop(draft, x, y, what) {
    closePop();
    const ta = h("textarea", { placeholder: "What should change?" });
    const send = h("button", { class: "send" }, "Send");
    const cancel = h("button", {}, "Cancel");
    pop = h("div", { class: "pop" }, h("div", { class: "what" }, what), ta, h("div", { class: "row" }, cancel, send));
    pop.style.left = Math.max(scrollX + 12, Math.min(x, scrollX + innerWidth - 320)) + "px";
    pop.style.top = Math.min(y + 8, scrollY + innerHeight - 200) + "px";
    layer.append(pop);
    ta.focus();
    cancel.onclick = () => { closePop(); if (draft.kind === "drawing") setMode("draw"); };
    send.onclick = async () => {
      send.disabled = true;
      const body = { ...draft, comment: ta.value, url: location.href, title: document.title, viewport: viewport(), scroll: { x: scrollX, y: scrollY } };
      try {
        const r = await fetch(API + "feedback", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        const out = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(out.error || r.statusText);
        toast("Sent to the developer");
        closePop(); if (draft.kind === "drawing") setMode("draw");
        load();
      } catch (err) { send.disabled = false; toast("Couldn't send: " + err.message); }
    };
  }
  function closePop() { if (pop) { pop.remove(); pop = null; } }

  function toast(text) {
    const t = h("div", { class: "toast" }, text);
    shell.append(t); setTimeout(() => t.remove(), 2500);
  }

  // Existing notes on this path, drawn back as pins and ink.
  function place(n) {
    if (n.element) {
      let el = null; try { el = document.querySelector(n.element.selector); } catch {}
      if (el) { const b = box(el); return { x: b.x + n.element.offset.x * b.w, y: b.y + n.element.offset.y * b.h }; }
    }
    return n.point || (n.strokes && n.strokes[0] && n.strokes[0][0]) || null;
  }
  const samePath = (n) => { try { return new URL(n.url).pathname === location.pathname; } catch { return false; } };
  function render() {
    layer.querySelectorAll(".pin,.tip").forEach((p) => p.remove());
    ink.replaceChildren();
    count.textContent = notes.filter((n) => !closed(n)).length;
    notes.forEach((n, i) => {
      if (!samePath(n)) return;
      if (!closed(n)) for (const s of n.strokes || []) {
        ink.append(h("polyline", { points: s.map((p) => `${p.x},${p.y}`).join(" "), fill: "none", stroke: "#f43f5e",
          "stroke-width": "4", "stroke-linecap": "round", "stroke-linejoin": "round", opacity: ".85" }));
      }
      const at = place(n); if (!at) return;
      const pin = h("div", { class: "pin" + (closed(n) ? " closed" : ""), title: closed(n) ? stateText(n) : "" }, closed(n) ? mark(n) : String(i + 1));
      pin.style.left = at.x + "px"; pin.style.top = at.y + "px";
      const tip = h("div", { class: "tip" }, (n.reviewer && n.reviewer.name ? n.reviewer.name + ": " : "") + (n.comment || "(drawing)"));
      tip.style.left = at.x + "px"; tip.style.top = at.y - 28 + "px"; tip.hidden = !location.hash.includes("review-tips");
      pin.onclick = () => (tip.hidden = !tip.hidden);
      layer.append(pin, tip);
    });
    if (list) fillList();
  }
  function toggleList() {
    if (list) { list.remove(); list = null; buttons.list.classList.remove("on"); return; }
    list = h("div", { class: "list" }); shell.append(list); buttons.list.classList.add("on"); fillList();
  }
  function fillList() {
    if (!notes.length) { list.replaceChildren(h("div", { class: "item" }, "No notes yet. Pick 📍 Comment and click anything on the page.")); return; }
    // Newest round first, each under its heading.
    const rounds = [...new Set(notes.map((n) => n.round || 0))].sort((a, b) => b - a);
    const items = [];
    for (const r of rounds) {
      if (rounds.length > 1 || r > 0) items.push(h("div", { class: "round" }, `Round ${r + 1}` + (r === round ? " · now" : "")));
      notes.forEach((n, i) => {
        if ((n.round || 0) !== r) return;
        let path = ""; try { path = new URL(n.url).pathname; } catch {}
        const state = closed(n) ? " · " + stateText(n) : "";
        items.push(h("div", { class: "item" + (closed(n) ? " closed" : "") }, h("b", {}, closed(n) ? mark(n) : String(i + 1)), n.comment || "(drawing)",
          h("div", { class: "meta" }, `${n.reviewer && n.reviewer.name ? n.reviewer.name + " · " : ""}${n.kind} · ${path}${state}`)));
      });
    }
    list.replaceChildren(...items);
  }
  async function load() {
    try { const r = await fetch(API + "feedback"); notes = r.ok ? (await r.json()) || [] : []; } catch { notes = []; }
    render();
  }

  // Single-page apps change path without a load: hook history and redraw.
  for (const fn of ["pushState", "replaceState"]) {
    const orig = history[fn];
    history[fn] = function (...args) { const out = orig.apply(this, args); setTimeout(render, 0); return out; };
  }
  addEventListener("popstate", () => setTimeout(render, 0));
  addEventListener("resize", render);
  load();
  setInterval(() => { if (!document.hidden && !pop) load(); }, 15000);
  if (location.hash.includes("review-list")) toggleList();
})();
