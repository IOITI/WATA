// What PineTS does at each bar, with less work. A backtest runs its script over every
// bar of every day, and spends most of its time there. Four pieces of PineTS cost far
// more than what they do, each because of how V8, Node's engine, keeps objects:
//
//   - A series, made for almost every value a script reads, was given two of its fields
//     through a helper that is handed the name of a property. The helper serves every
//     class of PineTS, so V8 cannot foresee what it does. The fields are assigned.
//   - The context of a run had its 47 fields given by the same helper. Past a dozen
//     fields added so, V8 keeps an object as a hash table: each `$.` of a script was a
//     lookup in it.
//   - The values carried from one bar to the next had their table read again for each
//     name in it. V8 walks a table fast when it is one variable all along.
//   - The date and time of a moment in a time zone were asked of a formatter, moment by
//     moment. How far a zone is ahead of UTC only changes with its clocks: it is asked
//     at both ends of a quarter of an hour, and when the two agree the moments in
//     between are read by arithmetic. The others are asked as before.
//
// None of them changes what is computed (pinetsFaster.test.ts holds the two builds to each
// other). With the script cut into pieces (src/features/ta/engine/pieces.ts), fifteen
// recorded days of the live Kernel VWAP script, 155,318 bars, ran in 9.4 s instead of 22.5,
// for 13.8 s of processor instead of 26.9 (2026-12-29, on a Mac). Left out one at a time,
// each of the four made the run 14 to 30 % longer.
//
// They are for the runner alone (vite.runner.config.ts): the pages' charts run a script
// over one asset at a time. As for the formatters of the time zones (pinetsZoneFormat.ts),
// the build stops when PineTS's code is not the one these were written for. What to do
// then: look for the same four places in the new version, or leave out a change it no
// longer needs, and measure (`watactl ta-bench`, docs/notes/ta-engine.md).

import type { Plugin } from 'vite'

import { isPinets, replaceEach } from './pinetsZoneFormat.ts'
import type { PinetsPatch } from './pinetsZoneFormat.ts'

const WITHOUT = 'A script runs up to twice as long without it (see admin_ui/vite/pinetsFaster.ts).'

// The context's fields as PineTS's constructor gives them, in its order.
const GIVEN =
  'J(this,"data",{open:new y([]),high:new y([]),low:new y([]),close:new y([]),volume:new y([]),hl2:new y([]),hlc3:new y([]),' +
  'ohlc4:new y([]),hlcc4:new y([]),bar_index:new y([])}),J(this,"indicator"),J(this,"cache",{}),J(this,"taState",{}),' +
  'J(this,"strategy"),J(this,"isSecondaryContext",!1),J(this,"chartTimezone",null),J(this,"chartStyle","standard"),' +
  'J(this,"dataVersion",0),J(this,"__maxLoops",5e5),J(this,"NA",NaN),J(this,"warnings",[]),J(this,"alerts",[]),' +
  'J(this,"_alertMode","realtime"),J(this,"_fillsOnTickGrid",!1),J(this,"importResolver",null),J(this,"_rawBar"),' +
  'J(this,"_propOverrides",{}),J(this,"_execTick",0),J(this,"lang"),J(this,"length",0),J(this,"_drawingHelpers",[]),' +
  'J(this,"pine"),J(this,"idx",0),J(this,"params",{}),J(this,"const",{}),J(this,"var",{}),J(this,"let",{}),' +
  'J(this,"lctx",new Map),J(this,"result"),J(this,"plots",{}),J(this,"marketData"),J(this,"source"),J(this,"tickerId"),' +
  'J(this,"timeframe",""),J(this,"pineVersion",null),J(this,"limit"),J(this,"sDate"),J(this,"eDate"),J(this,"fullContext"),' +
  'J(this,"viewportLeft"),J(this,"viewportRight"),J(this,"pineTSCode"),J(this,"transpiledFn",null),J(this,"inputs",{}),' +
  'J(this,"_callStack",[]),J(this,"_pathStack",[]),'

/** `J(this,"name",value),` as `this.name=value,`, for each field; one without a value is undefined, as PineTS leaves it. */
const assigned = (fields: string) =>
  fields
    .split('J(this,"')
    .slice(1)
    .map((field) => field.replace(/^(\w+)"(?:,(.*))?\),$/, (_, name: string, value = 'void 0') => `this.${name}=${value},`))
    .join('')

// PineTS's own way of reading a moment in a zone, under another name; the one its callers ask comes before it.
const ASKED = '__wataMomentOf'
const QUARTER = 900_000
/** The moments read by arithmetic: from 1970 to 2100, where every bar is. A year of two digits would be read as of 1900. */
const FROM = 0
const BEFORE = Date.UTC(2100, 0, 1)
/** The quarters of an hour kept for each zone: forty days of them. */
const QUARTERS_KEPT = 4_096
const MOMENT = `
function __wataAhead(zone, name, quarter) {
  const ahead = (at) => {
    const is = ${ASKED}(at, name);
    return Date.UTC(is.year, is.month - 1, is.day, is.hour, is.minute, is.second) - at;
  };
  const from = quarter * ${QUARTER}, first = ahead(from);
  const same = first === ahead(from + ${QUARTER - 1_000}) ? first : null;
  if (zone.quarters.size >= ${QUARTERS_KEPT}) zone.quarters.clear();
  zone.quarters.set(quarter, same);
  return same;
}
function Bi(at, name) {
  // What is no whole millisecond (a price given for a moment, a date) is asked as before: PineTS drops a fraction before the zone, not after.
  if (!Number.isInteger(at)) return ${ASKED}(at, name);
  const zones = Bi.zones || (Bi.zones = new Map());
  let zone = zones.get(name);
  if (zone === undefined) zones.set(name, zone = { at: NaN, said: null, quarters: new Map() });
  // Its callers only read what they get: the same answer serves the hour, then the minute, of a bar.
  if (zone.at === at) return zone.said;
  let said = null;
  if (at >= ${FROM} && at < ${BEFORE}) {
    const quarter = Math.floor(at / ${QUARTER});
    let ahead = zone.quarters.get(quarter);
    if (ahead === undefined) ahead = __wataAhead(zone, name, quarter);
    if (ahead !== null) {
      const there = new Date(at + ahead);
      said = {
        year: there.getUTCFullYear(), month: there.getUTCMonth() + 1, day: there.getUTCDate(), hour: there.getUTCHours(),
        minute: there.getUTCMinutes(), second: there.getUTCSeconds(), dayOfWeek: there.getUTCDay(),
      };
    }
  }
  if (said === null) said = ${ASKED}(at, name);
  zone.said = Object.freeze(said);
  zone.at = at;
  return said;
}
`

export const PINETS_FASTER_PATCHES: PinetsPatch[] = [
  {
    what: "a series' two last fields",
    find: 'this.data=e,this.offset=i,cl(this,"beforeStart",NaN),cl(this,"varip")}',
    replace: 'this.data=e,this.offset=i,this.beforeStart=NaN,this.varip=void 0}',
  },
  {
    what: "the fields of a run's context",
    find: GIVEN,
    replace: assigned(GIVEN),
  },
  {
    what: 'the values carried from one bar to the next',
    find: 'for(let u of s)if(c[u])for(let h in c[u]){const p=c[u][h];if(p instanceof y){const f=p.get(0);p.data.push(f)}else if(Array.isArray(p)){const f=p[p.length-1];p.push(f)}}};',
    replace:
      'for(let u of s){const w=c[u];if(w)for(let h in w){const p=w[h];if(p instanceof y){const f=p.get(0);p.data.push(f)}else if(Array.isArray(p)){const f=p[p.length-1];p.push(f)}}}};',
  },
  {
    what: 'the date and time of a moment in a time zone',
    find: 'function Bi(t,e){const i=e.trim();',
    replace: `${MOMENT}function ${ASKED}(t,e){const i=e.trim();`,
  },
]

/** A build of PineTS that does the same with less work; throws naming the first change whose code is not there exactly once. */
export function fasterPinets(code: string, patches: PinetsPatch[] = PINETS_FASTER_PATCHES): string {
  return replaceEach(code, patches, WITHOUT)
}

/** For the runner's bundle, whose own check says that PineTS came through (pinetsZoneFormat). */
export function pinetsFaster(): Plugin {
  return {
    name: 'wata-pinets-faster',
    transform(code, id) {
      return isPinets(id) ? { code: fasterPinets(code), map: null } : null
    },
  }
}
