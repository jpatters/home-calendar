import type {
  AgentState,
  Baseball,
  BaseballGame,
  BaseballSnapshot,
  Hockey,
  HockeyGame,
  HockeySnapshot,
  WeatherSnapshot,
} from "../../types";
import { clearSkyIrradiance, solarElevation } from "./sun";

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
/**
 * What Biscuit the hamster is doing in her cage: curled up in her nest, running
 * on her wheel, at her food bowl or water bottle, washing her face, standing at
 * the bars looking out at the room, or burrowing in her bedding.
 */
export type Biscuit = "nap" | "wheel" | "eat" | "drink" | "groom" | "peek" | "dig";
export type Conditions = "none" | "partly" | "overcast" | "rain" | "snow" | "fog" | "thunder";
/** How hard the wind blows, which sets how much the tree outside the window sways. */
export type Wind = "calm" | "breeze" | "windy" | "strong";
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
  | "pajamas"
  | "jersey";

/** The latest game of a team the household follows. */
export interface TeamGame {
  sport: "hockey" | "baseball";
  abbr: string;
  name: string;
  /** When the game started, as an ISO timestamp. */
  start: string;
  final: boolean;
  teamScore: number;
  opponentScore: number;
}

/** The team whose jersey Ziggy wears. */
export type Jersey = Pick<TeamGame, "sport" | "abbr" | "name">;

/**
 * The latest games of the teams of the enabled hockey and baseball widgets,
 * from their config and snapshots. A widget that is disabled, has no team, or
 * whose snapshot is of another team or has no game is left out. Mirrors
 * `FollowedGames` in internal/agent/outfit.go.
 */
export function followedGames(
  hockey: HockeySnapshot | null,
  baseball: BaseballSnapshot | null,
  config: { hockey: Hockey; baseball: Baseball },
): TeamGame[] {
  const games: TeamGame[] = [];
  const h = config.hockey;
  if (h.enabled && h.teamAbbr !== "" && hockey?.teamAbbr === h.teamAbbr && hockey.latestGame) {
    games.push(teamGame("hockey", hockey.teamAbbr, hockey.teamName, hockey.latestGame));
  }
  const b = config.baseball;
  if (b.enabled && b.teamId !== 0 && baseball?.teamId === b.teamId && baseball.latestGame) {
    games.push(teamGame("baseball", baseball.teamAbbr, baseball.teamName, baseball.latestGame));
  }
  return games;
}

function teamGame(
  sport: TeamGame["sport"],
  abbr: string,
  name: string,
  game: HockeyGame | BaseballGame,
): TeamGame {
  return {
    sport,
    abbr,
    name,
    start: game.gameTime,
    final: game.isFinal,
    teamScore: game.teamScore,
    opponentScore: game.opponentScore,
  };
}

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
  /** The latest games of the followed teams; a win yesterday puts Ziggy in a jersey. */
  teamGames?: TeamGame[];
  /** Where the weather is for; without it the weather station's solar reading is not used. */
  location?: { latitude: number; longitude: number };
}

export interface Scene {
  pose: Pose;
  outfit: OutfitId;
  /** The team whose jersey he wears when `outfit` is `jersey`. */
  jersey?: Jersey;
  sky: Sky;
  conditions: Conditions;
  wind: Wind;
  /** The tree outside the window has leaves; it is bare from December to February. */
  leaves: boolean;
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

/** The outfit of the first holiday from today to `ahead` days after it. */
function holidayOutfitFor(now: Date, ahead: number): OutfitId | undefined {
  for (let i = 0; i <= ahead; i++) {
    const day = new Date(now.getFullYear(), now.getMonth(), now.getDate() + i);
    const outfit = holidayOutfits(day.getFullYear()).get(localDate(day));
    if (outfit) return outfit;
  }
  return undefined;
}

/**
 * The team whose win yesterday (by the local calendar) puts Ziggy in its
 * jersey: a final game the team won that started the day before today. When
 * two teams won yesterday, the one whose game started later.
 */
function jerseyTeamFor(now: Date, games: TeamGame[]): TeamGame | undefined {
  const yesterday = localDate(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1));
  let best: TeamGame | undefined;
  for (const g of games) {
    if (!g.final || g.teamScore <= g.opponentScore) continue;
    if (localDate(new Date(g.start)) !== yesterday) continue;
    if (!best || Date.parse(g.start) > Date.parse(best.start)) best = g;
  }
  return best;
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

/** Biscuit's schedule is cut into slots of this many minutes. */
const BISCUIT_SLOT_MINUTES = 5;

// The hash of a date and slot picks one entry of the table for the slot, so
// each state's share is its count out of 20.
const BISCUIT_BY_NIGHT: Biscuit[] = [
  ...Array<Biscuit>(12).fill("wheel"),
  "eat",
  "eat",
  "drink",
  "drink",
  "groom",
  "groom",
  "dig",
  "dig",
];
const BISCUIT_BY_DAY: Biscuit[] = [
  ...Array<Biscuit>(13).fill("nap"),
  "wheel",
  "eat",
  "drink",
  "groom",
  "peek",
  "dig",
  "dig",
];

// Biscuit is nocturnal: in quiet hours she is mostly on her wheel, by day she
// mostly naps, and in between she eats, drinks, grooms, digs and, by day,
// peeks out. One state per five-minute slot, picked by a hash of the date and
// slot so every display and the server (internal/agent/biscuit.go) agree; by
// day her run at the start of each quarter hour overrides it.
function biscuitFor(today: string, minute: number, quiet: boolean): Biscuit {
  if (!quiet && minute % 15 < DAY_RUN_MINUTES) return "wheel";
  const table = quiet ? BISCUIT_BY_NIGHT : BISCUIT_BY_DAY;
  return table[fnv1a(`${today}~${Math.floor(minute / BISCUIT_SLOT_MINUTES)}`) % table.length];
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

/** Above this temperature, in the snapshot's units, precipitation falls as rain. */
const FREEZING = { metric: 0, imperial: 32 };

// The station's rain gauge decides whether it is raining now. Falling rain is
// rain above freezing (Open-Meteo's thunder is kept, since it draws rain too)
// and snow at or below it; a dry gauge turns Open-Meteo's rain into overcast.
// The gauge does not register snow, fog or lightning, so with no rain on it
// those stay as Open-Meteo reports them.
function conditionsAfterGauge(reported: Conditions, weather: WeatherSnapshot): Conditions {
  const station = weather.station;
  if (!station?.hasRain) return reported;
  if (station.rainRate > 0) {
    const freezing = FREEZING[weather.units === "imperial" ? "imperial" : "metric"];
    if (weather.current.temperatureC <= freezing) return "snow";
    return reported === "thunder" ? "thunder" : "rain";
  }
  return reported === "rain" ? "overcast" : reported;
}

/** The station's solar reading counts only with the sun at least this high, in degrees. */
const MIN_SUN_ELEVATION = 10;
/** The solar reading, as a share of the clear-sky value, from which the sky is clear. */
const CLEAR_SKY_RATIO = 0.7;
/** The same, from which the sky is partly cloudy; below it the sky is overcast. */
const PARTLY_CLOUDY_RATIO = 0.35;

// By day, with the sun high enough, the station's solar reading says how much
// cloud there is: it is compared with what a clear sky would give at the
// sun's height. Other conditions (rain, snow, fog, thunder) are not touched.
function conditionsAfterSolar(
  reported: Conditions,
  sky: Sky,
  now: Date,
  weather: WeatherSnapshot,
  location: SceneInput["location"],
): Conditions {
  const station = weather.station;
  if (!station?.hasSolar || !location || sky !== "day") return reported;
  if (reported !== "none" && reported !== "partly" && reported !== "overcast") return reported;
  const elevation = solarElevation(now, location.latitude, location.longitude);
  if (elevation < MIN_SUN_ELEVATION) return reported;
  const clear = clearSkyIrradiance(elevation);
  if (station.solarWM2 >= CLEAR_SKY_RATIO * clear) return "none";
  return station.solarWM2 >= PARTLY_CLOUDY_RATIO * clear ? "partly" : "overcast";
}

/** The wind speeds, in km/h, from which the wind is a breeze, windy and strong. */
const BREEZE_KMH = 10;
const WINDY_KMH = 30;
const STRONG_KMH = 50;
const KMH_PER_MPH = 1.609344;

// The faster of the wind and, with a station, its gust.
function windFor(weather: WeatherSnapshot | null): Wind {
  if (!weather) return "calm";
  const speed = Math.max(weather.current.windSpeed, weather.station?.windGust ?? 0);
  const kmh = weather.units === "imperial" ? speed * KMH_PER_MPH : speed;
  if (kmh >= STRONG_KMH) return "strong";
  if (kmh >= WINDY_KMH) return "windy";
  return kmh >= BREEZE_KMH ? "breeze" : "calm";
}

/** How Ziggy's room is lit: whether it is dark, and whether his lamp is on. */
export interface RoomLight {
  dark: boolean;
  lamp: boolean;
}

/**
 * The room light and the lamp. Asleep in bed, the room is dark and the lamp
 * off, whatever the kitchen lights are. Up at night (woken, or on his way
 * back to bed) the room is dark and the lamp on, whatever the kitchen lights
 * are. Otherwise the room is dark when the kitchen lights are off, and then
 * the lamp is on; with the lights on or not configured the room is lit and
 * the lamp off. Mirrors the sentence in `situation` (internal/agent).
 */
export function roomLightFor(scene: Pick<Scene, "activity">, inBed: boolean, kitchenDark: boolean): RoomLight {
  if (inBed) return { dark: true, lamp: false };
  const dark = kitchenDark || scene.activity === null;
  return { dark, lamp: dark };
}

/** The months (from 0 for January) the tree outside the window is bare. */
const BARE_MONTHS = [11, 0, 1];

export function sceneFor({
  now,
  weather,
  agentState,
  tool,
  awaitingReply = false,
  quietStart,
  quietEnd,
  invented = [],
  teamGames = [],
  location,
}: SceneInput): Scene {
  const today = localDate(now);
  const minute = now.getHours() * 60 + now.getMinutes();
  const quiet = inQuietHours(minute, minutesOf(quietStart), minutesOf(quietEnd));
  const activity = activityFor(today, minute, quiet, invented);
  const holiday = holidayOutfitFor(now, 0);
  const jersey = quiet || holiday ? undefined : jerseyTeamFor(now, teamGames);
  const outfit: OutfitId = quiet
    ? "pajamas"
    : (holiday ?? (jersey ? "jersey" : (holidayOutfitFor(now, HOLIDAY_LEAD_DAYS) ?? seasonOutfit(now.getMonth()))));
  const sky = skyFor(minute, today, weather);
  const conditions = weather
    ? conditionsAfterSolar(
        conditionsAfterGauge(conditionsFor(weather.current.weatherCode), weather),
        sky,
        now,
        weather,
        location,
      )
    : "none";
  return {
    pose: poseFor(agentState, tool, awaitingReply, activity),
    outfit,
    jersey: outfit === "jersey" && jersey ? { sport: jersey.sport, abbr: jersey.abbr, name: jersey.name } : undefined,
    sky,
    conditions,
    wind: windFor(weather),
    leaves: !BARE_MONTHS.includes(now.getMonth()),
    biscuit: biscuitFor(today, minute, quiet),
    activity,
  };
}
