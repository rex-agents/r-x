// Review host overlay (spike). Injected by internal/review into every HTML
// page of the proxied dev server. Lets a reviewer pin notes on elements, draw
// on the page, and leave page-level notes; each is POSTed as JSON to
// /__review/feedback and shown again as pins for everyone on the same path.
// Everything lives in a closed shadow root so the app's CSS can't reach it.
(() => {
  if (window.__reviewHost) return;
  window.__reviewHost = true;
  const API = "/__review/feedback";
  const host = document.createElement("div");
  host.setAttribute("data-review-host", "");
  host.style.cssText = "position:absolute;left:0;top:0;width:0;height:0;z-index:2147483647";
  const root = host.attachShadow({ mode: "closed" });
  root.innerHTML = `<style>
    :host{all:initial}
    *{box-sizing:border-box;font:14px/1.35 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
    .bar{position:fixed;right:16px;bottom:16px;display:flex;gap:6px;padding:6px;background:#111827;border-radius:999px;box-shadow:0 6px 24px #0005}
    .bar button{border:0;border-radius:999px;padding:8px 14px;background:#1f2937;color:#f9fafb;cursor:pointer}
    .bar button.on{background:#f43f5e}
    .bar .count{min-width:20px;padding:0 6px;border-radius:999px;background:#f43f5e;margin-left:6px;font-size:12px}
    .hl{position:absolute;pointer-events:none;outline:2px solid #f43f5e;background:#f43f5e14;border-radius:3px}
    .pin{position:absolute;width:28px;height:28px;margin:-28px 0 0 -2px;border-radius:14px 14px 14px 2px;background:#f43f5e;color:#fff;
      display:flex;align-items:center;justify-content:center;font-weight:700;font-size:13px;box-shadow:0 2px 8px #0006;cursor:pointer}
    .pin.mine{background:#6366f1}
    .tip{position:absolute;width:max-content;max-width:260px;padding:8px 10px;margin:4px 0 0 30px;background:#111827;color:#f9fafb;border-radius:8px;font-size:13px;box-shadow:0 4px 16px #0005;white-space:pre-wrap}
    .pop{position:absolute;width:300px;padding:10px;background:#fff;color:#111827;border-radius:10px;box-shadow:0 10px 40px #0006;border:1px solid #e5e7eb}
    .pop .what{font-size:12px;color:#6b7280;margin-bottom:6px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
    .pop textarea{width:100%;height:84px;resize:vertical;border:1px solid #d1d5db;border-radius:6px;padding:6px}
    .pop .row{display:flex;justify-content:flex-end;gap:6px;margin-top:8px}
    .pop button{border:0;border-radius:6px;padding:6px 12px;cursor:pointer;background:#e5e7eb}
    .pop button.send{background:#f43f5e;color:#fff}
    canvas{position:fixed;inset:0;cursor:crosshair;touch-action:none}
    svg{position:absolute;left:0;top:0;pointer-events:none;overflow:visible}
    .toast{position:fixed;left:50%;bottom:76px;transform:translateX(-50%);background:#111827;color:#fff;padding:8px 14px;border-radius:8px}
    .list{position:fixed;right:16px;bottom:70px;width:320px;max-height:60vh;overflow:auto;background:#fff;color:#111827;border-radius:10px;box-shadow:0 10px 40px #0006;padding:6px}
    .list .item{padding:8px;border-bottom:1px solid #f3f4f6}
    .list .item b{color:#f43f5e;margin-right:6px}
    .list .meta{font-size:12px;color:#6b7280}
  </style>
  <svg class="ink"></svg><div class="layer"></div>
  <div class="bar"><button data-m="pin">📍 Comment</button><button data-m="draw">✏️ Draw</button><button data-m="note">📝 Note</button><button data-m="list">Notes<span class="count">0</span></button></div>`;
  document.documentElement.appendChild(host);
  const $ = (s) => root.querySelector(s);
  const layer = $(".layer"), ink = $(".ink"), count = $(".count");
  let mode = null, notes = [], hl = null, pop = null, canvas = null, list = null;
  const reviewer = () => localStorage.getItem("reviewHostName") || "";

  const viewport = () => ({ w: innerWidth, h: innerHeight, dpr: devicePixelRatio });
  const pageXY = (e) => ({ x: e.clientX + scrollX, y: e.clientY + scrollY });
  const ours = (el) => el === host || host.contains(el);
  const box = (el) => { const r = el.getBoundingClientRect(); return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height }; };

  // A selector that finds the element again: an id or test id when there is
  // one, otherwise a short nth-of-type path.
  function selector(el) {
    const parts = [];
    for (let n = el; n && n.nodeType === 1 && n !== document.documentElement; n = n.parentElement) {
      if (n.id && !/\d{3,}/.test(n.id)) { parts.unshift("#" + CSS.escape(n.id)); break; }
      const tid = n.getAttribute("data-testid");
      if (tid) { parts.unshift(`[data-testid="${CSS.escape(tid)}"]`); break; }
      let i = 1;
      for (let s = n.previousElementSibling; s; s = s.previousElementSibling) if (s.tagName === n.tagName) i++;
      parts.unshift(n.tagName.toLowerCase() + (i > 1 ? `:nth-of-type(${i})` : ""));
      if (parts.length >= 6) break;
    }
    return parts.join(" > ");
  }

  function setMode(m) {
    if (m === "list") { toggleList(); return; }
    mode = mode === m ? null : m;
    root.querySelectorAll(".bar button").forEach((b) => b.classList.toggle("on", b.dataset.m === mode));
    closePop(); clearHL();
    if (canvas) { canvas.remove(); canvas = null; }
    if (mode === "draw") startDraw();
    if (mode === "note") { mode = null; openPop({ kind: "note" }, innerWidth / 2 - 150 + scrollX, innerHeight / 3 + scrollY, "Note on this page"); }
  }
  root.querySelector(".bar").addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) setMode(b.dataset.m); });

  // Pin mode: highlight under the pointer, click to pin.
  function clearHL() { if (hl) { hl.remove(); hl = null; } }
  document.addEventListener("mousemove", (e) => {
    if (mode !== "pin" || pop) return;
    const el = document.elementFromPoint(e.clientX, e.clientY);
    if (!el || ours(el)) return clearHL();
    if (!hl) { hl = document.createElement("div"); hl.className = "hl"; layer.appendChild(hl); }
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
    };
    openPop({ kind: "pin", point: p, element }, p.x, p.y, `<${element.tag}> ${element.selector}`);
  }, true);

  // Draw mode: a full-window canvas; strokes are kept in page coordinates.
  function startDraw() {
    canvas = document.createElement("canvas");
    canvas.width = innerWidth * devicePixelRatio; canvas.height = innerHeight * devicePixelRatio;
    canvas.style.width = innerWidth + "px"; canvas.style.height = innerHeight + "px";
    root.insertBefore(canvas, root.querySelector(".bar"));
    const g = canvas.getContext("2d");
    g.scale(devicePixelRatio, devicePixelRatio);
    g.strokeStyle = "#f43f5e"; g.lineWidth = 4; g.lineCap = g.lineJoin = "round";
    const strokes = []; let cur = null;
    canvas.addEventListener("pointerdown", (e) => { cur = [pageXY(e)]; strokes.push(cur); g.beginPath(); g.moveTo(e.clientX, e.clientY); canvas.setPointerCapture(e.pointerId); });
    canvas.addEventListener("pointermove", (e) => { if (!cur) return; cur.push(pageXY(e)); g.lineTo(e.clientX, e.clientY); g.stroke(); });
    canvas.addEventListener("pointerup", (e) => {
      cur = null;
      const last = strokes[strokes.length - 1].at(-1);
      openPop({ kind: "drawing", strokes }, last.x, last.y, `${strokes.length} stroke(s)`);
    });
  }

  function openPop(draft, x, y, what) {
    closePop();
    pop = document.createElement("div"); pop.className = "pop";
    pop.style.left = Math.min(x, scrollX + innerWidth - 320) + "px"; pop.style.top = Math.min(y + 8, scrollY + innerHeight - 200) + "px";
    pop.innerHTML = `<div class="what"></div><textarea placeholder="What should change?"></textarea>
      <div class="row"><button class="cancel">Cancel</button><button class="send">Send to agent</button></div>`;
    pop.querySelector(".what").textContent = what;
    layer.appendChild(pop);
    const ta = pop.querySelector("textarea"); ta.focus();
    pop.querySelector(".cancel").onclick = () => { closePop(); if (draft.kind === "drawing") setMode("draw"); };
    pop.querySelector(".send").onclick = async () => {
      const body = { ...draft, comment: ta.value, url: location.href, title: document.title, viewport: viewport(), reviewer: reviewer() };
      try {
        const r = await fetch(API, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        const out = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(out.error || r.statusText);
        toast(out.delivered === false ? "Saved, but not delivered: " + out.error : "Sent to the agent");
        closePop(); if (draft.kind === "drawing") setMode("draw");
        load();
      } catch (err) { toast("Couldn't send: " + err.message); }
    };
  }
  function closePop() { if (pop) { pop.remove(); pop = null; } }

  function toast(text) {
    const t = document.createElement("div"); t.className = "toast"; t.textContent = text;
    root.appendChild(t); setTimeout(() => t.remove(), 2500);
  }

  // Existing notes on this path, drawn back as pins and ink.
  function place(n) {
    if (n.element) {
      let el = null; try { el = document.querySelector(n.element.selector); } catch {}
      if (el) { const b = box(el); return { x: b.x + n.element.offset.x * b.w, y: b.y + n.element.offset.y * b.h }; }
    }
    return n.point || (n.strokes && n.strokes[0] && n.strokes[0][0]) || null;
  }
  function render() {
    layer.querySelectorAll(".pin,.tip").forEach((p) => p.remove());
    ink.innerHTML = "";
    const here = notes.filter((n) => { try { return new URL(n.url).pathname === location.pathname; } catch { return false; } });
    count.textContent = notes.length;
    here.forEach((n, i) => {
      for (const s of n.strokes || []) {
        const path = document.createElementNS("http://www.w3.org/2000/svg", "polyline");
        path.setAttribute("points", s.map((p) => `${p.x},${p.y}`).join(" "));
        path.setAttribute("fill", "none"); path.setAttribute("stroke", "#f43f5e"); path.setAttribute("stroke-width", "4");
        path.setAttribute("stroke-linecap", "round"); path.setAttribute("stroke-linejoin", "round"); path.setAttribute("opacity", ".85");
        ink.appendChild(path);
      }
      const at = place(n); if (!at) return;
      const pin = document.createElement("div"); pin.className = "pin";
      pin.textContent = notes.indexOf(n) + 1;
      pin.style.left = at.x + "px"; pin.style.top = at.y + "px";
      const tip = document.createElement("div"); tip.className = "tip";
      tip.textContent = (n.reviewer ? n.reviewer + ": " : "") + (n.comment || "(drawing)");
      tip.style.left = at.x + "px"; tip.style.top = at.y - 28 + "px"; tip.hidden = !location.hash.includes("review-tips");
      pin.onclick = () => (tip.hidden = !tip.hidden);
      layer.append(pin, tip);
    });
    if (list) fillList();
  }
  function toggleList() {
    if (list) { list.remove(); list = null; return; }
    list = document.createElement("div"); list.className = "list"; root.appendChild(list); fillList();
  }
  function fillList() {
    list.replaceChildren(...(notes.length ? notes : [{ comment: "No notes yet. Pick 📍 Comment and click anything on the page." }]).map((n, i) => {
      const d = document.createElement("div"); d.className = "item";
      const b = document.createElement("b"); b.textContent = n.id ? i + 1 : "";
      const c = document.createElement("span"); c.textContent = n.comment || "(drawing)";
      const m = document.createElement("div"); m.className = "meta";
      if (n.id) m.textContent = `${n.kind} · ${new URL(n.url).pathname}${n.element ? " · " + n.element.selector : ""}`;
      d.append(b, c, m); return d;
    }));
  }
  async function load() {
    try { notes = await (await fetch(API)).json() || []; } catch { notes = []; }
    render();
  }
  addEventListener("resize", render);
  load();
  if (location.hash.includes("review-list")) toggleList();
})();
