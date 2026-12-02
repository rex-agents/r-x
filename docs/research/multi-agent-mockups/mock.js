// Mockup chrome only: ?light switches to the paper preset, ?shot hides this nav and stops blinking dots.
(function () {
  const q = new URLSearchParams(location.search);
  const h = document.documentElement;
  if (q.has('light') || localStorage.getItem('mock-theme') === 'light') h.dataset.theme = 'light';
  if (q.has('dark')) delete h.dataset.theme;
  if (q.has('shot')) h.classList.add('shot', 'still');
  const pages = [['1', 'thread.html'], ['2', 'agent.html'], ['3', 'compare.html'], ['4', 'phone.html'], ['5', 'skills.html'], ['6', 'tui.html'], ['index', 'index.html']];
  addEventListener('DOMContentLoaded', () => {
    const nav = document.createElement('div');
    nav.className = 'mock-nav';
    nav.innerHTML = pages.map(([n, f]) => `<a href="${f}">${n}</a>`).join('') + '<button type="button">◐</button>';
    nav.querySelector('button').onclick = () => {
      const light = h.dataset.theme !== 'light';
      if (light) h.dataset.theme = 'light'; else delete h.dataset.theme;
      localStorage.setItem('mock-theme', light ? 'light' : 'dark');
    };
    document.body.appendChild(nav);
    // agent cards and filter chips are toggles in the mockups
    document.querySelectorAll('[data-toggle]').forEach(b => b.addEventListener('click', e => {
      if (b.tagName === 'A' && b.getAttribute('href') !== '#') return;
      e.preventDefault();
      const grp = b.dataset.toggle;
      document.querySelectorAll(`[data-toggle="${grp}"]`).forEach(x => x.setAttribute('aria-pressed', x === b ? 'true' : 'false'));
    }));
    document.querySelectorAll('.switch').forEach(s => s.addEventListener('click', () => {
      s.setAttribute('aria-checked', s.getAttribute('aria-checked') === 'true' ? 'false' : 'true');
      s.classList.remove('inh');
      s.closest('.sk')?.classList.toggle('off', s.getAttribute('aria-checked') !== 'true');
    }));
  });
})();
