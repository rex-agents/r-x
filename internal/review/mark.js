// rux review host: the note marker. Injected, instead of the overlay, into the page a headless
// browser renders for a note's screenshot (shot.go). window.__reviewNote is the note, prepended
// by the server. This scrolls to where the reviewer was, marks their pin, element or drawing,
// and resolves window.__reviewMark once it has, so the browser knows when to take the picture.
(() => {
  const n = window.__reviewNote;
  if (!n || window.__reviewMark) return;
  let done;
  window.__reviewMark = new Promise((r) => (done = r));
  const ROSE = "#f43f5e";

  const find = () => {
    if (!n.element || !n.element.selector) return null;
    try { return document.querySelector(n.element.selector); } catch { return null; }
  };
  // Single-page apps render after load: give the element up to 3 s to appear.
  const waitFor = (deadline) => new Promise((resolve) => {
    const tick = () => {
      const el = find();
      if (el || !n.element || Date.now() > deadline) resolve(el);
      else setTimeout(tick, 100);
    };
    tick();
  });
  const frames = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));

  function draw(el) {
    let at = n.point || (n.strokes && n.strokes[0] && n.strokes[0][0]) || null;
    let box = null, sx = n.scroll ? n.scroll.x : 0, sy = n.scroll ? n.scroll.y : 0;
    if (el) {
      const r = el.getBoundingClientRect();
      box = { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height };
      const o = n.element.offset || { x: 0.5, y: 0.5 };
      at = { x: box.x + o.x * box.w, y: box.y + o.y * box.h };
      // Keep the element where it was on the reviewer's screen, even if the layout moved.
      sx += box.x - n.element.rect.x; sy += box.y - n.element.rect.y;
    }
    if (!n.scroll && at) { sx = 0; sy = at.y - innerHeight / 2; }
    if (at && (at.y < sy || at.y > sy + innerHeight)) sy = at.y - innerHeight / 2; // keep the mark in the picture
    scrollTo(Math.max(0, sx), Math.max(0, sy));

    const host = document.createElement("div");
    host.style.cssText = "position:absolute;left:0;top:0;width:0;height:0;z-index:2147483647;pointer-events:none";
    const root = host.attachShadow({ mode: "closed" });
    const svgNS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(svgNS, "svg");
    svg.setAttribute("style", "position:absolute;left:0;top:0;overflow:visible");
    svg.setAttribute("width", "1"); svg.setAttribute("height", "1");
    for (const s of n.strokes || []) {
      const pl = document.createElementNS(svgNS, "polyline");
      pl.setAttribute("points", s.map((p) => `${p.x},${p.y}`).join(" "));
      for (const [k, v] of Object.entries({ fill: "none", stroke: ROSE, "stroke-width": "4", "stroke-linecap": "round", "stroke-linejoin": "round" })) pl.setAttribute(k, v);
      svg.append(pl);
    }
    root.append(svg);
    if (box) {
      const hl = document.createElement("div");
      hl.style.cssText = `position:absolute;left:${box.x - 3}px;top:${box.y - 3}px;width:${box.w + 6}px;height:${box.h + 6}px;` +
        `outline:3px solid ${ROSE};outline-offset:0;border-radius:4px;background:${ROSE}1f;box-sizing:border-box`;
      root.append(hl);
    }
    if (at && n.kind === "pin") {
      const pin = document.createElement("div");
      pin.style.cssText = `position:absolute;left:${at.x}px;top:${at.y}px;width:30px;height:30px;margin:-30px 0 0 -2px;` +
        `border-radius:15px 15px 15px 2px;background:${ROSE};border:2px solid #fff;box-shadow:0 2px 8px #0007;box-sizing:border-box`;
      root.append(pin);
    }
    document.documentElement.appendChild(host);
  }

  const go = async () => {
    try { draw(await waitFor(Date.now() + 3000)); } catch (e) { /* a picture without the mark beats none */ }
    await frames();
    setTimeout(() => done("marked"), 300); // let late images and fonts settle
  };
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", go); else go();
})();
