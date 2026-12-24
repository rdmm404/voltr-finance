// Builds golden files by running the original page's own model code.
// Neither the page nor the map from its names to the neutral ones used here is
// part of this repository: both hold personal details.
//
//   node generate.js <page.html> <map.json> golden.json
//       the invented cases below; personal constants in the page are replaced.
//   node generate.js <page.html> <map.json> <out-of-repo.json> --private <scenarios.json> [--random N]
//       the page's defaults, the saved scenarios and N random cases.
//
// The map has: functions (page functions to load), goals and params (neutral
// name to page name), rows, headline and summary (neutral name to the page's
// result field), warnings ([pattern, code]) and needle (where to find the
// page's list of what-if changes).
'use strict';
const fs = require('fs'), vm = require('vm');

const args = process.argv.slice(2);
const [pagePath, mapPath, outPath] = args;
const flag = name => { const i = args.indexOf(name); return i < 0 ? null : args[i + 1]; };
const scenarioPath = flag('--private');
const randomCount = +(flag('--random') || 0);
if (!pagePath || !mapPath || !outPath) throw Error('usage: node generate.js <page.html> <map.json> <out.json> [--private scenarios.json] [--random N]');
const map = JSON.parse(fs.readFileSync(mapPath, 'utf8'));

/* ---------- the page's code ---------- */
const html = fs.readFileSync(pagePath, 'utf8');
const lines = [...html.matchAll(/<script>([\s\S]*?)<\/script>/g)].map(m => m[1])
  .sort((a, b) => b.length - a.length)[0].split('\n');
const at = re => { const i = lines.findIndex(l => re.test(l)); if (i < 0) throw Error('missing ' + re); return i; };
const fn = name => {
  const i = at(new RegExp('^function ' + name + '\\('));
  const open = s => s.split('{').length - s.split('}').length;
  if (open(lines[i]) === 0) return lines[i];
  const end = lines.findIndex((l, j) => j > i && l === '}');
  return lines.slice(i, end + 1).join('\n');
};
let source = [
  lines.slice(at(/^var MON=/), at(/^var state=/)).join('\n'),
  ...map.functions.map(fn),
].join('\n');

if (scenarioPath) {
  const all = lines.join('\n'), start = all.indexOf(map.needle.from) + map.needle.from.length;
  const list = all.slice(start, all.indexOf(map.needle.to, start));
  source += '\n' + map.needle.functions.map(fn).join('\n') + '\nfunction needle(p){return [' + list + '].filter(Boolean)}';
}

const patterns = {
  deduction: /LTD:([\d.]+)/,
  scale: /\*(1\.\d+);\n\}/,
  anchor: /var out=\[\],d=Date\.UTC\(2027,0,(\d+)\)/,
  tiers: /Math\.min\(p\.rrsp,(\d+)\)\+p\.match\*Math\.max\(0,Math\.min\(p\.rrsp,(\d+)\)-\1\)/,
};
const found = Object.fromEntries(Object.entries(patterns).map(([k, re]) => {
  const m = source.match(re);
  if (!m) throw Error('page changed: cannot find ' + k);
  return [k, m];
}));
let constants = { deduction: +found.deduction[1], scale: +found.scale[1], tiers: [+found.tiers[1], +found.tiers[2]], anchorDay: +found.anchor[1] };
if (!scenarioPath) {
  // A January 1 anchor also gives a year with 27 pays.
  constants = { deduction: 31.25, scale: 1.01, tiers: [2, 6], anchorDay: 1 };
  const [first, second] = constants.tiers;
  source = source
    .replace(patterns.anchor, 'var out=[],d=Date.UTC(2027,0,' + constants.anchorDay + ')')
    .replace(patterns.deduction, 'LTD:' + constants.deduction)
    .replace(patterns.scale, '*' + constants.scale + ';\n}')
    .replace(patterns.tiers, `Math.min(p.rrsp,${first})+p.match*Math.max(0,Math.min(p.rrsp,${second})-${first})`);
}

const elements = {};
const context = { $: id => elements[id] || (elements[id] = {}), unconfirmed: () => 0 };
vm.createContext(context);
vm.runInContext(source + '\nthis.api={D,run,renderWatch,targetData,incomeBy,runway,renderLoan' + (scenarioPath ? ',needle' : '') + '};', context);
const page = context.api;

/* ---------- neutral names ---------- */
const names = map.params;
const goalNames = Object.fromEntries(Object.entries(map.goals).map(([a, b]) => [b, a]));
const pageValue = {
  order: n => n.order.split(',').map(g => map.goals[g]).join(','),
};
const toPage = n => {
  const p = Object.assign({}, page.D);
  for (const [a, b] of Object.entries(names)) p[b] = n[a];
  p.order = pageValue.order(n);
  p.tfsaAll = n.insideAll ? 'yes' : 'no';
  p.efPlan = n.topUp ? 'yes' : 'no';
  p.pullShort = n.borrow ? 'yes' : 'no';
  p.taxWhen = n.taxAtSource ? 'payroll' : 'return';
  return p;
};
const toNeutral = p => Object.assign(
  Object.fromEntries(Object.entries(names).map(([a, b]) => [a, a.endsWith('Month') && p[b] !== 'auto' ? +p[b] : p[b]])),
  {
    order: p.order.split(',').map(g => goalNames[g]).join(','), insideAll: p.tfsaAll === 'yes',
    topUp: p.efPlan !== 'no', borrow: p.pullShort === 'yes', taxAtSource: p.taxWhen === 'payroll',
  });
const get = (object, path) => path.split('.').reduce((o, k) => o[k], object);
const pick = (object, fields) => Object.fromEntries(Object.entries(fields).map(([name, path]) => [name, get(object, path)]));

/* ---------- invented cases ---------- */
const base = {
  salary: 91000, raisePct: 0, raiseMonth: 5, secondSalary: 0, secondMonth: 0,
  retirementPct: 6, retirementFrom: 2, matchRate: 0.4,
  openingChequing: 3200, floor: 1000, share: 15, target: 700, refund: 900,
  spending: 3100, flexible: 350, rent: 1850, rentMonth: 7, rentPct1: 2.1, rentPct2: 2.4, inflation: 2.5,
  januaryExtras: 600, holidayTotal: 2400, holidayAdvance: 900, holidayAdvanceMonth: 1,
  buyPrice: 14000, buyMonth: 'auto', prep: 800, insurance: 220, running: 130, down: 2000, apr: 7.5, term: 48,
  tripBudget: 6000, tripMonth: 19, tripAdvance: 2000, tripAdvanceMonth: 13,
  fee1: 120, fee1Month: 2, fee2: 350, fee2Month: 6, fee3: 260, fee3Month: 'auto',
  room: 12000, roomLimit: 7000, insideAll: false,
  bufferBalance: 6000, bufferNeeds: 2800, bufferMonths: 3, bufferMonthsJob: 5, benefit: 2100, topUp: true,
  borrow: true, taxAtSource: false, order: 'bike,trip,buffer',
};
const invented = {
  'baseline': {},
  'small raise': { raisePct: 4, raiseMonth: 14, salary: 78000, order: 'trip,bike,buffer' },
  'new job': { raisePct: 24, raiseMonth: 8, order: 'bike,trip,buffer', bufferBalance: 7000 },
  'second income, tax at source': { secondSalary: 43000, secondMonth: 7, taxAtSource: true, order: 'trip,buffer,bike', retirementPct: 9 },
  'short months borrow': { spending: 4100, flexible: 700, januaryExtras: 3500, holidayTotal: 6000, openingChequing: 1500, floor: 1800, order: 'trip,bike,buffer' },
  'just under the floor': { openingChequing: 3000, floor: 2500, borrow: false, januaryExtras: 2000 },
  'short months dip': { spending: 4400, flexible: 800, openingChequing: 700, borrow: false, retirementPct: 3 },
  'fixed purchase, short': { buyMonth: 4, buyPrice: 26000, fee3Month: 20, fee2Month: 9 },
  'advance larger than fund': { tripAdvance: 5500, tripAdvanceMonth: 30, tripMonth: 8, tripBudget: 9000, order: 'bike,trip,buffer', share: 0 },
  'everything sheltered, no room': { insideAll: true, room: 500, roomLimit: 3000, salary: 165000, share: 40, bufferBalance: 500, order: 'buffer,bike,trip' },
  'no top-up, never funded': { topUp: false, buyPrice: 90000, salary: 60000, bufferBalance: 20000, share: 50 },
  'high earner, overflow and borrowing': { salary: 210000, room: 0, roomLimit: 1000, share: 30, secondSalary: 95000, secondMonth: 14, holidayAdvanceMonth: 25, holidayTotal: 40000, holidayAdvance: 30000 },
  'rent rises in January, no rent match': { rentMonth: 0, matchRate: 0, retirementPct: 0, inflation: 0, refund: 2500, tripMonth: 35, tripAdvanceMonth: 35, tripBudget: 20000, tripAdvance: 0 },
};

function random(count, seed) {
  let s = seed >>> 0;
  const next = () => { s = (s + 0x6D2B79F5) >>> 0; let t = Math.imul(s ^ (s >>> 15), 1 | s); t ^= t + Math.imul(t ^ (t >>> 7), 61 | t); return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
  const int = (lo, hi, step = 1) => lo + step * Math.floor(next() * ((hi - lo) / step + 1));
  const choose = a => a[int(0, a.length - 1)];
  const orders = ['bike,trip,buffer', 'bike,buffer,trip', 'trip,bike,buffer', 'trip,buffer,bike', 'buffer,bike,trip', 'buffer,trip,bike'];
  return Object.fromEntries(Array.from({ length: count }, (_, i) => ['random ' + i, {
    salary: int(35000, 260000, 500), raisePct: choose([0, int(1, 10), int(11, 50)]), raiseMonth: int(0, 35),
    secondSalary: choose([0, 0, int(1000, 180000, 1000)]), secondMonth: int(0, 35),
    retirementPct: int(0, 10), retirementFrom: int(0, 11), matchRate: int(0, 20) / 20,
    openingChequing: int(0, 15000, 1), floor: int(0, 4000, 250), share: int(0, 50, 5), target: int(0, 3000, 50), refund: int(0, 3000, 100),
    spending: int(2000, 8000, 1) + choose([0, 0.52]), flexible: int(0, 2000, 5), rent: choose([0, int(1000, 3500, 50)]), rentMonth: int(0, 11),
    rentPct1: int(0, 50) / 10, rentPct2: int(0, 50) / 10, inflation: int(0, 8) / 2,
    januaryExtras: int(0, 4000, 100), holidayTotal: int(0, 9000, 100), holidayAdvance: int(0, 5000, 100), holidayAdvanceMonth: int(0, 3),
    buyPrice: int(5000, 35000, 500), buyMonth: choose(['auto', 'auto', int(0, 35)]), prep: int(0, 3000, 100),
    insurance: int(0, 600, 25), running: int(0, 400, 25), down: int(0, 8000, 500), apr: int(0, 12, 1), term: int(6, 84, 6),
    tripBudget: int(5000, 20000, 500), tripMonth: int(5, 35), tripAdvance: int(0, 10000, 250), tripAdvanceMonth: int(0, 35),
    fee1: choose([0, 159.75]), fee1Month: int(0, 35), fee2: choose([0, int(100, 900, 25)]), fee2Month: int(0, 35),
    fee3: choose([0, int(100, 600, 25) + 0.25]), fee3Month: choose(['auto', int(0, 35)]),
    room: int(0, 30000, 500), roomLimit: int(0, 8000, 500), insideAll: next() < 0.35,
    bufferBalance: int(0, 25000, 500), bufferNeeds: int(1500, 6000, 50), bufferMonths: int(2, 16) / 2, bufferMonthsJob: int(2, 16) / 2,
    benefit: int(0, 4000, 100), topUp: next() < 0.85, borrow: next() < 0.8, taxAtSource: next() < 0.3, order: choose(orders),
  }]));
}

/* ---------- what the page computes ---------- */
// The page's list of what-if rows covers these shapes; --private runs its own.
const invented_changes = n => [
  { flexible: Math.max(0, n.flexible - 150) },
  { flexible: n.flexible + 150 },
  { retirementPct: n.retirementPct === 3 ? 7 : 3 },
  n.raisePct === 0 ? { raisePct: 13, raiseMonth: 4 } : { raisePct: 0 },
  { buyPrice: n.buyPrice - 1500 },
  { order: n.order.replace(/bike|trip/g, g => g === 'bike' ? 'trip' : 'bike') },
  n.share ? { share: 0 } : { share: 25 },
  n.retirementPct === 0 ? null : { retirementPct: 0 },
  { insurance: n.insurance + 75 },
  n.secondSalary === 0 ? { secondSalary: 27000, secondMonth: 11 } : null,
  { januaryExtras: n.januaryExtras + 500 },
].filter(Boolean);

const changedParams = n => {
  if (!scenarioPath) return invented_changes(n).map(mods => Object.assign({}, n, mods));
  return page.needle(toPage(n)).map(row => {
    const mods = {};
    for (const [key, value] of Object.entries(row[1])) {
      const name = key === 'order' ? 'order' : Object.keys(names).find(a => names[a] === key);
      if (!name) throw Error('unmapped change to ' + key);
      mods[name] = key === 'order' ? value.split(',').map(g => goalNames[g]).join(',') : value;
    }
    return Object.assign({}, n, mods);
  });
};

const headline = r => pick(r, map.headline);

function expected(n) {
  const p = toPage(n), r = page.run(p);
  page.renderWatch(r, p);
  const warnings = elements.watch.innerHTML.split('<div class="wrow">').slice(1)
    .map(s => s.replace(/<span class="st [a-z]+">[A-Z]+<\/span>/, '').replace(/<[^>]+>/g, ''))
    .filter(s => !/^No problems|unconfirmed/.test(s))
    .map(s => { const m = map.warnings.find(([re]) => new RegExp(re).test(s)); if (!m) throw Error('unmapped warning: ' + s); return m[1]; });
  page.renderLoan(r, p);
  const loan = Object.fromEntries([['borrowed', /Borrowed at[^<]*<\/span><b>[^$<]*\$([\d,]+)/], ['monthly', /Loan payment<\/span><b>[^$<]*\$([\d,]+)/], ['interest', /Interest over the term<\/span><b>[^$<]*\$([\d,]+)/]]
    .map(([k, re]) => [k, +elements.loanBody.innerHTML.match(re)[1].replace(/,/g, '')]));
  const needs = Math.max(1, p[names.bufferNeeds]);
  const paid = r.B.P.filter(x => x.mi < 12).find((x, i) => i > 0 && x.cpe < 1);
  return {
    rows: r.S.rows.map((x, i) => {
      const full = Object.assign({ base: r.B.months[i].base, bonus: r.B.months[i].bonus }, x);
      const unmapped = Object.keys(full).filter(k => !Object.values(map.rows).includes(k));
      if (unmapped.length) throw Error('unmapped row fields: ' + unmapped);
      return pick(full, map.rows);
    }),
    pays: r.B.P.map(x => Object.assign({}, x, { d: x.d.toISOString().slice(0, 10) })),
    summary: Object.assign(headline(r), pick(r, map.summary)),
    // The second earner's column is named after a person on the page; derive it instead.
    years: page.incomeBy(r, p).map(({ mine, gross, net, ref, rrsp, cash }, i) => ({ mine, second: gross - mine, gross, net, ref, rrsp, cash, deposits: r.S.rows.slice(i * 12, i * 12 + 12).reduce((a, x) => a + x[map.rows.deposits], 0) })),
    paidOff: paid ? paid.d.toISOString().slice(0, 10) : null,
    target: page.targetData(p),
    runway: [page.runway(p[names.bufferBalance], needs, p[names.benefit]), page.runway(get(r, map.headline.bufferEnd), needs, p[names.benefit])],
    loan, warnings,
    changes: changedParams(n).map(params => ({ params, summary: headline(page.run(toPage(params))) })),
  };
}

/* ---------- write ---------- */
let cases;
if (scenarioPath) {
  const scenarios = JSON.parse(fs.readFileSync(scenarioPath, 'utf8'));
  delete scenarios._note;
  cases = [['default', page.D], ...Object.entries(scenarios).map(([k, v]) => [k, Object.assign({}, page.D, v)])]
    .map(([name, p]) => [name, toNeutral(p)])
    .concat(Object.entries(random(randomCount, 20261224)));
} else {
  cases = Object.entries(invented).map(([name, mods]) => [name, Object.assign({}, base, mods)]);
}
// Month rows are repetitive; one case per line keeps the file diffable enough.
const body = cases.map(([name, params]) => JSON.stringify({ name, params, want: expected(params) }));
fs.writeFileSync(outPath, '{"constants":' + JSON.stringify(constants) + ',"cases":[\n' + body.join(',\n') + '\n]}\n');
console.log(cases.length + ' cases -> ' + outPath);
