// The review host's device page for iOS simulator reviews (sim.go). It shows the simulator's
// JPEG stream on a canvas, newest frame first, sends touches, keys and buttons, and takes notes
// (pins, drawings, notes on the screen) into the review queue. Coordinates sent are screen pixels
// of the device's current orientation, from the stream's hello/size messages.
(() => {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const screen = $("screen"), marks = $("marks"), phone = $("phone"), stage = $("stage");
  const sctx = screen.getContext("2d"), mctx = marks.getContext("2d");

  let dev = { w: 0, h: 0, orientation: "" }; // the screen in pixels
  let ws = null, retry = 500, mode = "use", frozen = false;
  let lastTs = 0, heldTs = 0, frames = 0, decoding = false, pending = null;
  let note = null; // {kind, point, strokes}
  let down = null, lastMove = 0, stroke = null;

  // ---- connection ----
  function status(text, cls) {
    const s = $("status");
    s.textContent = text;
    s.className = "status" + (cls ? " " + cls : "");
  }
  function toast(text, ms) {
    const t = $("toast");
    t.textContent = text;
    t.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => (t.hidden = true), ms || 3500);
  }
  function maxWidth() {
    const w = screen.getBoundingClientRect().width || 390;
    return Math.max(320, Math.min(1600, Math.round(w * (window.devicePixelRatio || 1))));
  }
  function connect() {
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    ws = new WebSocket(proto + "//" + location.host + "/__review/sim/stream?max_width=" + maxWidth() + "&fps=30");
    ws.binaryType = "arraybuffer";
    ws.onopen = () => { retry = 500; status("connected"); };
    ws.onmessage = (ev) => (typeof ev.data === "string" ? onText(ev.data) : onFrame(ev.data));
    ws.onclose = () => {
      status("reconnecting…", "bad");
      setTimeout(connect, retry);
      retry = Math.min(retry * 2, 8000);
    };
  }
  function send(msg) {
    if (ws && ws.readyState === 1) ws.send(JSON.stringify(msg));
  }
  function onText(text) {
    let m;
    try { m = JSON.parse(text); } catch (e) { return; }
    if (m.type === "hello" || m.type === "size") {
      dev = { w: m.w, h: m.h, orientation: m.orientation || "" };
      layout();
    } else if (m.type === "error") {
      const msg = m.message || (m.error && m.error.message) || "The simulator reported an error.";
      toast(msg, 6000);
      if (m.code === "unreachable" || m.code === "closed") status("not available", "bad");
    } else if (m.type === "held") {
      heldTs = m.ts;
    }
  }
  function onFrame(buf) {
    if (buf.byteLength < 9) return;
    const dv = new DataView(buf);
    if (dv.getUint8(0) !== 1) return; // only JPEG (1) for now
    const ts = Number(dv.getBigUint64(1));
    // Newest wins: a frame that arrives while one decodes replaces any still waiting.
    pending = { ts, blob: new Blob([new Uint8Array(buf, 9)], { type: "image/jpeg" }) };
    if (!decoding) paint();
  }
  async function paint() {
    decoding = true;
    while (pending) {
      const p = pending;
      pending = null;
      try {
        const bmp = await createImageBitmap(p.blob);
        if (!frozen) {
          if (screen.width !== bmp.width || screen.height !== bmp.height) {
            screen.width = bmp.width;
            screen.height = bmp.height;
            if (!dev.w) { dev = { w: bmp.width, h: bmp.height }; }
            layout();
          }
          sctx.drawImage(bmp, 0, 0);
          lastTs = p.ts;
          if (!frames && $("status").textContent === "connected") status("live", "live");
          frames++;
        }
        if (bmp.close) bmp.close();
      } catch (e) { /* a bad frame: skip it */ }
    }
    decoding = false;
  }
  setInterval(() => {
    if (ws && ws.readyState === 1) status(frozen ? "paused" : "live · " + frames + " fps", frozen ? "" : "live");
    frames = 0;
  }, 1000);

  // ---- layout ----
  function layout() {
    const w0 = dev.w || screen.width, h0 = dev.h || screen.height;
    if (!w0 || !h0) return;
    const r = stage.getBoundingClientRect();
    const availW = r.width - 28 - 20, availH = r.height - 28 - 20;
    const scale = Math.min(availW / w0, availH / h0);
    const w = Math.max(120, Math.floor(w0 * scale)), h = Math.floor(w * h0 / w0);
    for (const c of [screen, marks]) { c.style.width = w + "px"; c.style.height = h + "px"; }
    const dpr = window.devicePixelRatio || 1;
    marks.width = Math.round(w * dpr);
    marks.height = Math.round(h * dpr);
    drawMarks();
  }
  window.addEventListener("resize", layout);

  // A pointer's position in screen pixels.
  function toDev(ev) {
    const r = marks.getBoundingClientRect();
    const w = dev.w || screen.width, h = dev.h || screen.height;
    const x = Math.min(Math.max(ev.clientX - r.left, 0), r.width) / r.width * w;
    const y = Math.min(Math.max(ev.clientY - r.top, 0), r.height) / r.height * h;
    return { x: Math.round(x * 10) / 10, y: Math.round(y * 10) / 10 };
  }
  function drawMarks() {
    mctx.clearRect(0, 0, marks.width, marks.height);
    if (!note) return;
    const w = dev.w || screen.width, sx = marks.width / w, sy = marks.height / (dev.h || screen.height);
    const u = Math.max(2, marks.width / 160);
    mctx.strokeStyle = mctx.fillStyle = "#ef4444";
    mctx.lineCap = mctx.lineJoin = "round";
    mctx.lineWidth = u;
    for (const s of note.strokes || []) {
      mctx.beginPath();
      s.forEach((p, i) => (i ? mctx.lineTo(p.x * sx, p.y * sy) : mctx.moveTo(p.x * sx, p.y * sy)));
      mctx.stroke();
    }
    if (note.point) {
      const x = note.point.x * sx, y = note.point.y * sy;
      mctx.beginPath(); mctx.arc(x, y, u * 6, 0, Math.PI * 2); mctx.stroke();
      mctx.beginPath(); mctx.arc(x, y, u * 1.5, 0, Math.PI * 2); mctx.fill();
    }
  }

  // ---- modes ----
  function setMode(m) {
    mode = m;
    document.body.className = m;
    for (const k of ["use", "pin", "draw"]) $("m-" + k).setAttribute("aria-pressed", String(k === m));
  }
  $("m-use").onclick = () => { cancelNote(); setMode("use"); };
  $("m-pin").onclick = () => { cancelNote(); setMode("pin"); toast("Tap the screen where your comment goes."); };
  $("m-draw").onclick = () => { cancelNote(); setMode("draw"); toast("Draw on the screen, then say what should change."); };
  $("m-note").onclick = () => { cancelNote(); freeze(); note = { kind: "note" }; openComposer("A note about this screen", ""); };
  $("b-home").onclick = () => send({ op: "button", button: "home" });
  $("b-notes").onclick = showNotes;
  $("n-close").onclick = () => ($("notes").hidden = true);

  function freeze() {
    if (frozen) return;
    frozen = true;
    heldTs = lastTs;
    $("paused").hidden = false;
    send({ op: "hold", ts: lastTs }); // the host keeps this frame for the note's screenshot
  }
  function unfreeze() {
    frozen = false;
    $("paused").hidden = true;
    send({ op: "keyframe" });
  }
  function openComposer(title, hint) {
    $("toast").hidden = true;
    $("c-title").textContent = title;
    $("c-hint").textContent = hint;
    $("composer").hidden = false;
    $("comment").focus();
  }
  function cancelNote() {
    note = null;
    $("composer").hidden = true;
    $("comment").value = "";
    drawMarks();
    if (frozen) unfreeze();
  }
  $("c-cancel").onclick = () => { cancelNote(); setMode("use"); };
  $("c-save").onclick = async () => {
    if (!note) return;
    const comment = $("comment").value.trim();
    if (!comment && !(note.strokes && note.strokes.length)) { toast("Write what should change."); return; }
    const body = {
      kind: note.kind, comment, frame: heldTs,
      viewport: { w: innerWidth, h: innerHeight, dpr: window.devicePixelRatio || 1 },
    };
    if (note.point) body.point = note.point;
    if (note.strokes && note.strokes.length) body.strokes = note.strokes;
    $("c-save").disabled = true;
    try {
      const r = await fetch("/__review/feedback", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      const out = await r.json().catch(() => ({}));
      if (!r.ok) { toast(out.error || "Couldn't save the note."); return; }
      toast("Saved. The developer sees it in their review queue.");
      cancelNote();
      setMode("use");
    } catch (e) {
      toast("Couldn't save the note: " + e.message);
    } finally {
      $("c-save").disabled = false;
    }
  };

  // ---- pointer input ----
  marks.addEventListener("pointerdown", (ev) => {
    if (ev.button > 0) return;
    ev.preventDefault();
    const p = toDev(ev);
    if (mode === "use") {
      marks.setPointerCapture(ev.pointerId);
      down = p;
      send({ op: "touch", phase: "down", x: p.x, y: p.y });
    } else if (mode === "pin") {
      freeze();
      note = { kind: "pin", point: p };
      drawMarks();
      openComposer("Comment", "Pinned at " + Math.round(p.x) + ", " + Math.round(p.y) + " on the screen.");
    } else if (mode === "draw") {
      marks.setPointerCapture(ev.pointerId);
      freeze();
      if (!note || note.kind !== "drawing") note = { kind: "drawing", strokes: [] };
      stroke = [p];
      note.strokes.push(stroke);
      drawMarks();
    }
  });
  marks.addEventListener("pointermove", (ev) => {
    if (mode === "use" && down) {
      const now = performance.now();
      if (now - lastMove < 17) return; // SimulatorKit drops drags closer than 16 ms apart
      lastMove = now;
      const p = toDev(ev);
      send({ op: "touch", phase: "move", x: p.x, y: p.y });
    } else if (mode === "draw" && stroke) {
      const p = toDev(ev), q = stroke[stroke.length - 1];
      if (Math.hypot(p.x - q.x, p.y - q.y) < 3) return;
      if (stroke.length < 4000) stroke.push(p);
      drawMarks();
    }
  });
  function up(ev) {
    if (mode === "use" && down) {
      const p = toDev(ev);
      send({ op: "touch", phase: "up", x: p.x, y: p.y });
      down = null;
    } else if (mode === "draw" && stroke) {
      stroke = null;
      if ($("composer").hidden) openComposer("Drawing", "Draw more, or say what should change.");
    }
  }
  marks.addEventListener("pointerup", up);
  marks.addEventListener("pointercancel", up);

  // The wheel scrolls the app: a short swipe from the middle.
  let wheel = 0, wheelTimer = 0, wheelAt = null;
  marks.addEventListener("wheel", (ev) => {
    if (mode !== "use") return;
    ev.preventDefault();
    wheel += ev.deltaY;
    wheelAt = toDev(ev);
    clearTimeout(wheelTimer);
    wheelTimer = setTimeout(() => {
      const h = dev.h || screen.height, dy = Math.max(-h * 0.4, Math.min(h * 0.4, -wheel * 2));
      send({ op: "swipe", x1: wheelAt.x, y1: wheelAt.y, x2: wheelAt.x, y2: Math.max(0, Math.min(h, wheelAt.y + dy)), seconds: 0.15 });
      wheel = 0;
    }, 90);
  }, { passive: false });

  // ---- keyboard ----
  const keyNames = { Enter: "enter", Escape: "escape", Backspace: "backspace", Tab: "tab", " ": "space",
    ArrowUp: "up", ArrowDown: "down", ArrowLeft: "left", ArrowRight: "right", Home: "home", End: "end",
    PageUp: "pageup", PageDown: "pagedown" };
  // Keys and text go out at least 25 ms apart: iOS drops keystrokes that come faster.
  const keyQueue = [];
  let keyBusy = false;
  function sendKey(msg) {
    keyQueue.push(msg);
    if (!keyBusy) pumpKeys();
  }
  function pumpKeys() {
    const m = keyQueue.shift();
    keyBusy = !!m;
    if (!m) return;
    send(m);
    setTimeout(pumpKeys, 25);
  }
  let typed = "", typeTimer = 0;
  function typeText(s) {
    typed += s;
    clearTimeout(typeTimer);
    typeTimer = setTimeout(() => { if (typed) sendKey({ op: "text", text: typed }); typed = ""; }, 40);
  }
  function keyMsg(ev) {
    const mods = [];
    if (ev.metaKey) mods.push("cmd");
    if (ev.ctrlKey) mods.push("ctrl");
    if (ev.altKey) mods.push("alt");
    if (ev.shiftKey) mods.push("shift");
    let name = keyNames[ev.key] || (/^F([1-9]|1[0-2])$/.test(ev.key) ? ev.key.toLowerCase() : "");
    if (name === "space" && !ev.metaKey && !ev.ctrlKey) return null; // typed as text
    if (name) return { op: "key", name, modifiers: mods };
    if ((ev.metaKey || ev.ctrlKey) && /^[a-z0-9]$/i.test(ev.key)) {
      return { op: "key", name: ev.key.toLowerCase(), modifiers: mods };
    }
    return null;
  }
  document.addEventListener("keydown", (ev) => {
    const t = ev.target;
    if (mode !== "use" || !$("composer").hidden || (t && t !== $("kbd") && /^(TEXTAREA|INPUT)$/.test(t.tagName))) return;
    const k = keyMsg(ev);
    if (k) {
      ev.preventDefault();
      if (typed) { clearTimeout(typeTimer); sendKey({ op: "text", text: typed }); typed = ""; }
      sendKey(k);
    } else if (ev.key.length === 1 && !ev.metaKey && !ev.ctrlKey && t !== $("kbd")) {
      ev.preventDefault();
      typeText(ev.key);
    }
  });
  // Phones: a hidden input brings up the keyboard; what it gets is typed into the app.
  $("b-kbd").onclick = () => { setMode("use"); $("kbd").focus(); };
  $("kbd").addEventListener("input", (ev) => {
    if (ev.data) typeText(ev.data);
    $("kbd").value = "";
  });
  $("kbd").addEventListener("beforeinput", (ev) => {
    if (ev.inputType === "deleteContentBackward") sendKey({ op: "key", name: "backspace", modifiers: [] });
  });

  // ---- notes ----
  async function showNotes() {
    const list = $("list");
    list.replaceChildren();
    $("notes").hidden = false;
    let notes = [], round = 0;
    try {
      const [r, me] = await Promise.all([fetch("/__review/feedback"), fetch("/__review/me")]);
      notes = await r.json();
      round = (await me.json()).round || 0;
    } catch (e) { list.textContent = "Couldn't load the notes."; return; }
    if (!notes.length) { list.textContent = "No notes yet."; return; }
    let shown = -1;
    for (const n of notes.slice().sort((a, b) => (b.round || 0) - (a.round || 0))) {
      if ((n.round || 0) !== shown) {
        shown = n.round || 0;
        const h = document.createElement("div");
        h.className = "round";
        h.textContent = "Round " + (shown + 1) + (shown === round ? " · now" : "");
        list.append(h);
      }
      const d = document.createElement("div");
      d.className = "note" + (n.status === "done" ? " done" : "");
      const c = document.createElement("div");
      c.textContent = ({ pin: "📍 ", drawing: "✏️ ", note: "📝 " }[n.kind] || "") + (n.comment || "(a drawing)");
      const m = document.createElement("div");
      m.className = "meta";
      const st = { sent: " · with the agent", done: " · ✓ done" }[n.status] || "";
      const el = n.sim && n.sim.element ? " · on " + n.sim.element.role + (n.sim.element.label ? " “" + n.sim.element.label + "”" : "") : "";
      m.textContent = ((n.reviewer && n.reviewer.name) || "A reviewer") + el + st;
      d.append(c, m);
      list.append(d);
    }
  }

  fetch("/__review/me").then((r) => r.json()).then((m) => {
    if (m.title) { $("title").textContent = m.title; document.title = "Review: " + m.title; }
    if (m.device) $("dev").textContent = m.device + " · iOS Simulator";
  }).catch(() => {});
  layout();
  connect();
})();
