export interface Calendar {
  id: string;
  name: string;
  color: string;
  url: string;
}

export interface Weather {
  enabled: boolean;
  latitude: number;
  longitude: number;
  units: "metric" | "imperial";
  timezone: string;
  location: string;
  ecowittUrl: string;
}

export interface Tide {
  enabled: boolean;
  stationCode: string;
  units: "metric" | "imperial";
  location: string;
}

export interface TideStation {
  code: string;
  name: string;
}

export interface GeoResult {
  name: string;
  admin1?: string;
  country?: string;
  timezone?: string;
  latitude: number;
  longitude: number;
}

export type ThemePalette = "default" | "ocean" | "sunset" | "forest";
export type ThemeMode = "light" | "dark" | "auto";

export interface Display {
  defaultView: "day" | "week" | "month";
  calendarRefreshSeconds: number;
  weatherRefreshSeconds: number;
  tideRefreshSeconds: number;
  baseballRefreshSeconds: number;
  hockeyRefreshSeconds: number;
  poolRefreshSeconds: number;
  hotTubRefreshSeconds: number;
  theme: ThemePalette;
  mode: ThemeMode;
  calendarEnabled: boolean;
  clockEnabled: boolean;
}

export interface SnowDay {
  enabled: boolean;
  url: string;
}

export interface Baseball {
  enabled: boolean;
  teamId: number;
  teamName: string;
  teamAbbr: string;
}

export interface BaseballTeam {
  id: number;
  name: string;
  teamName: string;
  abbreviation: string;
  locationName: string;
}

export interface Hockey {
  enabled: boolean;
  teamAbbr: string;
  teamName: string;
}

export interface HockeyTeam {
  abbrev: string;
  name: string;
  placeName: string;
  commonName: string;
}

export interface Pool {
  enabled: boolean;
  deviceUrl: string;
}

export interface HotTub {
  enabled: boolean;
  host: string;
}

export type AgentEffort =
  | "none"
  | "minimal"
  | "low"
  | "medium"
  | "high"
  | "xhigh"
  | "max";

/** Who the assistant is: Ziggy, the pixel housemate, or Vikram from the call centre. */
export type AgentPersona = "ziggy" | "callcentre";

export interface Agent {
  enabled: boolean;
  model: string;
  /** The model that invents Ziggy's new hobbies. */
  hobbyModel: string;
  effort: AgentEffort;
  persona: AgentPersona;
  /** ElevenLabs voice ids by persona; "" leaves the pipeline's voice as it is. */
  personaVoices: Record<AgentPersona, string>;
  /** Id of the Home Assistant Assist pipeline whose voice follows the persona; "" for none. */
  voicePipeline: string;
  textInputEnabled: boolean;
  quietStart: string;
  quietEnd: string;
  /** How long the display waits before talking on a spoken turn. */
  voiceDelayMs: number;
  /** Ids of the Apple Reminders lists Ziggy may read and change. */
  reminderLists: string[];
  /** Entity ids of the Home Assistant lights whose state lights Ziggy's room. */
  roomLights: string[];
  /** Entity id of the Home Assistant voice device that says when a timer ends; "" for none. */
  announceDevice: string;
}

/** A Home Assistant Assist pipeline, with the text-to-speech voice it speaks in now. */
export interface VoicePipeline {
  id: string;
  name: string;
  voice: string;
}

/** A Home Assistant voice device (assist_satellite) that can announce timers. */
export interface Satellite {
  entityId: string;
  name: string;
}

/** A timer Ziggy set; a reminder is a timer with a message. */
export interface Timer {
  id: string;
  label?: string;
  message?: string;
  /** When it ends. */
  due: string;
  created: string;
  /** When it ended; absent while it runs. */
  ended?: string;
}

/** Every timer, with the server's time when the list was sent. */
export interface Timers {
  now: string;
  timers: Timer[];
}

/** Ziggy's room as the display draws it: dark when the kitchen lights are off. */
export interface Room {
  dark: boolean;
}

/** A Home Assistant light or switch that can light Ziggy's room. */
export interface RoomLight {
  entityId: string;
  name: string;
  area: string;
}

export interface Config {
  calendars: Calendar[];
  weather: Weather;
  tide: Tide;
  snowDay: SnowDay;
  baseball: Baseball;
  hockey: Hockey;
  pool: Pool;
  hotTub: HotTub;
  agent: Agent;
  display: Display;
  // The display's serialized dockview layout; absent means "use the default".
  layout?: unknown;
}

export interface CalendarEvent {
  id: string;
  calendarId: string;
  calendarName: string;
  calendarColor: string;
  title: string;
  start: string;
  end: string;
  allDay: boolean;
  location?: string;
  description?: string;
}

export interface WeatherCurrent {
  time: string;
  temperatureC: number;
  apparentC: number;
  humidity: number;
  windSpeed: number;
  weatherCode: number;
  isDay: boolean;
  precipitation: number;
}

export interface WeatherDaily {
  date: string;
  maxC: number;
  minC: number;
  weatherCode: number;
  sunrise: string;
  sunset: string;
  precipMM: number;
  windSpeedMax: number;
}

export interface WeatherStation {
  updatedAt: string;
  hasOutdoor: boolean;
  hasIndoor: boolean;
  indoorTempC: number;
  indoorHumidity: number;
  pressureHPa: number;
  windGust: number;
  windDirection: number;
  hasSolar: boolean;
  solarWM2: number;
  hasRain: boolean;
  rainRate: number;
  rainEvent: number;
  rainDaily: number;
  rainWeekly: number;
  rainMonthly: number;
  rainYearly: number;
}

export interface WeatherSnapshot {
  updatedAt: string;
  units: string;
  timezone: string;
  current: WeatherCurrent;
  daily: WeatherDaily[];
  station?: WeatherStation | null;
}

export interface TideEvent {
  time: string;
  type: "high" | "low";
  heightMeters: number;
}

export interface TideSnapshot {
  updatedAt: string;
  units: string;
  currentMeters: number;
  events: TideEvent[];
}

export interface SnowDaySnapshot {
  updatedAt: string;
  url: string;
  location: string;
  regionName: string;
  morningTime: string;
  probability: number;
  score: number;
  category: string;
}

export interface BaseballGame {
  gameTime: string;
  opponent: string;
  opponentAbbr: string;
  homeAway: "home" | "away";
  venue?: string;
  status: string;
  isFinal: boolean;
  isLive?: boolean;
  teamScore: number;
  opponentScore: number;
  gameType: string;
  inning?: number;
  inningHalf?: "top" | "bottom" | "middle" | "end" | "";
  outs?: number;
}

export interface BaseballSnapshot {
  updatedAt: string;
  teamId: number;
  teamName: string;
  teamAbbr: string;
  liveGame: BaseballGame | null;
  latestGame: BaseballGame | null;
  nextGame: BaseballGame | null;
}

export interface HockeyGame {
  gameTime: string;
  opponent: string;
  opponentAbbr: string;
  homeAway: "home" | "away";
  venue?: string;
  status: string;
  isFinal: boolean;
  isLive?: boolean;
  teamScore: number;
  opponentScore: number;
  gameType: number;
  period?: number;
  periodType?: "REG" | "OT" | "SO" | string;
  clock?: string;
  inIntermission?: boolean;
}

export interface HockeySnapshot {
  updatedAt: string;
  teamAbbr: string;
  teamName: string;
  liveGame: HockeyGame | null;
  latestGame: HockeyGame | null;
  nextGame: HockeyGame | null;
}

export interface PoolSnapshot {
  updatedAt: string;
  temperatureC: number;
  targetC: number;
  minTargetC: number;
  maxTargetC: number;
  heating: boolean;
}

export interface HotTubSnapshot {
  updatedAt: string;
  temperatureF: number;
  targetF: number;
  minTargetF: number;
  maxTargetF: number;
  heating: boolean;
}

export type AgentState = "idle" | "thinking" | "talking" | "error";

export interface AgentSnapshot {
  state: AgentState;
  heard: string;
  reply: string;
  /** The tool being run while thinking, if any. */
  tool?: string;
  /** The turn came from a voice device that also speaks the reply. */
  spoken?: boolean;
  at: string;
  ready: boolean;
  calendarWritable: boolean;
}

/** Something Ziggy remembers about the household. */
export interface Memory {
  id: string;
  text: string;
  created: string;
  updated: string;
}

/** A voice Ziggy has learned to recognise; `name` is "" until someone names it. */
export interface Voice {
  id: string;
  name: string;
  heard: number;
  firstHeard: string;
  lastHeard: string;
  clips: string[];
  /** Ids of the configured calendars that are this person's; only a named voice has any. */
  calendars: string[];
}

/** A list in the Mac's Apple Reminders. */
export interface ReminderList {
  id: string;
  title: string;
}

export interface AgentAuth {
  using: "chatgpt" | "apiKey" | "none";
  chatgpt: { signedIn: boolean; email: string };
  apiKey: { set: boolean; fromEnv: boolean };
  google: { set: boolean; fromEnv: boolean; serviceAccountEmail: string };
  homeAssistant: { set: boolean; fromEnv: boolean; url: string };
  reminders: { set: boolean; fromEnv: boolean; url: string };
  /** Present only after a sign-out OpenAI didn't confirm. */
  warning?: string;
}

/**
 * A hobby Ziggy invented and drew himself. Each frame is 10 rows of 12 chars:
 * "." transparent, "k" the room's ink, or a key of `palette` ("1".."6").
 */
export interface InventedHobby {
  id: string;
  name: string;
  /** Completes "Ziggy is ...", e.g. "juggling three beanbags". */
  doing: string;
  posture: "stand" | "sit";
  spot: "rug" | "window" | "middle";
  palette: Record<string, string>;
  frames: string[][];
  created: string;
}

/** One night's diary entry: what Ziggy wrote about a day, and the line that goes on with Biscuit's story. */
export interface DiaryEntry {
  /** The local date the entry is about, as YYYY-MM-DD. */
  date: string;
  text: string;
  biscuit: string;
  /** When it was written. */
  written: string;
}

/** Something Ziggy has put up on the wall display to read. */
export interface ScreenCard {
  title: string;
  markdown: string;
  /** URL of the page the card came from. */
  source?: string;
  at: string;
}

export type WSFrame =
  | {
      type: "snapshot";
      config: Config;
      events: CalendarEvent[];
      weather: WeatherSnapshot | null;
      snowday: SnowDaySnapshot | null;
      tide: TideSnapshot | null;
      baseball: BaseballSnapshot | null;
      hockey: HockeySnapshot | null;
      pool: PoolSnapshot | null;
      hottub: HotTubSnapshot | null;
      agent: AgentSnapshot | null;
      screen?: ScreenCard;
      hobbies?: InventedHobby[];
      room?: Room;
      timers?: Timers;
    }
  | { type: "calendar"; events: CalendarEvent[] }
  | { type: "weather"; weather: WeatherSnapshot | null }
  | { type: "snowday"; snowday: SnowDaySnapshot | null }
  | { type: "tide"; tide: TideSnapshot | null }
  | { type: "baseball"; baseball: BaseballSnapshot | null }
  | { type: "hockey"; hockey: HockeySnapshot | null }
  | { type: "pool"; pool: PoolSnapshot | null }
  | { type: "hottub"; hottub: HotTubSnapshot | null }
  | { type: "agent"; agent: AgentSnapshot | null }
  | { type: "screen"; screen?: ScreenCard }
  | { type: "hobbies"; hobbies?: InventedHobby[] }
  | { type: "room"; room?: Room }
  | { type: "timers"; timers?: Timers }
  | { type: "config"; config: Config };
