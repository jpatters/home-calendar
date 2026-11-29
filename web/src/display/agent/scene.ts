import type { AgentState, WeatherSnapshot } from "../../types";

/** A hobby Ziggy keeps himself busy with when nobody needs him. */
export type Hobby = "read" | "game" | "paint" | "music";
/**
 * What Ziggy is up to when nobody needs him: a drawn hobby, one he invented
 * (by its id), pottering about (`wander`), or cheering Biscuit on while she
 * runs (`cheer`).
 */
export type Activity = Hobby | "wander" | "cheer" | (string & {});
export type Pose = "idle" | "think" | "lookout" | "talk" | "listen" | "sleep" | "confused" | Hobby | "cheer" | "invented";
export type Sky = "day" | "dusk" | "night";
/** What Biscuit the hamster is doing. */
export type Biscuit = "nap" | "wheel";
export type Conditions = "none" | "partly" | "overcast" | "rain" | "snow" | "fog" | "thunder";
export type OutfitId =
  | "winter"
  | "spring"
  | "summer"
  | "fall"
  | "newyear"
  | "valentines"
  | "stpatricks"
  | "easter"
  | "canada"
  | "halloween"
  | "thanksgiving"
  | "christmas"
  | "pajamas";

export interface SceneInput {
  now: Date;
  weather: WeatherSnapshot | null;
  agentState: AgentState;
  /** The tool the agent is running while thinking. */
  tool?: string;
  /** The last reply asked a question and its answer may still come. */
  awaitingReply?: boolean;
  quietStart: string;
  quietEnd: string;
  /** Ids of the hobbies Ziggy invented, oldest first; they join the drawn ones. */
  invented?: string[];
}

export interface Scene {
  pose: Pose;
  outfit: OutfitId;
  sky: Sky;
  conditions: Conditions;
  biscuit: Biscuit;
  /** What Ziggy is up to, even while a turn interrupts it; null in quiet hours. */
  activity: Activity | null;
}

/** Easter Sunday (Gregorian) via the anonymous Meeus/Jones/Butcher algorithm. */
function easterSunday(year: number): Date {
  const a = year % 19;
  const b = Math.floor(year / 100);
  const c = year % 100;
  const d = Math.floor(b / 4);
  const e = b % 4;
  const f = Math.floor((b + 8) / 25);
  const g = Math.floor((b - f + 1) / 3);
  const h = (19 * a + b - d - g + 15) % 30;
  const i = Math.floor(c / 4);
  const k = c % 4;
  const l = (32 + 2 * e + 2 * i - h - k) % 7;
  const m = Math.floor((a + 11 * h + 22 * l) / 451);
  const month = Math.floor((h + l - 7 * m + 114) / 31);
  const day = ((h + l - 7 * m + 114) % 31) + 1;
  return new Date(year, month - 1, day);
}

/** Canadian Thanksgiving: the second Monday of October. */
function thanksgiving(year: number): Date {
  const firstWeekday = new Date(year, 9, 1).getDay();
  const firstMonday = 1 + ((8 - firstWeekday) % 7);
  return new Date(year, 9, firstMonday + 7);
}

const holidayOutfitsByYear = new Map<number, Map<string, OutfitId>>();

function holidayOutfits(year: number): Map<string, OutfitId> {
  let byDate = holidayOutfitsByYear.get(year);
  if (!byDate) {
    const at = (month: number, day: number) => localDate(new Date(year, month - 1, day));
    byDate = new Map<string, OutfitId>([
      [at(1, 1), "newyear"],
      [at(2, 14), "valentines"],
      [at(3, 17), "stpatricks"],
      [localDate(easterSunday(year)), "easter"],
      [at(7, 1), "canada"],
      [localDate(thanksgiving(year)), "thanksgiving"],
      [at(10, 31), "halloween"],
      [at(12, 25), "christmas"],
    ]);
    holidayOutfitsByYear.set(year, byDate);
  }
  return byDate;
}

/** A holiday outfit is worn on the holiday and this many days before it. */
const HOLIDAY_LEAD_DAYS = 2;

function holidayOutfitFor(now: Date): OutfitId | undefined {
  for (let ahead = 0; ahead <= HOLIDAY_LEAD_DAYS; ahead++) {
    const day = new Date(now.getFullYear(), now.getMonth(), now.getDate() + ahead);
    const outfit = holidayOutfits(day.getFullYear()).get(localDate(day));
    if (outfit) return outfit;
  }
  return undefined;
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

function localDate(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function minutesOf(hhmm: string): number {
  const [h, m] = hhmm.split(":").map(Number);
  return h * 60 + m;
}

function seasonOutfit(month: number): OutfitId {
  if (month === 11 || month <= 1) return "winter";
  if (month <= 4) return "spring";
  if (month <= 7) return "summer";
  return "fall";
}

function inQuietHours(minute: number, start: number, end: number): boolean {
  if (start === end) return false;
  if (start < end) return minute >= start && minute < end;
  return minute >= start || minute < end;
}

function poseFor(state: AgentState, tool: string | undefined, awaitingReply: boolean, activity: Activity | null): Pose {
  if (state === "thinking") return tool === "get_weather" ? "lookout" : "think";
  if (state === "talking") return "talk";
  if (state === "error") return "confused";
  if (awaitingReply) return "listen";
  if (activity === null) return "sleep";
  if (activity === "wander") return "idle";
  return (HOBBIES as string[]).includes(activity) || activity === "cheer" ? (activity as Pose) : "invented";
}

const HOBBIES: Hobby[] = ["read", "game", "paint", "music"];
/** Of every 16 quarter hours, about this many are spent pottering about. */
const WANDER_SLOTS = 4;

function fnv1a(s: string): number {
  let h = 0x811c9dc5;
  for (const byte of new TextEncoder().encode(s)) {
    h ^= byte;
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h;
}

const dayPlans = new Map<string, Activity[]>();

// One activity per quarter hour, the same on every display and on the server
// (internal/agent/hobby.go): a hash of the date and quarter picks a wander or,
// from its higher bits, one of the drawn and invented hobbies; a hobby that
// would repeat the previous quarter's moves on to the next one.
function dayPlan(date: string, invented: string[]): Activity[] {
  const key = `${date}|${invented.join(",")}`;
  let plan = dayPlans.get(key);
  if (!plan) {
    const hobbies: Activity[] = [...HOBBIES, ...invented];
    plan = [];
    let prev: Activity | undefined;
    for (let quarter = 0; quarter < 96; quarter++) {
      const h = fnv1a(`${date}#${quarter}`);
      let a: Activity = "wander";
      if (h % 16 >= WANDER_SLOTS) {
        let i = (h >>> 4) % hobbies.length;
        if (hobbies[i] === prev) i = (i + 1) % hobbies.length;
        a = hobbies[i];
      }
      plan.push(a);
      prev = a;
    }
    dayPlans.set(key, plan);
  }
  return plan;
}

// Pottering about while Biscuit takes her quarter-hourly run, Ziggy stops to
// cheer her on.
function activityFor(today: string, minute: number, quiet: boolean, invented: string[]): Activity | null {
  if (quiet) return null;
  const planned = dayPlan(today, invented)[Math.floor(minute / 15)];
  return planned === "wander" && minute % 15 < DAY_RUN_MINUTES ? "cheer" : planned;
}

const DUSK_MINUTES = 30;

function skyFor(minute: number, today: string, weather: WeatherSnapshot | null): Sky {
  const daily = weather?.daily.find((d) => d.date === today);
  if (!daily) return minute >= 7 * 60 && minute < 19 * 60 ? "day" : "night";
  const sunrise = minutesOf(daily.sunrise.slice(11));
  const sunset = minutesOf(daily.sunset.slice(11));
  if (Math.abs(minute - sunrise) <= DUSK_MINUTES || Math.abs(minute - sunset) <= DUSK_MINUTES) return "dusk";
  return minute > sunrise && minute < sunset ? "day" : "night";
}

/** Minutes at the start of each quarter hour that Biscuit spends on her wheel by day. */
const DAY_RUN_MINUTES = 2;

// Biscuit is nocturnal: on her wheel all night, napping by day apart from a
// short run every quarter hour.
function biscuitFor(minute: number, quiet: boolean): Biscuit {
  return quiet || minute % 15 < DAY_RUN_MINUTES ? "wheel" : "nap";
}

function conditionsFor(code: number): Conditions {
  if (code === 2) return "partly";
  if (code === 3) return "overcast";
  if (code === 45 || code === 48) return "fog";
  if ((code >= 51 && code <= 67) || (code >= 80 && code <= 82)) return "rain";
  if ((code >= 71 && code <= 77) || code === 85 || code === 86) return "snow";
  if (code >= 95 && code <= 99) return "thunder";
  return "none";
}

export function sceneFor({
  now,
  weather,
  agentState,
  tool,
  awaitingReply = false,
  quietStart,
  quietEnd,
  invented = [],
}: SceneInput): Scene {
  const today = localDate(now);
  const minute = now.getHours() * 60 + now.getMinutes();
  const quiet = inQuietHours(minute, minutesOf(quietStart), minutesOf(quietEnd));
  const activity = activityFor(today, minute, quiet, invented);
  return {
    pose: poseFor(agentState, tool, awaitingReply, activity),
    outfit: quiet ? "pajamas" : (holidayOutfitFor(now) ?? seasonOutfit(now.getMonth())),
    sky: skyFor(minute, today, weather),
    conditions: weather ? conditionsFor(weather.current.weatherCode) : "none",
    biscuit: biscuitFor(minute, quiet),
    activity,
  };
}
