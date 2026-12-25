import { CHOICES, FILTER_KEYS, MILES, NO_TIMES, PRESETS, TICKETS, USUAL_MILES, check, clock, dateRange, dayName, formatFilters, isChecked, isOver, mapUrl, matches, milesText, nearest, parseFilters, places, price, searchText, seattleNow, soldOut, tagsOf, upcoming, weekdayName, when } from './shows.js';

const $ = (id) => document.getElementById(id);
const FILTERS_KEY = 'theatregator-filters';
const INTERESTED_KEY = 'theatregator-interested';
const PLACE_KEY = 'theatregator-place';

/* ---- safe HTML: everything put in a template is escaped, unless it came from another template ---- */

class Html { constructor(text) { this.text = text; } }
const escapes = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
const toHtml = (v) => (v instanceof Html ? v.text : Array.isArray(v) ? v.map(toHtml).join('') : v === null || v === undefined || v === false ? '' : String(v).replace(/[&<>"']/g, (c) => escapes[c]));
const html = (parts, ...values) => new Html(parts.reduce((text, part, i) => text + toHtml(values[i - 1]) + part));
const webUrl = (url) => (/^https?:\/\//i.test(url || '') ? url : null);

/* ---- saved in this browser. Storage can be blocked, so the page works without it ---- */

function load(key) {
  try { return localStorage.getItem(key); } catch { return null; }
}
function save(key, value) {
  try { localStorage.setItem(key, value); } catch { /* not saved */ }
}
function loadInterested() {
  try { return new Set(JSON.parse(load(INTERESTED_KEY)) || []); } catch { return new Set(); }
}
/** Where the visitor said they are: { label, lat, lon, miles }. */
function loadPlace() {
  try {
    const saved = JSON.parse(load(PLACE_KEY));
    return Number.isFinite(saved?.lat) && Number.isFinite(saved?.lon) ? saved : null;
  } catch { return null; }
}

let interested = loadInterested();
let place = loadPlace();
let now = seattleNow();
let shows = [];
let groups = {};
let names = { type: {}, group: {}, venue: {}, tickets: TICKETS };
let about = {}; // what each type means
let spots = {}; // where each venue and town is
let miles = new Map();
let texts = new Map();
let rows = new Map();

/* ---- filters: the URL wins, then the ones from last time ---- */

function startFilters() {
  const fromUrl = parseFilters(location.search);
  // Someone else's link shows what they saw, so it leaves out what only this browser knows
  if (formatFilters(fromUrl)) return { ...fromUrl, interested: Boolean(history.state?.interested), miles: (place && history.state?.miles) || 0 };
  const saved = load(FILTERS_KEY) || '';
  const filters = { ...parseFilters(saved), interested: new URLSearchParams(saved).get('interested') === '1', miles: place?.miles || 0 };
  if (filters.to && filters.to < now.slice(0, 10)) filters.from = filters.to = '';
  return filters;
}
let filters = startFilters();

function remember() {
  const query = formatFilters(filters);
  const others = new URLSearchParams(location.search);
  for (const key of FILTER_KEYS) others.delete(key);
  const search = [query, others.toString()].filter(Boolean).join('&');
  history.replaceState({ interested: filters.interested, miles: filters.miles }, '', location.pathname + (search && `?${search}`) + location.hash);
  save(FILTERS_KEY, [query, filters.interested && 'interested=1'].filter(Boolean).join('&'));
}

function change(changes) {
  filters = { ...filters, ...changes };
  remember();
  if ('miles' in changes && place) save(PLACE_KEY, JSON.stringify(place = { ...place, miles: filters.miles }));
  draw();
}

/* ---- rows ---- */

const BUTTONS = {
  no: ['Tickets', 'On sale when we last checked'],
  some: ['Some sold out', 'At least one performance is sold out'],
  yes: ['Sold out', 'Sold out when we last checked'],
  unknown: ['Tickets?', "We don't know if it's sold out. Their site will tell you."],
};
const link = (url, text, more = '') => html`<a href="${url}" target="_blank" rel="noopener" ${more}>${text}</a>`;
const mapLink = (venue, city, text) => html`<a class="map" href="${mapUrl(venue, city)}" target="_blank" rel="noopener" title="Map: ${venue}">${text}</a>`;

/** The groups putting on the show, or the venue if that's all we know. */
function presenters(show) {
  const known = show.groups.map((id) => groups[id]).filter(Boolean);
  const makers = known.filter((g) => g.kind !== 'venue');
  return (makers.length ? makers : known).map((g) => g.name).join(' + ');
}

function rowHtml(show, from, to) {
  const { top, below } = when(show, now, from);
  const by = presenters(show);
  const at = places(show).map(([venue, city]) => {
    const short = venue.split(',')[0];
    const named = by.toLowerCase().includes(short.toLowerCase());
    return mapLink(venue, city, named ? city || short : !city || short.endsWith(city) ? short : `${short} · ${city}`);
  });
  const status = soldOut(show, from, to, now);
  const [label, tip] = BUTTONS[status];
  const url = webUrl(show.ticket_url) || webUrl(show.show_url);
  const saved = interested.has(show.id);
  const far = miles.get(show.id);
  const away = Number.isFinite(far) && milesText(far);
  const where = at.length ? at.flatMap((a, i) => (i ? ['; ', a] : [a])) : [show.city];
  return html`<summary>
<button type="button" class="star" aria-label="Interested in ${show.title}" title="Interested" aria-pressed="${saved}"></button>
<span class="thumb">${show.poster ? html`<img src="data/posters/${show.poster}-s.jpg" alt="" loading="lazy">` : html`<b aria-hidden="true">${show.title.replace(/^[^\p{L}\p{N}]+/u, '').slice(0, 1)}</b>`}</span>
<span class="when"><b>${top}</b><small title="${below}"><span class="${below === NO_TIMES ? 'later' : ''}">${below}</span><span class="phone">${[away, by].filter(Boolean).join(' · ')}</span></small></span>
<span class="what"><span class="t"><b title="${show.title}">${show.title}</b>${tagsOf(show).map((t) => html`<i class="loz ${t}" data-about="${t}">${t}</i>`)}</span><small>${show.description}</small></span>
<span class="who"><b title="${by}">${by}</b><small>${away && html`<span class="away">${away}</span> · `}${where}</small></span>
<span class="price" title="${show.price}">${price(show.price)}</span>
${url ? html`<a class="tix ${status}" href="${url}" target="_blank" rel="noopener" title="${tip}">${label}</a>` : html`<span class="tix"></span>`}
</summary>`;
}

function detailsHtml(show) {
  const today = now.slice(0, 10);
  const gone = show.sold_out_performances || [];
  const coming = upcoming(show, now);
  const facts = [];
  if (coming.length) {
    facts.push(['Performances', html`<ul class="perfs">${coming.map((p) => html`<li class="${gone.includes(p) ? 'gone' : ''}">${weekdayName(p)} ${dayName(p, today)} ${clock(p)}${gone.includes(p) && ' (sold out)'}</li>`)}${!show.performances_complete && html`<li class="note">maybe more on their site</li>`}</ul>`]);
  }
  if (show.recurring) facts.push(['Schedule', show.recurring]);
  if (show.producer) facts.push(['By', show.producer]);
  if (show.venue) facts.push(['Where', places(show).map(([v, c], i) => [i > 0 && html`<br>`, mapLink(v, c, [v, c].filter(Boolean).join(', '))])]);
  if (show.price) facts.push(['Price', show.price]);
  const sources = show.sources.map((s) => {
    const url = s.urls.find((u) => webUrl(u) && !/\/api\/|\.json|\.ics/.test(u)) || webUrl(show.show_url);
    const name = names.group[s.group] || s.group;
    return url ? link(url, name) : name;
  });
  facts.push(['Source', html`${sources.flatMap((s, i) => (i ? [', ', s] : [s]))}${show.checked && html` <span class="note">(read ${dayName(show.checked)})</span>`}`]);
  return html`<div class="more">${show.poster && html`<img src="data/posters/${show.poster}-l.jpg" alt="Poster for ${show.title}">`}<div>
${show.description && html`<p>${show.description}</p>`}
<dl>${facts.map(([name, value]) => html`<dt>${name}</dt><dd>${value}</dd>`)}</dl></div></div>`;
}

/** Rows are kept between draws, so open ones stay open and thumbnails don't flicker. */
function rowFor(show, from, to) {
  let row = rows.get(show.id);
  if (!row) {
    row = document.createElement('details');
    row.className = 'show';
    row.dataset.id = show.id;
    row.addEventListener('toggle', () => {
      if (row.open && !row.querySelector('.more')) row.insertAdjacentHTML('beforeend', detailsHtml(show).text);
    });
    rows.set(show.id, row);
  }
  const { text } = rowHtml(show, from, to);
  if (row.summaryText !== text) {
    row.querySelector('summary')?.remove();
    row.insertAdjacentHTML('afterbegin', text);
    row.summaryText = text;
  }
  return row;
}

/* ---- drawing ---- */

function drawList() {
  const [from, to] = dateRange(filters, now.slice(0, 10));
  const found = shows.filter((s) => matches(s, filters, context(s)))
    .map((show) => ({ show, ...when(show, now, from) }))
    .sort((a, b) => (a.sort < b.sort ? -1 : a.sort > b.sort ? 1 : a.show.title.localeCompare(b.show.title)));

  const sizes = {};
  for (const { section } of found) sizes[section] = (sizes[section] || 0) + 1;
  const nodes = [];
  let current;
  for (const { show, section } of found) {
    if (section !== current) {
      const head = document.createElement('h2');
      head.className = 'section-head';
      head.innerHTML = html`${section} <span>${sizes[section]}</span>`.text;
      nodes.push(head);
      current = section;
    }
    nodes.push(rowFor(show, from, to));
  }
  if (!nodes.length) {
    const message = document.createElement('p');
    message.className = 'message';
    message.textContent = filters.interested && !interested.size
      ? 'Nothing here yet. Click the ☆ on a show that interests you.'
      : 'No shows match these filters.';
    nodes.push(message);
  }
  $('list').replaceChildren(...nodes);
  $('count').textContent = found.length === shows.length ? `${shows.length} shows` : `${found.length} of ${shows.length} shows`;
}

const context = (show) => ({ now, text: texts.get(show.id), interested, miles: miles.get(show.id) });

function drawFilters() {
  if ($('q').value.trim() !== filters.q) $('q').value = filters.q;
  for (const button of $('presets').children) button.setAttribute('aria-pressed', button.value === filters.when && !(filters.from || filters.to));
  $('from').value = filters.from;
  $('to').value = filters.to;
  $('closing').setAttribute('aria-pressed', filters.closing);
  $('interested').setAttribute('aria-pressed', filters.interested);

  const today = now.slice(0, 10);
  const short = (day) => dayName(day, today);
  const dates = filters.from && filters.to ? (filters.from === filters.to ? short(filters.from) : `${short(filters.from)} – ${short(filters.to)}`)
    : filters.from ? `From ${short(filters.from)}` : filters.to ? `Until ${short(filters.to)}` : '';
  drawButton('dates', 'Dates', dates);
  drawButton('type', 'Type', summary('type'));
  drawButton('group', 'Group', [summary('group'), summary('venue')].filter(Boolean).join(', '));
  drawButton('tickets', 'Tickets', summary('tickets'));
  drawButton('distance', 'Distance', filters.miles ? `${filters.miles} mi` : '');
  $('clear').hidden = !formatFilters(filters) && !filters.interested && !filters.miles;

  for (const [key, valuesOf] of Object.entries(CHOICES)) {
    const counts = {};
    const [from, to] = dateRange(filters, today);
    for (const show of shows) {
      if (matches(show, filters, context(show), key)) for (const v of valuesOf(show, from, to, now)) counts[v] = (counts[v] || 0) + 1;
    }
    for (const option of document.querySelectorAll(`.column[data-key=${key}] .option`)) {
      const { value } = option.dataset;
      const hidden = filters.hide.includes(`${key}.${value}`);
      option.querySelector('.n').textContent = counts[value] || 0;
      option.classList.toggle('none', !counts[value]);
      option.classList.toggle('off', hidden);
      option.querySelector('input').checked = !hidden && isChecked(filters[key], value);
      option.querySelector('.hide').setAttribute('aria-pressed', hidden);
    }
  }

  const near = shows.filter((s) => matches(s, filters, context(s), 'miles')).map((s) => miles.get(s.id) ?? 0);
  for (const option of $('miles').children) {
    const most = Number(option.dataset.value);
    const input = option.querySelector('input');
    input.checked = most === filters.miles;
    input.disabled = !place;
    option.querySelector('.n').textContent = !place && most ? '' : near.filter((m) => !most || m <= most).length;
  }
  $('forget').hidden = !place;
}

/** What a menu's button says when it's in use, like "play, opera" or "not youth". */
function summary(key) {
  const list = (ids) => (ids.length > 2 ? ids.length : ids.map((id) => names[key][id] || id).join(', '));
  const all = filters[key][0] === '*';
  const only = all ? [] : filters[key];
  const not = [...(all ? filters[key].slice(1).map((v) => v.slice(1)) : []), ...filters.hide.filter((h) => h.startsWith(`${key}.`)).map((h) => h.slice(key.length + 1))];
  return [only.length && `${list(only)}${only.length > 2 ? ' picked' : ''}`, not.length && `not ${list([...new Set(not)])}`].filter(Boolean).join(', ');
}

function drawButton(key, name, value) {
  const button = $(`${key}-button`);
  button.textContent = value || name;
  button.dataset.name = name;
  button.setAttribute('aria-label', value ? `${name}: ${value}` : name);
  button.classList.toggle('on', Boolean(value));
}

function draw() {
  drawFilters();
  drawList();
  placeOpenMenu();
}

/* ---- filter menus ---- */

const optionHtml = (key, value, id) => html`<div class="option" data-value="${value}"><label><input type="checkbox" ${about[value] && key === 'type' && html`aria-describedby="${id}"`}><span class="name ${key === 'type' && `loz ${value}`}" ${key === 'type' && html`data-about="${value}"`}>${names[key][value]}</span>${key === 'type' && html`<small class="about" id="${id}">${about[value]}</small>`}</label><span class="n"></span><button type="button" class="hide" aria-label="Hide ${names[key][value]}" title="Leave out every show with this">hide</button></div>`;

/** Fills a menu with columns of [key, title, [[heading, values]]]. */
function fillMenu(id, columns, find) {
  const menu = $(id);
  menu.innerHTML = html`${find && html`<input type="search" class="box find" placeholder="${find}" aria-label="${find}" autocomplete="off">`}
<div class="columns">${columns.map(([key, title, sections]) => html`<section class="column" data-key="${key}" aria-label="${title}">
<div class="column-top"><h3>${title}</h3><button type="button" class="text all">Select all</button><button type="button" class="text no-filter" title="With nothing checked, you see everything">Select none</button></div>
${sections.map(([heading, values]) => html`<div class="options">${heading && html`<h4 class="section-head">${heading}</h4>`}${values.map((v) => optionHtml(key, v, `about-${v}`))}</div>`)}</section>`)}</div>`.text;

  const keyOf = (el) => el.closest('.column').dataset.key;
  const unhide = (key, values) => filters.hide.filter((h) => !values.some((v) => h === `${key}.${v}`));
  menu.addEventListener('change', (e) => {
    const value = e.target.closest('.option')?.dataset.value;
    if (!value) return;
    const key = keyOf(e.target);
    change({ [key]: check(filters[key], value, e.target.checked), hide: unhide(key, [value]) });
  });
  menu.addEventListener('click', (e) => {
    if (!e.target.matches('button')) return;
    const key = keyOf(e.target);
    if (e.target.matches('.hide')) {
      const { value } = e.target.closest('.option').dataset;
      const hidden = filters.hide.includes(`${key}.${value}`);
      // Hiding something and picking it can't both be on
      change(hidden ? { hide: unhide(key, [value]) } : { [key]: filters[key][0] === '*' ? filters[key] : check(filters[key], value, false), hide: [...filters.hide, `${key}.${value}`] });
      return;
    }
    // While finding by name, these only change the ones you can see
    const on = e.target.matches('.all');
    const options = [...e.target.closest('.column').querySelectorAll('.option')];
    const seen = options.filter((o) => !o.hidden).map((o) => o.dataset.value);
    const list = seen.length === options.length ? (on ? ['*'] : []) : seen.reduce((l, v) => check(l, v, on), filters[key]);
    change({ [key]: list, hide: unhide(key, seen) });
  });
  menu.querySelector('.find')?.addEventListener('input', (e) => {
    const words = e.target.value.trim().toLowerCase();
    for (const option of menu.querySelectorAll('.option')) option.hidden = !option.querySelector('.name').textContent.toLowerCase().includes(words);
  });
}

let placeOpenMenu = () => {};

function placeMenus() {
  for (const menu of document.querySelectorAll('.menu')) {
    const button = $(menu.id.replace('menu', 'button'));
    const put = () => {
      const box = button.getBoundingClientRect();
      const space = document.documentElement.clientWidth - menu.offsetWidth - 8;
      menu.style.left = `${Math.max(8, Math.min(box.left, space))}px`;
      menu.style.top = `${box.bottom + 4}px`;
      menu.style.maxHeight = `${Math.max(200, window.innerHeight - box.bottom - 16)}px`;
    };
    // The toggle event comes after the menu is first painted, so waiting for it makes the menu jump
    menu.addEventListener('beforetoggle', (e) => {
      if (e.newState !== 'open') {
        removeEventListener('resize', put);
        removeEventListener('scroll', put);
        if (placeOpenMenu === put) placeOpenMenu = () => {}; // unless another menu is opening
        return;
      }
      placeOpenMenu = put;
      requestAnimationFrame(put);
      addEventListener('resize', put);
      addEventListener('scroll', put);
    });
  }
}

/* ---- what a type means, when you point at it ---- */

function explainTypes() {
  const tip = $('tip');
  let shown;
  let timer;
  const show = (el) => {
    if (el === shown) return;
    clearTimeout(timer);
    shown = el;
    if (tip.matches(':popover-open')) tip.hidePopover();
    if (!el || !about[el.dataset.about]) return;
    timer = setTimeout(() => {
      if (!el.isConnected) return;
      tip.textContent = about[el.dataset.about];
      tip.showPopover();
      const box = el.getBoundingClientRect();
      const width = document.documentElement.clientWidth - tip.offsetWidth - 8;
      const beside = el.closest('.menu')?.getBoundingClientRect().right + 6; // so it doesn't cover the next option
      const below = box.bottom + 6 + tip.offsetHeight < window.innerHeight;
      tip.style.left = `${beside <= width ? beside : Math.max(8, Math.min(box.left, width))}px`;
      tip.style.top = `${beside <= width ? box.top - 6 : below ? box.bottom + 6 : box.top - tip.offsetHeight - 6}px`;
    }, 150);
  };
  const find = (el) => el.closest?.('[data-about]') || el.closest?.('.option')?.querySelector('[data-about]');
  document.addEventListener('pointerover', (e) => show(e.pointerType === 'mouse' ? find(e.target) : null));
  document.addEventListener('focusin', (e) => show(e.target.matches(':focus-visible') ? find(e.target) : null));
  addEventListener('scroll', () => show(null), { capture: true, passive: true });
}

/* ---- distance. The address stays in this browser, apart from looking it up ---- */

function measure() {
  miles = new Map(shows.map((s) => [s.id, nearest(s, spots, place)]));
}

function setPlace(found) {
  const most = found ? place?.miles || USUAL_MILES : 0;
  place = found;
  if (!found) save(PLACE_KEY, '');
  measure();
  $('place').value = place?.label || '';
  change({ miles: most });
}

const say = (text) => { $('place-status').textContent = text; };

/** Looks an address up with OpenStreetMap, which allows one search at a time when a person asks. */
async function lookUp(address) {
  const query = new URLSearchParams({ q: address, format: 'jsonv2', limit: 1, countrycodes: 'us', viewbox: '-124.8,49.1,-120,45.5', bounded: 1 });
  const response = await fetch(`https://nominatim.openstreetmap.org/search?${query}`);
  if (!response.ok) throw new Error(`the address search returned ${response.status}`);
  const [found] = await response.json();
  return found && { label: address, lat: Number(found.lat), lon: Number(found.lon) };
}

function listenForPlace() {
  $('miles').innerHTML = html`${[0, ...MILES].map((m) => html`<div class="option" data-value="${m}"><label><input type="radio" name="miles" value="${m}"><span class="name">${m ? `Within ${m} miles` : 'Any distance'}</span></label><span class="n"></span></div>`)}`.text;
  $('miles').addEventListener('change', (e) => change({ miles: Number(e.target.value) }));
  $('place').value = place?.label || '';
  $('place-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const address = $('place').value.trim();
    if (!address) { say(''); setPlace(null); return; }
    say('Looking…');
    try {
      const found = await lookUp(address);
      if (found) setPlace(found);
      say(found ? '' : "Couldn't find that address. Try adding the city.");
    } catch (err) {
      console.error(err);
      say("Couldn't look that up. Try again in a minute.");
    }
  });
  $('locate').addEventListener('click', () => {
    if (!navigator.geolocation) { say("This browser can't share its location."); return; }
    say('Finding you…');
    navigator.geolocation.getCurrentPosition(({ coords }) => {
      setPlace({ label: 'My location', lat: coords.latitude, lon: coords.longitude });
      say('');
    }, (err) => say(err.code === err.PERMISSION_DENIED ? 'Location is blocked for this page. You can type an address instead.' : "Couldn't find your location. You can type an address instead."), { timeout: 15000, maximumAge: 600000 });
  });
  $('forget').addEventListener('click', () => { say(''); setPlace(null); });
}

/* ---- events ---- */

function listen() {
  $('presets').innerHTML = html`${Object.entries(PRESETS).map(([value, name]) => html`<button type="button" class="box" value="${value}">${name}</button>`)}`.text;
  $('presets').addEventListener('click', (e) => {
    if (e.target.value) change({ when: filters.when === e.target.value ? '' : e.target.value, from: '', to: '' });
  });
  for (const key of ['from', 'to']) $(key).addEventListener('change', (e) => change({ when: '', [key]: e.target.value }));
  $('filters').addEventListener('submit', (e) => { e.preventDefault(); $('q').blur(); });
  $('q').addEventListener('input', (e) => change({ q: e.target.value.trim() }));
  $('any-dates').addEventListener('click', () => change({ when: '', from: '', to: '' }));
  $('closing').addEventListener('click', () => change({ closing: !filters.closing }));
  $('interested').addEventListener('click', () => change({ interested: !filters.interested }));
  $('clear').addEventListener('click', () => {
    change({ ...parseFilters(''), interested: false, miles: 0 });
    $('q').focus({ preventScroll: true });
  });

  $('list').addEventListener('click', (e) => {
    const star = e.target.closest('.star');
    if (!star) return;
    e.preventDefault(); // don't open the row
    const { id } = star.closest('.show').dataset;
    interested = loadInterested(); // another tab may have changed them
    if (!interested.delete(id)) interested.add(id);
    save(INTERESTED_KEY, JSON.stringify([...interested]));
    if (filters.interested) draw();
    else star.setAttribute('aria-pressed', interested.has(id));
  });
  addEventListener('storage', (e) => {
    if (e.key === INTERESTED_KEY) { interested = loadInterested(); draw(); }
  });
  // Back on a tab that was left open: drop shows that have started since
  document.addEventListener('visibilitychange', () => {
    if (document.hidden || seattleNow().slice(0, 13) === now.slice(0, 13)) return;
    now = seattleNow();
    shows = shows.filter((s) => !isOver(s, now));
    draw();
  });
}

/* ---- start ---- */

const byName = (a, b) => a.name.replace(/^The /, '').localeCompare(b.name.replace(/^The /, ''));

async function start() {
  listen();
  listenForPlace();
  placeMenus();
  explainTypes();
  const response = await fetch('data/shows.json');
  if (!response.ok) throw new Error(`shows.json returned ${response.status}`);
  const data = await response.json();
  groups = Object.fromEntries(data.groups.map((g) => [g.id, g]));
  about = Object.fromEntries(data.types.map((t) => [t.id, t.about]));
  names = {
    type: Object.fromEntries(data.types.map((t) => [t.id, t.id])),
    group: Object.fromEntries(data.groups.map((g) => [g.id, g.name])),
    venue: Object.fromEntries(data.venues.map((v) => [v.id, v.name])),
    tickets: TICKETS,
  };
  spots = Object.fromEntries([...data.towns.map((t) => [t.name, t]), ...data.venues.map((v) => [v.id, v])]);
  shows = data.shows.filter((s) => !isOver(s, now));
  texts = new Map(shows.map((s) => [s.id, searchText(s, names)]));
  measure();

  const used = new Set(shows.flatMap((s) => s.groups));
  const tags = new Set(shows.flatMap(tagsOf));
  const types = (who) => data.types.filter((t) => tags.has(t.id) && Boolean(t.who) === who).map((t) => t.id);
  fillMenu('type-menu', [['type', 'Types', [['Kind of show', types(false)], ["Who it's for and by", types(true)]]]]);
  // Some venues list shows too. They go with the venues.
  const alsoVenues = new Set(data.venues.map((v) => v.home));
  const theatreGroups = data.groups.filter((g) => used.has(g.id) && !(g.kind === 'venue' && alsoVenues.has(g.id)));
  const open = new Set(shows.flatMap((s) => s.venues || []));
  fillMenu('group-menu', [
    ['group', 'Theatre groups', [['', theatreGroups.sort(byName).map((g) => g.id)]]],
    ['venue', 'Venues', [['', data.venues.filter((v) => open.has(v.id)).sort(byName).map((v) => v.id)]]],
  ], 'Find a group or venue');
  fillMenu('tickets-menu', [['tickets', 'Tickets', [['', Object.keys(TICKETS)]]]]);

  const updated = seattleNow(new Date(data.updated)).slice(0, 10);
  $('about').textContent = `Theatre around Seattle, Tacoma to Everett, from ${used.size} groups' and venues' own sites. Updated ${dayName(updated)}.`;
  remember();
  draw();
}

start().catch((err) => {
  console.error(err);
  $('list').innerHTML = html`<p class="alert">Couldn't load the shows. Try again in a minute.</p>`.text;
});
