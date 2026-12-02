// A minimal test page served at GET /: pick a device, watch the stream, tap, swipe and type.
// The review host has its own UI; this one is for checking rox-simd by itself.
let viewerPage = #"""
<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>rox-simd</title>
<style>
  body { font: 13px -apple-system, system-ui, sans-serif; margin: 0; background: #16181d; color: #d7dae0; display: flex; gap: 16px; padding: 16px; }
  #screen { max-height: calc(100vh - 32px); border-radius: 28px; background: #000; touch-action: none; cursor: crosshair; }
  aside { min-width: 240px; } select, input, button { font: inherit; } pre { white-space: pre-wrap; color: #9aa3b2; }
  .row { margin: 8px 0; } b { color: #fff; }
</style></head>
<body>
<canvas id="screen" width="402" height="874"></canvas>
<aside>
  <div class="row"><b>rox-simd</b> test viewer</div>
  <div class="row"><select id="dev"></select></div>
  <div class="row">max width <input id="mw" size="5" value="0"> fps <input id="fps" size="3" value="30"> <button id="go">connect</button></div>
  <div class="row"><input id="txt" placeholder="text to type"> <button id="send">type</button></div>
  <div class="row"><button data-b="home">home</button> <button data-b="lock">lock</button> <button id="kf">keyframe</button></div>
  <pre id="stats"></pre><pre id="log"></pre>
</aside>
<script>
const $ = (id) => document.getElementById(id);
const cv = $('screen'), ctx = cv.getContext('2d');
let ws, hello, frames = 0, bytes = 0, t0 = performance.now(), lastLatency = 0;
const log = (s) => { $('log').textContent = (s + '\n' + $('log').textContent).slice(0, 2000); };
async function devices() {
  const r = await (await fetch('/devices')).json();
  $('dev').innerHTML = '';
  for (const d of r.devices || []) {
    const o = document.createElement('option'); o.value = d.udid;
    o.textContent = `${d.name} (${d.runtime}) ${d.state}`; if (d.state === 'Booted') o.selected = true;
    $('dev').appendChild(o);
  }
  const q = new URLSearchParams(location.search).get('udid'); if (q) $('dev').value = q;
  if (new URLSearchParams(location.search).has('autoconnect')) connect();
}
function connect() {
  if (ws) ws.close();
  const p = new URLSearchParams(location.search);
  ws = new WebSocket(`ws://${location.host}/devices/${$('dev').value}/stream?format=jpeg&max_width=${p.get('max_width') || $('mw').value}&fps=${$('fps').value}`);
  ws.binaryType = 'arraybuffer'; frames = 0; bytes = 0; t0 = performance.now();
  ws.onmessage = async (e) => {
    if (typeof e.data === 'string') {
      const m = JSON.parse(e.data);
      if (m.type === 'hello' || m.type === 'size') { hello = m; cv.width = m.frame_w; cv.height = m.frame_h; }
      log(e.data); return;
    }
    const dv = new DataView(e.data);
    const ts = Number(dv.getBigUint64(1)) / 1000;
    lastLatency = Date.now() - ts;
    const bmp = await createImageBitmap(new Blob([new Uint8Array(e.data, 9)], { type: 'image/jpeg' }));
    ctx.drawImage(bmp, 0, 0, cv.width, cv.height); frames++; bytes += e.data.byteLength;
  };
  ws.onclose = () => log('closed');
}
setInterval(() => {
  const s = (performance.now() - t0) / 1000;
  $('stats').textContent = hello ? `${hello.w}×${hello.h} @${hello.scale}x ${hello.orientation}\nframes ${frames}  ${(frames / s).toFixed(1)} fps\n${(bytes / s / 1024).toFixed(0)} KB/s  server→render ${lastLatency.toFixed(0)} ms` : '';
}, 500);
const send = (o) => ws && ws.readyState === 1 && ws.send(JSON.stringify(o));
function pt(e) {
  const r = cv.getBoundingClientRect();
  return { x: Math.round((e.clientX - r.left) / r.width * hello.w), y: Math.round((e.clientY - r.top) / r.height * hello.h) };
}
let down = false;
cv.addEventListener('pointerdown', (e) => { if (!hello) return; down = true; cv.setPointerCapture(e.pointerId); send({ op: 'touch', phase: 'down', ...pt(e) }); });
cv.addEventListener('pointermove', (e) => { if (down) send({ op: 'touch', phase: 'move', ...pt(e) }); });
cv.addEventListener('pointerup', (e) => { if (!down) return; down = false; send({ op: 'touch', phase: 'up', ...pt(e) }); });
$('go').onclick = connect;
$('kf').onclick = () => send({ op: 'keyframe' });
$('send').onclick = () => send({ op: 'text', text: $('txt').value, id: Date.now() });
document.querySelectorAll('[data-b]').forEach((b) => b.onclick = () => send({ op: 'button', button: b.dataset.b, id: Date.now() }));
devices();
</script></body></html>
"""#
