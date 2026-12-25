import test from 'node:test';
import assert from 'node:assert/strict';
import { addDays, check, dateRange, formatFilters, isChecked, isOver, matches, milesBetween, nearest, occursOn, parseFilters, playsIn, price, searchText, seattleNow, soldOut, when } from '../www/shows.js';

const now = '2026-12-24T15:00'; // a Thursday
const show = (more) => ({ id: 'a', title: 'Hamlet', types: ['play'], groups: ['g'], sold_out: 'unknown', ...more });
const names = { group: { g: 'Café Théâtre' }, venue: { v: 'Paramount' } };
const pass = (s, query, more = {}) => matches(s, { ...parseFilters(query), ...more }, { now, text: searchText(s, names), interested: new Set(['b']), miles: more.away });

test('uses Seattle time wherever the visitor is', () => {
  assert.equal(seattleNow(new Date('2026-12-25T07:30:00Z')), '2026-12-24T23:30');
  assert.equal(seattleNow(new Date('2026-12-25T08:05:00Z')), '2026-12-25T00:05');
  assert.equal(addDays('2026-10-31', 2), '2026-11-02'); // the clocks change in between
});

test('the weekend is Friday to Sunday, or what is left of it', () => {
  const weekend = (today) => dateRange({ when: 'weekend' }, today);
  assert.deepEqual(weekend('2026-12-24'), ['2026-12-25', '2026-12-27']);
  assert.deepEqual(weekend('2026-12-26'), ['2026-12-26', '2026-12-27']);
  assert.deepEqual(weekend('2026-12-27'), ['2026-12-27', '2026-12-27']);
  assert.deepEqual(weekend('2026-12-28'), ['2027-01-01', '2027-01-03']);
});

test('date filters use known performances, then the run, then the weekly pattern', () => {
  const run = { start: '2026-12-10', end: '2027-01-10' };
  const times = { performances: ['2026-12-24T14:00', '2027-01-02T19:30'] };
  assert.ok(playsIn(show(run), '2026-12-25', '2026-12-25', now));
  assert.ok(playsIn(show({ ...run, ...times }), '2026-12-25', '2026-12-25', now));
  assert.ok(!playsIn(show({ ...run, ...times, performances_complete: true }), '2026-12-25', '2026-12-25', now));
  assert.ok(!playsIn(show({ ...times, performances_complete: true }), '2026-12-24', '2026-12-24', now), 'already started');
  assert.ok(!playsIn(show({}), '2026-12-24', null, now), 'no dates yet');
  const weekly = show({ recurring: 'Fridays 8pm' });
  assert.ok(playsIn(weekly, '2026-12-25', '2026-12-27', now));
  assert.ok(!playsIn(weekly, '2026-12-26', '2026-12-27', now));
  assert.ok(!playsIn(show({ recurring: 'Fridays', performances: ['2027-01-08T18:00'] }), '2026-12-25', '2027-01-03', now), 'not started yet');
});

test('reads weekly and monthly patterns', () => {
  assert.ok(occursOn('1st, 3rd, 4th & 5th Saturdays of every month', '2026-12-26'));
  assert.ok(!occursOn('1st, 3rd, 4th & 5th Saturdays of every month', '2026-12-12'));
  assert.ok(occursOn('Thursdays - Saturdays at 7:30pm, Sundays at 2pm', '2026-12-25'));
  assert.ok(!occursOn('Thursdays - Saturdays at 7:30pm, Sundays at 2pm', '2026-12-28'));
  assert.ok(occursOn('Most nights', '2026-12-28'));
});

test('a show is over once its last performance starts', () => {
  assert.ok(isOver(show({ end: '2026-12-24', performances: ['2026-12-24T14:00'] }), now));
  assert.ok(!isOver(show({ end: '2026-12-24', performances: ['2026-12-24T19:00'] }), now));
  assert.ok(!isOver(show({ end: '2026-12-24' }), now));
  assert.ok(!isOver(show({ start: '2026-11-01', recurring: 'Fridays' }), now));
});

test('sold out follows the chosen dates', () => {
  const s = show({ sold_out: 'some', performances: ['2026-12-26T19:00', '2027-01-02T19:00'], performances_complete: true, sold_out_performances: ['2026-12-26T19:00'] });
  assert.equal(soldOut(s, null, null, now), 'some');
  assert.equal(soldOut(s, '2026-12-25', '2026-12-27', now), 'yes');
  assert.equal(soldOut(s, '2027-01-01', null, now), 'no');
});

test('filters combine', () => {
  const s = show({ performed_by: 'youth', venues: ['v', 'w'], start: '2026-12-20', end: '2027-01-07' });
  for (const query of ['', 'q=cafe+HAMLET', 'q=paramount', 'type=play,opera', 'venue=w', 'group=g', 'group=g&venue=v', 'closing=1', 'tickets=unknown', 'type=*', 'type=*,-youth', 'hide=type.opera,group.v']) assert.ok(pass(s, query), query);
  for (const query of ['q=hamlet+opera', 'type=opera', 'hide=type.youth', 'type=play&hide=type.youth', 'type=*,-youth,-play', 'venue=x', 'hide=venue.w', 'group=g&venue=x', 'hide=tickets.unknown', 'group=x', 'tickets=on-sale', 'from=2027-02-01']) assert.ok(!pass(s, query), query);
  assert.ok(!pass(show({ end: '2027-01-08' }), 'closing=1'));
  assert.ok(!pass(show({ recurring: 'Fridays' }), 'closing=1'));
  assert.ok(!pass(s, '', { interested: true }));
  assert.ok(pass(show({}), 'venue=*,-v'), 'unchecking a venue keeps shows with no venue');
});

test('checking options, from none or from all', () => {
  assert.deepEqual(check([], 'play', true), ['play']);
  assert.deepEqual(check(['play', 'opera'], 'play', false), ['opera']);
  assert.deepEqual(check(['*'], 'play', false), ['*', '-play']);
  assert.deepEqual(check(['*', '-play'], 'play', true), ['*']);
  assert.ok(isChecked(['*', '-play'], 'opera') && !isChecked(['*', '-play'], 'play') && !isChecked([], 'play'));
});

test('distance is to the nearest place, and unknown places always pass', () => {
  const spots = { paramount: { lat: 47.6131, lon: -122.3315 }, Tacoma: { lat: 47.2529, lon: -122.4443 } };
  const home = { lat: 47.6205, lon: -122.3493 };
  assert.ok(Math.abs(milesBetween(spots.paramount, spots.Tacoma) - 25.4) < 0.3);
  assert.ok(nearest({ venues: ['paramount'], towns: ['Tacoma'] }, spots, home) < 1.1);
  assert.equal(nearest({ venues: ['gone'] }, spots, home), null);
  assert.equal(nearest({ venues: ['paramount'] }, spots, null), null);
  assert.ok(pass(show({}), '', { miles: 15, away: 14.9 }) && pass(show({}), '', { miles: 15, away: null }) && pass(show({}), '', { miles: 0, away: 99 }));
  assert.ok(!pass(show({}), '', { miles: 15, away: 15.1 }));
});

test('the date column and section', () => {
  const column = (more, from) => { const { top, below, section } = when(show(more), now, from); return [top, below, section]; };
  assert.deepEqual(column({ start: '2026-12-01', end: '2026-12-30', performances: ['2026-12-24T14:00', '2026-12-26T19:30'] }), ['Until Dec 30', 'Next: Sat Dec 26 7:30pm', 'On now']);
  assert.deepEqual(column({ start: '2026-12-24', end: '2026-12-24', performances: ['2026-12-24T19:00'] }), ['Dec 24', 'Today 7pm', 'On now']);
  assert.deepEqual(column({ start: '2027-01-08', end: '2027-01-24', performances: ['2027-01-15T19:00'] }), ['Jan 8–24', 'Opens Fri', 'January 2027']);
  assert.deepEqual(column({ start: '2027-01-08', end: '2027-01-24', performances: ['2027-01-07T20:00'] }), ['Jan 8–24', 'First: Thu Jan 7 8pm', 'January 2027'], 'a preview');
  assert.deepEqual(column({ start: '2026-12-26', recurring: 'Fridays' }), ['From Dec 26', 'Fridays', 'Weekly and monthly']);
  assert.deepEqual(column({ start: '2026-12-01', end: '2027-02-28' }, '2027-02-12'), ['Until Feb 28', 'Times on their site', 'Running on Feb 12']);
  assert.deepEqual(column({}), ['Dates TBA', '', 'Dates to be announced']);
});

test('search ignores spelling differences in names', () => {
  const found = (title, q) => matches({ title, types: [], groups: [], sold_out: 'unknown' }, parseFilters(`?q=${q}`), { now, text: searchText({ title, types: [], groups: [] }, names), interested: new Set() });
  for (const q of ['public theatre', 'public theater', 'public theate', 'public theatr', 'public thea']) assert.ok(found('Seattle Public Theater', q), q);
  for (const q of ['taproot theater', 'taproot theatre']) assert.ok(found('Taproot Theatre', q), q);
  for (const q of ['childrens', "children's", 'children’s']) assert.ok(found('Seattle Children’s Theatre', q), q);
  assert.ok(!found('Taproot Theatre', 'public theater'));
});

test('filters survive a trip through the URL, without what only this browser knows', () => {
  const query = 'q=a+%26+b&when=weekend&type=play,opera&group=*,-g&venue=v,w&tickets=on-sale&hide=type.youth,venue.x&closing=1';
  assert.equal(formatFilters({ ...parseFilters(query), interested: true, miles: 15 }), query);
  assert.equal(formatFilters(parseFilters('from=2027-01-05&to=nonsense&when=constructor&city=x&utm_source=y')), 'from=2027-01-05');
});

test('short prices', () => {
  assert.equal(price('$18 General, $15 Student, $5 TeenTix'), '$5–$18');
  assert.equal(price('Starting at $32.50'), 'from $32.50');
  assert.equal(price('Pay what you can'), 'Pay what you can');
});
