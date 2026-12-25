import { LOZENGES, PRESETS, NO_TIMES, clock, citiesOf, dateRange, dayName, formatFilters, isOver, mapUrl, matches, parseFilters, places, price, searchText, seattleNow, soldOut, tagsOf, upcoming, weekdayName, when } from './shows.js';

const $ = (id) => document.getElementById(id);
const FILTERS_KEY = 'seattle-shows-filters';
const FAVORITES_KEY = 'seattle-shows-favorites';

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
function loadFavorites() {
  try { return new Set(JSON.parse(load(FAVORITES_KEY)) || []); } catch { return new Set(); }
}

let favorites = loadFavorites();
let now = seattleNow();
let shows = [];
let groups = {};
let groupNames = {};
let texts = new Map();
let rows = new Map();

/* ---- filters: the URL wins, then the ones from last time ---- */

function startFilters() {
  const fromUrl = parseFilters(location.search);
  if (formatFilters(fromUrl)) return { ...fromUrl, favorites: Boolean(history.state?.favorites) };
  const saved = load(FILTERS_KEY) || '';
  const filters = { ...parseFilters(saved), favorites: new URLSearchParams(saved).get('favorites') === '1' };
  if (filters.to && filters.to < now.slice(0, 10)) filters.from = filters.to = '';
  return filters;
}
let filters = startFilters();

function remember() {
  const query = formatFilters(filters);
  const others = new URLSearchParams(location.search);
  for (const key of ['q', 'when', 'from', 'to', 'type', 'hide', 'city', 'group', 'tickets', 'closing']) others.delete(key);
  const search = [query, others.toString()].filter(Boolean).join('&');
  history.replaceState({ favorites: filters.favorites }, '', location.pathname + (search && `?${search}`) + location.hash);
  save(FILTERS_KEY, [query, filters.favorites && 'favorites=1'].filter(Boolean).join('&'));
}

function change(changes) {
  filters = { ...filters, ...changes };
  remember();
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
  const saved = favorites.has(show.id);
  return html`<summary>
<button type="button" class="star" aria-label="Favorite ${show.title}" aria-pressed="${saved}"></button>
<span class="thumb">${show.poster ? html`<img src="data/posters/${show.poster}-s.jpg" alt="" loading="lazy">` : html`<b aria-hidden="true">${show.title.replace(/^[^\p{L}\p{N}]+/u, '').slice(0, 1)}</b>`}</span>
<span class="when"><b>${top}</b><small title="${below}"><span class="${below === NO_TIMES ? 'later' : ''}">${below}</span><span class="phone">${by}</span></small></span>
<span class="what"><span class="t"><b title="${show.title}">${show.title}</b>${tagsOf(show).map((t) => html`<i class="loz ${t}">${t}</i>`)}</span><small>${show.description}</small></span>
<span class="who"><b title="${by}">${by}</b><small>${at.length ? at.flatMap((a, i) => (i ? ['; ', a] : [a])) : show.city}</small></span>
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
    const name = groupNames[s.group] || s.group;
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
    message.textContent = filters.favorites && !favorites.size
      ? 'No favorites yet. Click the ☆ on a show to add one.'
      : 'No shows match these filters.';
    nodes.push(message);
  }
  $('list').replaceChildren(...nodes);
  $('count').textContent = found.length === shows.length ? `${shows.length} shows` : `${found.length} of ${shows.length} shows`;
}

const context = (show) => ({ now, text: texts.get(show.id), favorites });

function drawFilters() {
  if ($('q').value.trim() !== filters.q) $('q').value = filters.q;
  for (const button of $('presets').children) button.setAttribute('aria-pressed', button.value === filters.when && !(filters.from || filters.to));
  $('from').value = filters.from;
  $('to').value = filters.to;
  $('tickets').value = filters.tickets;
  $('tickets').classList.toggle('on', Boolean(filters.tickets));
  $('closing').setAttribute('aria-pressed', filters.closing);
  $('favorites').setAttribute('aria-pressed', filters.favorites);

  const today = now.slice(0, 10);
  const short = (day) => dayName(day, today);
  const dates = filters.from && filters.to ? (filters.from === filters.to ? short(filters.from) : `${short(filters.from)} – ${short(filters.to)}`)
    : filters.from ? `From ${short(filters.from)}` : filters.to ? `Until ${short(filters.to)}` : '';
  drawButton('dates', 'Dates', dates);
  const names = (list, name = (v) => v) => (list.length > 2 ? `${list.length} picked` : list.map(name).join(', '));
  drawButton('type', 'Type', [names(filters.type), filters.hide.length && `not ${names(filters.hide)}`].filter(Boolean).join(', '));
  drawButton('city', 'City', names(filters.city));
  drawButton('group', 'Group', names(filters.group, (id) => groupNames[id] || id));
  $('clear').hidden = !formatFilters(filters) && !filters.favorites;

  for (const [key, valuesOf] of [['type', tagsOf], ['city', citiesOf], ['group', (s) => s.groups]]) {
    const counts = {};
    for (const show of shows) {
      if (matches(show, filters, context(show), key)) for (const v of valuesOf(show)) counts[v] = (counts[v] || 0) + 1;
    }
    for (const option of $(`${key}-menu`).querySelectorAll('.option')) {
      const { value } = option.dataset;
      option.querySelector('.n').textContent = counts[value] || 0;
      option.classList.toggle('none', !counts[value]);
      option.querySelector('input').checked = filters[key].includes(value);
      option.querySelector('.hide')?.setAttribute('aria-pressed', filters.hide.includes(value));
    }
    $(`${key}-menu`).querySelector('.any').disabled = !filters[key].length && !(key === 'type' && filters.hide.length);
  }
}

function drawButton(key, name, value) {
  const button = $(`${key}-button`);
  button.textContent = value || name;
  button.setAttribute('aria-label', value ? `${name}: ${value}` : name);
  button.classList.toggle('on', Boolean(value));
}

function draw() {
  drawFilters();
  drawList();
}

/* ---- filter menus ---- */

const optionHtml = (key, value, name, className) => html`<div class="option" data-value="${value}"><label><input type="checkbox"> <span class="${className}">${name}</span></label>${key === 'type' && html`<button type="button" class="hide" aria-label="Hide ${name}">hide</button>`}<span class="n"></span></div>`;

function fillMenu(key, sections, search) {
  const menu = $(`${key}-menu`);
  menu.innerHTML = html`<div class="menu-top">${search && html`<input type="search" class="box find" placeholder="Find a group" aria-label="Find a group" autocomplete="off">`}<button type="button" class="any">Any ${key}</button></div>
${sections.map(([title, options]) => html`<section>${title && html`<h3 class="section-head">${title}</h3>`}<div class="options">${options.map((o) => optionHtml(key, ...o))}</div></section>`)}`.text;

  menu.addEventListener('change', (e) => {
    const value = e.target.closest('.option')?.dataset.value;
    if (value) toggle(key, value);
  });
  menu.addEventListener('click', (e) => {
    if (e.target.matches('.any')) change({ [key]: [], ...(key === 'type' && { hide: [] }) });
    if (e.target.matches('.hide')) toggle('hide', e.target.closest('.option').dataset.value);
  });
  menu.querySelector('.find')?.addEventListener('input', (e) => {
    const words = e.target.value.trim().toLowerCase();
    for (const option of menu.querySelectorAll('.option')) option.hidden = !option.querySelector('label').textContent.toLowerCase().includes(words);
    for (const section of menu.querySelectorAll('section')) section.hidden = !section.querySelector('.option:not([hidden])');
  });
}

function toggle(key, value) {
  const on = filters[key].includes(value);
  const changes = { [key]: on ? filters[key].filter((v) => v !== value) : [...filters[key], value] };
  // Showing only a type and hiding it can't both be on
  const other = { type: 'hide', hide: 'type' }[key];
  if (other) changes[other] = filters[other].filter((v) => v !== value);
  change(changes);
}

function placeMenus() {
  for (const menu of document.querySelectorAll('.menu')) {
    const button = $(menu.id.replace('menu', 'button'));
    const place = () => {
      const box = button.getBoundingClientRect();
      const space = document.documentElement.clientWidth - menu.offsetWidth - 8;
      menu.style.left = `${Math.max(8, Math.min(box.left, space))}px`;
      menu.style.top = `${box.bottom + 4}px`;
      menu.style.maxHeight = `${Math.max(200, window.innerHeight - box.bottom - 16)}px`;
    };
    menu.addEventListener('toggle', (e) => {
      if (e.newState === 'open') {
        place();
        addEventListener('resize', place);
        addEventListener('scroll', place);
      } else {
        removeEventListener('resize', place);
        removeEventListener('scroll', place);
      }
    });
  }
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
  $('tickets').addEventListener('change', (e) => change({ tickets: e.target.value }));
  $('closing').addEventListener('click', () => change({ closing: !filters.closing }));
  $('favorites').addEventListener('click', () => change({ favorites: !filters.favorites }));
  $('clear').addEventListener('click', () => {
    change({ ...parseFilters(''), favorites: false });
    $('q').focus({ preventScroll: true });
  });

  $('list').addEventListener('click', (e) => {
    const star = e.target.closest('.star');
    if (!star) return;
    e.preventDefault(); // don't open the row
    const { id } = star.closest('.show').dataset;
    favorites = loadFavorites(); // another tab may have changed them
    if (!favorites.delete(id)) favorites.add(id);
    save(FAVORITES_KEY, JSON.stringify([...favorites]));
    if (filters.favorites) draw();
    else star.setAttribute('aria-pressed', favorites.has(id));
  });
  addEventListener('storage', (e) => {
    if (e.key === FAVORITES_KEY) { favorites = loadFavorites(); draw(); }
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
  placeMenus();
  const response = await fetch('data/shows.json');
  if (!response.ok) throw new Error(`shows.json returned ${response.status}`);
  const data = await response.json();
  groups = Object.fromEntries(data.groups.map((g) => [g.id, g]));
  groupNames = Object.fromEntries(data.groups.map((g) => [g.id, g.name]));
  shows = data.shows.filter((s) => !isOver(s, now));
  texts = new Map(shows.map((s) => [s.id, searchText(s, groupNames)]));

  const used = new Set(shows.flatMap((s) => s.groups));
  const kinds = (kind) => data.groups.filter((g) => used.has(g.id) && (g.kind === 'venue') === (kind === 'venue')).sort(byName).map((g) => [g.id, g.name]);
  const tags = new Set(shows.flatMap(tagsOf));
  fillMenu('type', [['', LOZENGES.filter((t) => tags.has(t)).map((t) => [t, t, `loz ${t}`])]]);
  fillMenu('city', [['', [...new Set(shows.flatMap(citiesOf))].sort().map((c) => [c, c])]]);
  fillMenu('group', [['Theatre groups', kinds('group')], ['Venues', kinds('venue')]], true);

  const updated = seattleNow(new Date(data.updated)).slice(0, 10);
  $('about').textContent = `Theatre from Tacoma to Everett, from ${used.size} groups' and venues' own sites. Updated ${dayName(updated)}.`;
  remember();
  draw();
}

start().catch((err) => {
  console.error(err);
  $('list').innerHTML = html`<p class="alert">Couldn't load the shows. Try again in a minute.</p>`.text;
});
