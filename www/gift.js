// A one-time Christmas present: open the page with ?merry=christmas and unwrap it to get to the site.
// It stands alone. To remove it, delete this file and the script in index.html that loads it.

const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
const wait = (ms) => new Promise((done) => { setTimeout(done, ms); });
const random = (a, b) => a + Math.random() * (b - a);

const CSS = `
#gift { position: fixed; inset: 0; z-index: 9999; overflow: hidden; font-family: Georgia, 'Times New Roman', serif; color: #fff7e0; user-select: none; }
#gift * { box-sizing: border-box; }
#gift .night { position: absolute; inset: 0; background: radial-gradient(circle at 50% 58%, #2f6b4a 0, #14402c 32%, #08201a 62%, #030b12 100%); }
#gift .rays { position: absolute; left: 50%; top: 56%; width: 240vmax; height: 240vmax; margin: -120vmax; opacity: .16; background: repeating-conic-gradient(#ffe9a8 0 6deg, transparent 6deg 18deg); -webkit-mask: radial-gradient(circle, #000 0, transparent 42%); mask: radial-gradient(circle, #000 0, transparent 42%); animation: gift-spin 90s linear infinite; }
#gift canvas { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
#gift .words { position: absolute; top: 5vh; left: 0; right: 0; text-align: center; text-shadow: 0 2px 18px #000a; }
#gift .words b { display: block; font-size: 7vmin; font-weight: 400; font-style: italic; }
#gift .words span { font-size: 2.6vmin; opacity: .85; }
#gift .box { position: absolute; left: 50%; top: 58%; width: 68vmin; height: 68vmin; margin: -34vmin; padding: 0; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; animation: gift-bob 3s ease-in-out infinite; }
#gift .box:focus-visible { outline: 3px dashed #ffe9a8; outline-offset: 5vmin; border-radius: 2vmin; }
#gift .box:hover:not(.open) { animation: gift-shake .5s ease-in-out infinite; }
#gift .box.open { animation: none; cursor: default; }
#gift .box > svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
#gift .shadow { position: absolute; left: 5%; right: 5%; bottom: -5%; height: 10%; border-radius: 50%; background: #0009; filter: blur(2vmin); }
#gift svg g { transform-box: fill-box; }
#gift .loop { transform-origin: 100% 60%; } #gift .loop.r { transform-origin: 0 60%; }
#gift .gator { transform: translateY(71%); }
#gift .tag { transform-origin: 0 0; animation: gift-swing 2.4s ease-in-out infinite; }
#gift .drape { position: absolute; inset: 0; visibility: hidden; transform-origin: 0 0; }
#gift .drape i { position: absolute; top: 0; bottom: 0; width: 50.5%; background: linear-gradient(#0000 82%, #0006), repeating-linear-gradient(90deg, #5e0710 0, #b3121f 2.2%, #d92a35 4%, #a30f1b 6%, #5e0710 8.4%); box-shadow: 0 0 6vmin #000a; }
#gift .drape i::after { content: ''; position: absolute; left: 0; right: 0; bottom: 0; height: 3.5vh; background: repeating-linear-gradient(90deg, #f7d774 0 5px, #b98a1d 5px 9px); }
#gift .drape i:first-child { left: 0; transform-origin: 0 0; } #gift .drape i:last-child { right: 0; transform-origin: 100% 0; }
@keyframes gift-spin { to { transform: rotate(1turn); } }
@keyframes gift-bob { 50% { transform: translateY(-1.6vmin); } }
@keyframes gift-swing { 0%, 100% { transform: rotate(-5deg); } 50% { transform: rotate(8deg); } }
@keyframes gift-shake { 0%, 100% { transform: rotate(0); } 20% { transform: rotate(-3deg) scale(1.02); } 45% { transform: rotate(3deg) scale(1.03); } 70% { transform: rotate(-2deg) scale(1.02); } }
`;

/* ---- the drawing: a theatre with a gator behind it, inside wrapping paper with a ribbon and a bow ---- */

const range = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join('');
const star = (x, y, r, fill) => `<path fill="${fill}" d="M${range(10, (i) => {
  const a = (i * Math.PI) / 5 - Math.PI / 2;
  const d = i % 2 ? r * 0.42 : r;
  return `${i ? 'L' : ''}${(x + d * Math.cos(a)).toFixed(1)} ${(y + d * Math.sin(a)).toFixed(1)}`;
})}Z"/>`;

const GATOR = `<g class="gator">
<path fill="#3f8f3a" d="M150 250V130q0-70 100-70t100 70v120z"/>
<circle cx="196" cy="74" r="32" fill="#4fa548"/><circle cx="304" cy="74" r="32" fill="#4fa548"/>
<circle cx="196" cy="72" r="20" fill="#fffbe6"/><circle cx="304" cy="72" r="20" fill="#fffbe6"/>
<ellipse cx="198" cy="74" rx="6" ry="14" fill="#1c1c1c"/><ellipse cx="302" cy="74" rx="6" ry="14" fill="#1c1c1c"/>
<rect x="138" y="118" width="224" height="104" rx="50" fill="#5cb554"/>
<ellipse cx="222" cy="138" rx="8" ry="5" fill="#2c6b28"/><ellipse cx="278" cy="138" rx="8" ry="5" fill="#2c6b28"/>
<path fill="none" stroke="#2c6b28" stroke-width="5" stroke-linecap="round" d="M158 172q92 44 184 0"/>
<path fill="#fff" d="${range(8, (i) => { const x = 172 + i * 20; const y = 178 + 14 * Math.sin(((x - 158) / 184) * Math.PI); return `M${x} ${y}l8 17 8-17z`; })}"/>
<path fill="#c8202c" d="M176 46Q200-52 318-34q-34 24-28 80z"/><rect x="160" y="34" width="146" height="25" rx="12" fill="#fff"/><circle cx="320" cy="-32" r="17" fill="#fff"/>
</g>`;

const THEATRE = `<rect x="50" y="150" width="400" height="320" rx="8" fill="#8a5a12"/>
<rect x="58" y="158" width="384" height="304" rx="5" fill="#e6b84a"/>
<rect class="stage" x="82" y="196" width="336" height="250" fill="#7d0a14"/>
${range(14, (i) => `<rect x="${82 + i * 24}" y="196" width="12" height="250" fill="#c41c29"/>`)}
<path fill="#d92a35" stroke="#f7d774" stroke-width="5" d="M82 196h336v34${range(6, (i) => `q-28 34-56 0`)}z"/>
${range(15, (i) => `<circle cx="${70 + i * 25.7}" cy="177" r="6" fill="${i % 2 ? '#fff6cf' : '#ffd75e'}"/>`)}`;

// Pieces of the front that tear along zigzags. Together they cover x 50 to 450 and y 150 to 470.
const COLUMNS = 4;
const ROWS = 3;
const corner = (c, r) => [50 + (c * 400) / COLUMNS + (c % COLUMNS ? ((r * 37) % 23) - 11 : 0), 150 + (r * 320) / ROWS + (r % ROWS ? ((c * 53) % 31) - 15 : 0)];
function tear([x1, y1], [x2, y2], edge) {
  if (edge) return `L${x2} ${y2}`;
  return range(7, (i) => {
    const t = (i + 1) / 7;
    const off = i === 6 ? 0 : (i % 2 ? 6 : -6);
    const flat = Math.abs(x2 - x1) > Math.abs(y2 - y1);
    return `L${(x1 + (x2 - x1) * t + (flat ? 0 : off)).toFixed(1)} ${(y1 + (y2 - y1) * t + (flat ? off : 0)).toFixed(1)}`;
  });
}
const PIECES = range(COLUMNS * ROWS, (i) => {
  const c = i % COLUMNS;
  const r = Math.floor(i / COLUMNS);
  const [a, b, d, e] = [corner(c, r), corner(c + 1, r), corner(c + 1, r + 1), corner(c, r + 1)];
  // The sides that two pieces share are drawn in the same direction, so their teeth match
  const back = (from, to, edge) => {
    const points = tear(to, from, edge).slice(1).split('L').slice(0, -1).reverse();
    return `${points.map((p) => `L${p}`).join('')}L${to.join(' ')}`;
  };
  return `<path class="piece" data-c="${c}" data-r="${r}" fill="url(#gift-paper)" d="M${a.join(' ')}${tear(a, b, r === 0)}${tear(b, d, c === COLUMNS - 1)}${back(d, e, r === ROWS - 1)}${back(e, a, c === 0)}Z"/>`;
});

const WRAPPING = `${PIECES}
<g class="across"><rect x="50" y="286" width="400" height="44" fill="#f3c747"/><rect x="50" y="294" width="400" height="5" fill="#fff3b8"/><rect x="50" y="317" width="400" height="5" fill="#c8941c"/></g>
<g class="lid"><rect x="32" y="104" width="436" height="66" rx="7" fill="url(#gift-paper)"/><rect x="32" y="156" width="436" height="14" rx="7" fill="#0004"/><rect x="226" y="104" width="48" height="66" fill="#f3c747"/><rect x="234" y="104" width="5" height="66" fill="#fff3b8"/><rect x="260" y="104" width="5" height="66" fill="#c8941c"/></g>
<g class="down"><rect x="226" y="170" width="48" height="300" fill="#f3c747"/><rect x="234" y="170" width="5" height="300" fill="#fff3b8"/><rect x="260" y="170" width="5" height="300" fill="#c8941c"/></g>
<g class="bow">
<path class="tail" fill="#dba92c" d="M244 96l-74 78 34-6 12 30 48-92z"/><path class="tail" fill="#dba92c" d="M256 96l74 78-34-6-12 30-48-92z"/>
<path class="loop" fill="#f3c747" stroke="#c8941c" stroke-width="3" d="M248 98C190 10 84 6 92 62s100 62 156 36z"/><path class="loop" fill="#b98317" d="M234 92c-36-44-96-62-104-34s56 40 104 34z"/>
<path class="loop r" fill="#f3c747" stroke="#c8941c" stroke-width="3" d="M252 98C310 10 416 6 408 62s-100 62-156 36z"/><path class="loop r" fill="#b98317" d="M266 92c36-44 96-62 104-34s-56 40-104 34z"/>
<rect class="knot" x="224" y="70" width="52" height="48" rx="16" fill="#ffd75e" stroke="#c8941c" stroke-width="3"/>
</g>
<g class="tag"><path fill="none" stroke="#fff3b8" stroke-width="3" d="M276 104l64 84"/><path fill="#fff7e0" stroke="#c8941c" stroke-width="2" d="M328 196l22-18 86 14-10 62-108-18z"/><circle cx="342" cy="194" r="5" fill="#14402c"/>
<text x="334" y="224" transform="rotate(9 334 224)" fill="#a30f1b" font-size="20" font-style="italic">Open me!</text></g>`;

const PICTURE = `<svg viewBox="0 0 500 500" aria-hidden="true"><defs>
<pattern id="gift-paper" width="80" height="80" patternUnits="userSpaceOnUse"><rect width="80" height="80" fill="#c8202c"/><path stroke="#a81622" stroke-width="16" d="M-10 90L90-10M-50 50L50-50M30 130L130 30"/>${star(22, 24, 11, '#fff3b8')}${star(62, 62, 11, '#fff3b8')}<circle cx="62" cy="20" r="4" fill="#fff"/><circle cx="20" cy="62" r="4" fill="#fff"/></pattern>
</defs>${GATOR}${THEATRE}${WRAPPING}</svg>`;

/* ---- snow, and the confetti that comes out of the box ---- */

function startSky(canvas) {
  const pen = canvas.getContext('2d');
  let bits = [];
  let last = performance.now();
  let running = true;
  const size = () => {
    const ratio = Math.min(devicePixelRatio || 1, 2);
    canvas.width = innerWidth * ratio;
    canvas.height = innerHeight * ratio;
    pen.setTransform(ratio, 0, 0, ratio, 0, 0);
  };
  size();
  addEventListener('resize', size);
  const flake = (y) => ({ snow: true, x: random(0, innerWidth), y, r: random(1, 4.5), speed: random(25, 90), sway: random(0, 7) });
  if (!calm) bits = Array.from({ length: 170 }, () => flake(random(0, innerHeight)));

  function draw(now) {
    if (!running) return;
    const dt = Math.min(0.05, (now - last) / 1000);
    last = now;
    pen.clearRect(0, 0, innerWidth, innerHeight);
    bits = bits.filter((b) => b.snow || b.y < innerHeight + 40);
    for (const b of bits) {
      if (b.snow) {
        b.y += b.speed * dt;
        b.x += Math.sin(now / 900 + b.sway) * 18 * dt;
        if (b.y > innerHeight + 5) Object.assign(b, flake(-5));
        pen.fillStyle = `rgba(255,255,255,${0.35 + b.r / 8})`;
        pen.beginPath();
        pen.arc(b.x, b.y, b.r, 0, 7);
        pen.fill();
        continue;
      }
      b.vy += 900 * dt;
      b.vx *= 1 - 0.7 * dt;
      b.x += b.vx * dt;
      b.y += b.vy * dt;
      b.turn += b.spin * dt;
      pen.save();
      pen.translate(b.x, b.y);
      pen.rotate(b.turn);
      if (b.text) {
        pen.font = `${b.size}px serif`;
        pen.textAlign = 'center';
        pen.fillStyle = '#fff';
        pen.fillText(b.text, 0, 0);
      } else {
        pen.scale(1, Math.cos(b.turn * 2.3));
        pen.fillStyle = b.color;
        pen.fillRect(-b.size / 2, -b.size / 4, b.size, b.size / 2);
      }
      pen.restore();
    }
    requestAnimationFrame(draw);
  }
  requestAnimationFrame(draw);

  return {
    burst(x, y, count) {
      const colors = ['#f3c747', '#c8202c', '#fff7e0', '#4fa548', '#7dd3fc'];
      const things = ['🎭', '🎟️', '⭐', '🎄', '🐊', '🎶', '🩰'];
      for (let i = 0; i < count; i++) {
        const angle = random(-Math.PI * 0.88, -Math.PI * 0.12);
        const speed = random(350, 1250);
        bits.push({
          x, y, vx: Math.cos(angle) * speed, vy: Math.sin(angle) * speed, turn: random(0, 6), spin: random(-7, 7),
          size: i % 4 ? random(9, 20) : random(26, 46), color: colors[i % colors.length], text: i % 4 ? '' : things[(i / 4) % things.length],
        });
      }
    },
    stop() { running = false; removeEventListener('resize', size); },
  };
}

/* ---- unwrapping ---- */

export function wrap() {
  const style = document.createElement('style');
  style.textContent = CSS;
  const gift = document.createElement('div');
  gift.id = 'gift';
  gift.innerHTML = `<div class="night"></div><div class="rays"></div>
<div class="words"><b>Merry Christmas!</b><span>There's something in here for you. Click the present to unwrap it.</span></div>
<button type="button" class="box" aria-label="Unwrap your present"><span class="shadow"></span>${PICTURE}</button>
<canvas></canvas><div class="drape"><i></i><i></i></div>`;
  document.head.append(style);
  document.body.append(gift);
  document.documentElement.style.overflow = 'hidden';
  document.documentElement.classList.remove('wrapped');

  const find = (s) => gift.querySelector(s);
  const all = (s) => [...gift.querySelectorAll(s)];
  const box = find('.box');
  const sky = startSky(find('canvas'));
  const go = (el, frames, ms, more = {}) => el.animate(frames, { duration: ms, fill: 'forwards', easing: 'ease-in', ...more }).finished;
  const main = document.querySelector('main');
  if (main) main.inert = true;
  box.focus({ preventScroll: true });

  const finish = () => {
    sky.stop();
    gift.remove();
    style.remove();
    document.documentElement.style.overflow = '';
    if (main) main.inert = false;
  };

  async function unwrap() {
    box.classList.add('open');
    box.disabled = true;
    if (calm) {
      await go(gift, { opacity: [1, 0] }, 600);
      return;
    }
    go(find('.words'), { opacity: [1, 0], transform: ['none', 'translateY(-6vh)'] }, 400);

    // Untie the bow
    find('.tag').style.animation = 'none';
    go(find('.tag'), { transform: ['none', 'translate(260px, 420px) rotate(200deg)'], opacity: [1, 1, 0] }, 900);
    all('.loop').forEach((loop) => go(loop, { transform: ['none', 'scale(1.18, .9)', 'scale(.05, .3)'] }, 620, { easing: 'ease-in-out' }));
    await wait(520);
    go(find('.bow'), { transform: ['none', 'translateY(-30px) rotate(8deg)', 'translate(-40px, -620px) rotate(-220deg)'] }, 900);
    go(find('.across'), { transform: ['none', 'translateX(-14px)', 'translate(1300px, -60px) rotate(12deg)'] }, 700);
    go(find('.down'), { transform: ['none', 'translateY(-10px)', 'translateY(1100px) rotate(-9deg)'] }, 750, { delay: 120 });
    await wait(560);

    // Tear the paper off, a piece at a time
    const pieces = all('.piece').sort((a, b) => a.dataset.r - b.dataset.r || Math.random() - 0.5);
    pieces.forEach((piece, i) => {
      const side = piece.dataset.c - (COLUMNS - 1) / 2;
      const x = side * random(200, 330);
      piece.style.transformOrigin = side < 0 ? '100% 0' : '0 0';
      go(piece, [
        { transform: 'none' },
        { transform: `rotate(${side * 7}deg) scale(1.06)`, offset: 0.25, easing: 'cubic-bezier(.3,0,.8,.6)' },
        { transform: `translate(${x}px, ${random(650, 900)}px) rotate(${side * random(120, 260)}deg) scale(.8)` },
      ], 1050, { delay: i * 85 });
    });
    await wait(pieces.length * 85 + 350);

    // The lid pops, and look who was inside
    const at = box.getBoundingClientRect();
    go(find('.lid'), { transform: ['none', 'translateY(8px) scale(1.03, .9)', 'translate(330px, -900px) rotate(400deg)'] }, 900);
    await wait(230);
    sky.burst(at.left + at.width / 2, at.top + at.height * 0.3, 170);
    await go(find('.gator'), { transform: ['translateY(71%)', 'translateY(-42%)', 'translateY(-22%)', 'translateY(-26%)'] }, 750, { easing: 'ease-out' });
    sky.burst(at.left + at.width / 2, at.top + at.height * 0.3, 60);
    await go(find('.gator'), { transform: [0, -7, 7, -4, 0].map((turn) => `translateY(-26%) rotate(${turn}deg)`) }, 800, { easing: 'ease-in-out' });

    // Its stage grows to fill the window, then the curtain opens on the site
    const from = find('.stage').getBoundingClientRect();
    const drape = find('.drape');
    drape.style.visibility = 'visible';
    await go(drape, { transform: [`translate(${from.left}px, ${from.top}px) scale(${from.width / innerWidth}, ${from.height / innerHeight})`, 'none'] }, 850, { easing: 'cubic-bezier(.6,0,.3,1)' });
    for (const el of all('.night, .rays, .words, .box')) el.style.visibility = 'hidden';
    await wait(250);
    const [left, right] = drape.children;
    const open = { easing: 'cubic-bezier(.65,0,.25,1)' };
    go(right, { transform: ['none', 'scaleX(.35) skewX(-3deg)', 'translateX(110%) scaleX(.2)'] }, 1700, open);
    await go(left, { transform: ['none', 'scaleX(.35) skewX(3deg)', 'translateX(-110%) scaleX(.2)'] }, 1700, open);
  }

  box.addEventListener('click', () => { unwrap().catch(console.error).finally(finish); }, { once: true });
}
