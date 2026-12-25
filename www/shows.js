// Date, filter and URL logic, with no DOM, so it can be tested in Node.
// Days are 'YYYY-MM-DD' and times are 'YYYY-MM-DDTHH:MM', both in Seattle time, so they compare as text.

export const PRESETS = { today: 'Today', weekend: 'This weekend', week: '7 days', month: '30 days' };
export const TICKETS = { 'on-sale': 'On sale', 'some-left': 'Some sold out', 'sold-out': 'Sold out', unknown: "We don't know" };
export const MILES = [2, 5, 10, 15, 25, 50];
export const USUAL_MILES = 15;
export const NO_TIMES = 'Times on their site';
const REGULAR = 'Weekly and monthly';
const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'];
const FOREVER = '9999-12-31';

export const seattleNow = (date = new Date()) =>
  date.toLocaleString('sv-SE', { timeZone: 'America/Los_Angeles' }).slice(0, 16).replace(' ', 'T');

const utc = (day) => new Date(`${day.slice(0, 10)}T00:00Z`);
const dayOf = (time) => time.slice(0, 10);
const max = (a, b) => (a > b ? a : b);
const min = (a, b) => (a < b ? a : b);
export const weekday = (day) => utc(day).getUTCDay();
export const addDays = (day, n) => new Date(utc(day).getTime() + n * 86400000).toISOString().slice(0, 10);

const format = (day, options) => utc(day).toLocaleDateString('en-US', { timeZone: 'UTC', ...options });
export const weekdayName = (day) => format(day, { weekday: 'short' });
export function dayName(day, today) {
  const far = today && day > addDays(today, 300);
  return format(day, { month: 'short', day: 'numeric', ...(far && { year: 'numeric' }) });
}
export function clock(time) {
  const [h, m] = time.slice(11, 16).split(':');
  return `${h % 12 || 12}${m === '00' ? '' : `:${m}`}${h < 12 ? 'am' : 'pm'}`;
}

/** What kind of show it is, and who it's for and by. The page doesn't mention professionals, since that's the usual case. */
export const tagsOf = (show) => [...show.types, ...(show.performed_by && show.performed_by !== 'professional' ? [show.performed_by] : [])];

export const upcoming = (show, now) => (show.performances || []).filter((p) => p >= now).sort();

const openEnded = (show) => Boolean(show.recurring && !show.end);

/** The last day of the run, or null if we don't know it. */
export function lastDay(show) {
  if (show.end) return show.end;
  if (show.recurring) return null;
  const last = [...(show.performances || [])].sort().at(-1);
  if (last && show.performances_complete) return dayOf(last);
  return show.start && last ? max(show.start, dayOf(last)) : last ? dayOf(last) : show.start || null;
}

export function isOver(show, now) {
  const end = lastDay(show);
  const today = dayOf(now);
  return Boolean(end) && (end < today || (end === today && show.performances?.length > 0 && !upcoming(show, now).length));
}

/** Whether text like "1st & 3rd Fridays" or "Thursdays - Saturdays" covers a day. Unclear text counts as yes. */
export function occursOn(text, day) {
  const words = text.toLowerCase();
  const name = '(sun|mon|tue|wed|thu|fri|sat)[a-z]*';
  const covered = new Set([...words.matchAll(new RegExp(`\\b${name}`, 'g'))].map((m) => DAYS.indexOf(m[1])));
  for (const [, a, b] of words.matchAll(new RegExp(`\\b${name}\\s*(?:-|–|to|through)\\s*${name}`, 'g'))) {
    for (let d = DAYS.indexOf(a); d !== DAYS.indexOf(b); d = (d + 1) % 7) covered.add(d);
  }
  if (!covered.size) return true;
  if (!covered.has(weekday(day))) return false;
  const nths = ['1st|first', '2nd|second', '3rd|third', '4th|fourth', '5th|fifth']
    .flatMap((w, i) => (new RegExp(`\\b(${w})\\b`).test(words) ? [i + 1] : []));
  return !nths.length || nths.includes(Math.ceil(Number(day.slice(8)) / 7));
}

/** The [from, to] days a filter covers. An open side is null. */
export function dateRange(filters, today) {
  const { when } = filters;
  if (when === 'today') return [today, today];
  if (when === 'week') return [today, addDays(today, 6)];
  if (when === 'month') return [today, addDays(today, 29)];
  if (when === 'weekend') {
    const untilSunday = (7 - weekday(today)) % 7;
    return [addDays(today, Math.max(0, untilSunday - 2)), addDays(today, untilSunday)];
  }
  return [filters.from || null, filters.to || null];
}

/** Whether a show plays between two days, as far as we know. */
export function playsIn(show, from, to, now) {
  if (!from && !to) return true;
  from = max(from || '', dayOf(now));
  to = to || FOREVER;
  const coming = upcoming(show, now);
  if (coming.some((p) => dayOf(p) >= from && dayOf(p) <= to)) return true;
  if (coming.length && show.performances_complete) return false;
  if (!show.start && !show.recurring) return false;

  let first = max(show.start || '', from);
  const last = min(lastDay(show) || FOREVER, to);
  if (!show.recurring) return first <= last;
  if (coming.length) first = max(first, dayOf(coming[0]));
  for (let day = first, i = 0; day <= last && i < 62; day = addDays(day, 1), i++) {
    if (occursOn(show.recurring, day)) return true;
  }
  return false;
}

/** Sold out: yes, no, some or unknown. For a date range, it's about the performances in that range. */
export function soldOut(show, from, to, now) {
  const gone = show.sold_out_performances || [];
  if (show.sold_out !== 'some' || !gone.length || !show.performances_complete) return show.sold_out;
  const wanted = upcoming(show, now).filter((p) => dayOf(p) >= (from || '') && dayOf(p) <= (to || FOREVER));
  const left = wanted.filter((p) => !gone.includes(p)).length;
  return !wanted.length ? 'some' : !left ? 'yes' : left === wanted.length ? 'no' : 'some';
}

// Ignores accents, capitals and apostrophes. "Theater" and "theatre" both become "theat", so half-typed ones match too.
const plain = (text) => text.normalize('NFD').replace(/[\u0300-\u036f‘’']/g, '').toLowerCase().replace(/theat(er|re|e|r)/g, 'theat');

/** `names` has the group and venue names by id. */
export function searchText(show, names) {
  return plain([show.title, show.description, show.producer, show.venue, show.city, ...tagsOf(show), ...show.groups.map((g) => names.group[g]), ...(show.venues || []).map((v) => names.venue[v])].filter(Boolean).join(' '));
}

/** The filters that are lists of values to check, with a show's own values. */
export const CHOICES = {
  type: tagsOf,
  group: (show) => show.groups,
  venue: (show) => show.venues || [],
  tickets: (show, from, to, now) => [{ no: 'on-sale', some: 'some-left', yes: 'sold-out' }[soldOut(show, from, to, now)] || 'unknown'],
};

// A list is empty for no filter, or the checked values, or '*' and the unchecked ones, like ['*', '-play'].
export const isChecked = (list, value) => (list[0] === '*' ? !list.includes(`-${value}`) : list.includes(value));
export function check(list, value, on) {
  const all = list[0] === '*';
  const entry = all ? `-${value}` : value;
  const rest = list.filter((v) => v !== entry);
  return on === all ? rest : [...rest, entry];
}

/** Whether a show passes the filters. `skip` leaves one filter out, to count what its options would give. */
export function matches(show, filters, { now, text, interested, miles }, skip) {
  const today = dayOf(now);
  const [from, to] = dateRange(filters, today);
  for (const [key, valuesOf] of Object.entries(CHOICES)) {
    if (key === skip) continue;
    const values = valuesOf(show, from, to, now);
    if (values.some((v) => filters.hide.includes(`${key}.${v}`))) return false;
    if (filters[key].length && !values.some((v) => isChecked(filters[key], v)) && !(filters[key][0] === '*' && !values.length)) return false;
  }
  // A show stays in the list if we don't know where it is
  return (skip === 'miles' || !filters.miles || miles === null || miles === undefined || miles <= filters.miles)
    && plain(filters.q).split(/\s+/).every((word) => text.includes(word))
    && (!filters.closing || (lastDay(show) || FOREVER) <= addDays(today, 14))
    && (!filters.interested || interested.has(show.id))
    && playsIn(show, from, to, now);
}

/** What the date column says, which section a show goes in, and its sort key. */
export function when(show, now, from) {
  const today = dayOf(now);
  const anchor = max(from || '', today);
  let coming = upcoming(show, now).filter((p) => dayOf(p) >= anchor);
  const start = show.start || (coming[0] && dayOf(coming[0]));
  if (!start && !show.recurring) return { top: 'Dates TBA', below: '', section: 'Dates to be announced', sort: '3' };
  // If the opening isn't in the times we have, don't call a later one "next"
  if (coming.length && start > anchor && dayOf(coming[0]) > start) coming = [];
  const next = coming[0] || max(start || '', anchor);

  if (openEnded(show)) {
    return { top: start > today ? `From ${dayName(start, today)}` : 'Ongoing', below: show.recurring, section: REGULAR, sort: `1${next}` };
  }

  const end = lastDay(show) || start;
  let top = `${dayName(start, today)} – ${dayName(end, today)}`;
  if (end === start) top = dayName(start, today);
  else if (start <= today) top = `Until ${dayName(end, today)}`;
  else if (start.slice(0, 7) === end.slice(0, 7)) top = `${dayName(start)}–${dayName(end, today).replace(/^\w+ /, '')}`;

  let below;
  if (coming.length) {
    const day = dayOf(next);
    below = `${day === today ? 'Today' : day === start ? weekdayName(day) : `${day < start ? 'First' : 'Next'}: ${weekdayName(day)} ${dayName(day)}`} ${clock(next)}`;
  } else if (show.recurring) below = show.recurring;
  else if (start > today) below = `${end === start ? '' : 'Opens '}${weekdayName(start)}`;
  else below = NO_TIMES;

  const day = dayOf(next);
  let section = format(day, { month: 'long', year: 'numeric' });
  if (start <= anchor || day === today) section = anchor === today ? 'On now' : `Running on ${dayName(anchor)}`;
  else if (day.slice(0, 7) === today.slice(0, 7)) section = `Later in ${format(day, { month: 'long' })}`;
  return { top, below, section, sort: `${start <= anchor || day === today ? 0 : 2}${next}~${end}` };
}

export function price(text) {
  if (!text) return '';
  const amounts = [...text.matchAll(/\$\s?(\d+(?:\.\d+)?)/g)].map((m) => Number(m[1]));
  if (!amounts.length) return /\bfree\b/i.test(text) ? 'Free' : /pay what|sliding|donation/i.test(text) ? 'Pay what you can' : '';
  const [low, high] = [Math.min(...amounts), Math.max(...amounts)].map((a) => `$${Number.isInteger(a) ? a : a.toFixed(2)}`);
  if (low !== high) return `${low}–${high}`;
  return /start|from|\+/i.test(text) ? `from ${low}` : low;
}

/** [venue, city] pairs. A show that moves lists both, separated by semicolons. */
export function places(show) {
  if (!show.venue) return [];
  const venues = show.venue.split(';').map((v) => v.trim());
  const cities = (show.city || '').split(';').map((c) => c.trim());
  return venues.map((v, i) => [v, cities.length === venues.length ? cities[i] : cities[0]]);
}

export function mapUrl(venue, city) {
  // A note like "(encore Feb 20 at ...)" isn't part of the address
  const where = venue.replace(/\s*\((?!\d)[^)]*\)/g, '');
  return `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent([where, city, 'WA'].filter(Boolean).join(', '))}`;
}

/** Miles between two { lat, lon } places, in a straight line. */
export function milesBetween(a, b) {
  const rad = Math.PI / 180;
  const h = Math.sin((b.lat - a.lat) * rad / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin((b.lon - a.lon) * rad / 2) ** 2;
  return 7918 * Math.asin(Math.sqrt(h));
}
/** How far the nearest of a show's places is, or null if we don't know where it is. */
export function nearest(show, spots, from) {
  const all = [...(show.venues || []), ...(show.towns || [])].map((id) => spots[id]).filter(Boolean);
  return from && all.length ? Math.min(...all.map((s) => milesBetween(from, s))) : null;
}
export const milesText = (miles) => `${miles < 10 ? miles.toFixed(1) : Math.round(miles)} mi`;

const LISTS = [...Object.keys(CHOICES), 'hide'];
export const FILTER_KEYS = ['q', 'when', 'from', 'to', ...LISTS, 'closing'];
const isDay = (text) => /^\d{4}-\d\d-\d\d$/.test(text || '') && !Number.isNaN(utc(text).getTime());

export function parseFilters(query) {
  const params = new URLSearchParams(query);
  const filters = { q: (params.get('q') || '').trim() };
  for (const key of LISTS) filters[key] = (params.get(key) || '').split(',').filter(Boolean);
  filters.when = Object.hasOwn(PRESETS, params.get('when') || '') ? params.get('when') : '';
  for (const key of ['from', 'to']) filters[key] = !filters.when && isDay(params.get(key)) ? params.get(key) : '';
  filters.closing = params.get('closing') === '1';
  return filters;
}

/** The query string for the filters. Interested shows and your address belong to one browser, so they're never in it. */
export function formatFilters(filters) {
  const params = new URLSearchParams();
  const values = { ...filters, closing: filters.closing ? '1' : '' };
  for (const key of FILTER_KEYS) {
    const value = String(values[key]).trim();
    if (value) params.set(key, value);
  }
  return params.toString().replaceAll('%2C', ',');
}
