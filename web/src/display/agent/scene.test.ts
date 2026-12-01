import { describe, expect, test } from "vitest";
import { followedGames, roomLightFor, sceneFor, type SceneInput } from "./scene";
import { clearSkyIrradiance, solarElevation } from "./sun";
import type { BaseballSnapshot, HockeySnapshot, WeatherSnapshot, WeatherStation } from "../../types";
import outfitFixture from "./outfits.fixture.json";
import hobbyFixture from "./hobbies.fixture.json";
import biscuitFixture from "./biscuit.fixture.json";

// The outfit fixture's times are in this zone, so a game's UTC date can differ
// from its local one.
(globalThis as unknown as { process: { env: Record<string, string> } }).process.env.TZ = "America/Halifax";

function at(y: number, mo: number, d: number, h = 12, mi = 0): Date {
  return new Date(y, mo - 1, d, h, mi);
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

function localDate(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function weatherFor(
  now: Date,
  {
    code = 0,
    dailyCode = 0,
    sunrise = "07:00",
    sunset = "19:00",
  }: { code?: number; dailyCode?: number; sunrise?: string; sunset?: string } = {},
): WeatherSnapshot {
  const date = localDate(now);
  const yesterday = localDate(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1));
  return {
    updatedAt: now.toISOString(),
    units: "metric",
    timezone: "America/Halifax",
    current: {
      time: `${date}T12:00`,
      temperatureC: 10,
      apparentC: 9,
      humidity: 50,
      windSpeed: 5,
      weatherCode: code,
      isDay: true,
      precipitation: 0,
    },
    daily: [
      { date: yesterday, maxC: 10, minC: 0, weatherCode: 0, sunrise: `${yesterday}T05:00`, sunset: `${yesterday}T22:00`, precipMM: 0, windSpeedMax: 5 },
      { date, maxC: 10, minC: 0, weatherCode: dailyCode, sunrise: `${date}T${sunrise}`, sunset: `${date}T${sunset}`, precipMM: 0, windSpeedMax: 5 },
    ],
  };
}

function input(overrides: Partial<SceneInput> = {}): SceneInput {
  return {
    now: at(2026, 7, 15),
    weather: null,
    agentState: "idle",
    quietStart: "22:00",
    quietEnd: "07:00",
    ...overrides,
  };
}

// Shared with the server (internal/agent/outfit_test.go) so the outfit Ziggy
// describes always matches the one drawn here.
interface FixtureGame {
  sport: "hockey" | "baseball";
  abbr: string;
  name: string;
  start: string;
  final: boolean;
  teamScore: number;
  opponentScore: number;
  enabled?: boolean;
}
const outfitCases: {
  name: string;
  at: string;
  quietStart?: string;
  quietEnd?: string;
  games?: FixtureGame[];
  outfit: string;
  team?: string;
}[] = outfitFixture as never;

// The followed teams as the display has them: the widgets' config and snapshots.
function followedBy(games: FixtureGame[] = []) {
  const config = {
    hockey: { enabled: false, teamAbbr: "", teamName: "" },
    baseball: { enabled: false, teamId: 0, teamName: "", teamAbbr: "" },
  };
  let hockey: HockeySnapshot | null = null;
  let baseball: BaseballSnapshot | null = null;
  for (const g of games) {
    const enabled = g.enabled ?? true;
    const latest = {
      gameTime: g.start,
      opponent: "Opponents",
      opponentAbbr: "OPP",
      homeAway: "home" as const,
      status: "FINAL",
      isFinal: g.final,
      teamScore: g.teamScore,
      opponentScore: g.opponentScore,
    };
    if (g.sport === "hockey") {
      config.hockey = { enabled, teamAbbr: g.abbr, teamName: g.name };
      hockey = {
        updatedAt: g.start,
        teamAbbr: g.abbr,
        teamName: g.name,
        liveGame: null,
        nextGame: null,
        latestGame: { ...latest, gameType: 2 },
      };
    } else {
      config.baseball = { enabled, teamId: 141, teamName: g.name, teamAbbr: g.abbr };
      baseball = {
        updatedAt: g.start,
        teamId: 141,
        teamAbbr: g.abbr,
        teamName: g.name,
        liveGame: null,
        nextGame: null,
        latestGame: { ...latest, gameType: "R" },
      };
    }
  }
  return followedGames(hockey, baseball, config);
}

describe("sceneFor outfit", () => {
  test.each(outfitCases.map((c) => [c.name, c] as const))("%s", (_name, c) => {
    const [date, time] = c.at.split("T");
    const [y, mo, d] = date.split("-").map(Number);
    const [h, mi] = time.split(":").map(Number);
    const quiet = c.quietStart ? { quietStart: c.quietStart, quietEnd: c.quietEnd } : {};
    const scene = sceneFor(input({ now: at(y, mo, d, h, mi), teamGames: followedBy(c.games), ...quiet }));
    expect(scene.outfit).toBe(c.outfit);
    if (c.outfit === "jersey") expect(`${scene.jersey?.sport}/${scene.jersey?.abbr}`).toBe(c.team);
    else expect(scene.jersey).toBeUndefined();
  });
});

describe("no jersey without a usable followed team game", () => {
  const now = at(2026, 3, 20);
  const yesterday = at(2026, 3, 19).toISOString();
  const game = {
    gameTime: yesterday,
    opponent: "Opponents",
    opponentAbbr: "OPP",
    homeAway: "home" as const,
    status: "FINAL",
    isFinal: true,
    teamScore: 4,
    opponentScore: 2,
  };
  const config = {
    hockey: { enabled: true, teamAbbr: "TOR", teamName: "Toronto Maple Leafs" },
    baseball: { enabled: true, teamId: 141, teamName: "Toronto Blue Jays", teamAbbr: "TOR" },
  };
  const hockey = (over: Partial<HockeySnapshot> = {}): HockeySnapshot => ({
    updatedAt: yesterday,
    teamAbbr: "TOR",
    teamName: "Toronto Maple Leafs",
    liveGame: null,
    nextGame: null,
    latestGame: { ...game, gameType: 2 },
    ...over,
  });
  const baseball = (over: Partial<BaseballSnapshot> = {}): BaseballSnapshot => ({
    updatedAt: yesterday,
    teamId: 141,
    teamAbbr: "TOR",
    teamName: "Toronto Blue Jays",
    liveGame: null,
    nextGame: null,
    latestGame: { ...game, gameType: "R" },
    ...over,
  });

  test("control: yesterday's wins give a jersey", () => {
    const scene = sceneFor(input({ now, teamGames: followedGames(hockey(), baseball(), config) }));
    expect(scene.outfit).toBe("jersey");
  });

  test.each([
    ["a snapshot with no latest game", config, hockey({ latestGame: null }), baseball({ latestGame: null })],
    ["a snapshot of another team", config, hockey({ teamAbbr: "MTL" }), baseball({ teamId: 110 })],
    [
      "an enabled widget with no team",
      {
        hockey: { ...config.hockey, teamAbbr: "" },
        baseball: { ...config.baseball, teamId: 0 },
      },
      hockey({ teamAbbr: "" }),
      baseball({ teamId: 0 }),
    ],
    ["no snapshot", config, null, null],
  ])("%s", (_name, cfg, h, b) => {
    const games = followedGames(h, b, cfg);
    expect(games).toEqual([]);
    const scene = sceneFor(input({ now, teamGames: games }));
    expect(scene.outfit).toBe("spring");
    expect(scene.jersey).toBeUndefined();
  });
});

describe("sceneFor pose", () => {
  test.each([
    ["idle while pottering about", "idle", at(2026, 7, 15, 8, 6), "idle"],
    ["idle at 23:30 sleeps (quiet hours wrap midnight)", "idle", at(2026, 7, 15, 23, 30), "sleep"],
    ["idle at 03:00 sleeps", "idle", at(2026, 7, 15, 3), "sleep"],
    ["idle at 07:00 is awake (quiet end is exclusive)", "idle", at(2026, 7, 15, 7), "music"],
    ["idle at 22:00 sleeps (quiet start is inclusive)", "idle", at(2026, 7, 15, 22), "sleep"],
    ["thinking at noon", "thinking", at(2026, 7, 15, 12), "think"],
    ["talking at noon", "talking", at(2026, 7, 15, 12), "talk"],
    ["error at noon", "error", at(2026, 7, 15, 12), "confused"],
    ["error during quiet hours", "error", at(2026, 7, 15, 23, 30), "confused"],
  ] as const)("%s", (_name, agentState, now, pose) => {
    expect(sceneFor(input({ agentState, now })).pose).toBe(pose);
  });

  test.each([
    ["checking the weather looks out the window", "get_weather", at(2026, 7, 15, 12), "lookout"],
    ["checking the weather at night still looks out the window", "get_weather", at(2026, 7, 15, 23, 30), "lookout"],
    ["running another tool keeps thinking", "get_scores", at(2026, 7, 15, 12), "think"],
  ] as const)("%s", (_name, tool, now, pose) => {
    expect(sceneFor(input({ agentState: "thinking", tool, now })).pose).toBe(pose);
  });

  test("waiting for an answer keeps the assistant up during quiet hours", () => {
    expect(sceneFor(input({ agentState: "idle", awaitingReply: true, now: at(2026, 7, 15, 23, 30) })).pose).toBe("listen");
  });

  test("waiting for an answer gives way to a new turn", () => {
    expect(sceneFor(input({ agentState: "thinking", awaitingReply: true })).pose).toBe("think");
  });

  test("a weather tool reported with a finished turn does not look out the window", () => {
    expect(sceneFor(input({ agentState: "talking", tool: "get_weather" })).pose).toBe("talk");
  });

  test("quiet hours that do not wrap midnight", () => {
    const base = { quietStart: "13:00", quietEnd: "15:00" };
    expect(sceneFor(input({ ...base, now: at(2026, 7, 15, 14) })).pose).toBe("sleep");
    expect(sceneFor(input({ ...base, now: at(2026, 7, 15, 12) })).pose).not.toBe("sleep");
    expect(sceneFor(input({ ...base, now: at(2026, 7, 15, 23, 30) })).pose).not.toBe("sleep");
  });
});

// Shared with the server (internal/agent/hobby_test.go) so what Ziggy says he
// was doing is what he was shown doing here.
const hobbyCases: { at: string; quietStart?: string; quietEnd?: string; invented?: string[]; activity: string | null }[] =
  hobbyFixture;

function parseAt(s: string): Date {
  const [date, time] = s.split("T");
  const [y, mo, d] = date.split("-").map(Number);
  const [h, mi] = time.split(":").map(Number);
  return at(y, mo, d, h, mi);
}

/** Every minute Ziggy is up on a day with the default quiet hours. */
function awakeMinutes(y: number, mo: number, d: number): Date[] {
  return Array.from({ length: 15 * 60 }, (_, i) => at(y, mo, d, 7, i));
}

const HOBBIES = ["read", "game", "paint", "music"];

describe("sceneFor activity", () => {
  test.each(hobbyCases.map((c) => [`${c.at} ${c.quietStart ?? ""}`, c] as const))("%s", (_name, c) => {
    const quiet = c.quietStart ? { quietStart: c.quietStart, quietEnd: c.quietEnd } : {};
    const scene = sceneFor(input({ now: parseAt(c.at), invented: c.invented, ...quiet }));
    expect(scene.activity).toBe(c.activity);
    if (c.activity !== null) {
      const drawn = [...HOBBIES, "cheer"].includes(c.activity);
      expect(scene.pose).toBe(c.activity === "wander" ? "idle" : drawn ? c.activity : "invented");
    }
  });

  test("Ziggy spends most of the day on his hobbies, and gets to every one of them", () => {
    for (const [y, mo, d] of [[2026, 7, 15], [2026, 11, 29], [2027, 1, 1], [2027, 6, 3]] as const) {
      const done = awakeMinutes(y, mo, d).map((now) => sceneFor(input({ now })).activity);
      const busy = done.filter((a) => a !== null && HOBBIES.includes(a)).length;
      expect(busy / done.length).toBeGreaterThan(0.6);
      for (const a of [...HOBBIES, "wander", "cheer"]) expect(done).toContain(a);
    }
  });

  test("Ziggy does each hobby for a quarter hour and never twice in a row", () => {
    const quarters = awakeMinutes(2026, 7, 15)
      .filter((now) => now.getMinutes() % 15 === 7)
      .map((now) => sceneFor(input({ now })).activity);
    quarters.forEach((a, i) => {
      if (i > 0 && a !== null && HOBBIES.includes(a)) expect(a).not.toBe(quarters[i - 1]);
    });
    for (const now of awakeMinutes(2026, 7, 15)) {
      const a = sceneFor(input({ now })).activity;
      const quarterStart = new Date(now.getFullYear(), now.getMonth(), now.getDate(), now.getHours(), now.getMinutes() - (now.getMinutes() % 15));
      if (a !== null && HOBBIES.includes(a)) expect(sceneFor(input({ now: quarterStart })).activity).toBe(a);
    }
  });

  test("Ziggy cheers Biscuit on only while she's running on her wheel", () => {
    for (const now of awakeMinutes(2026, 7, 15)) {
      const scene = sceneFor(input({ now }));
      if (scene.activity === "cheer") expect(scene.biscuit).toBe("wheel");
    }
  });

  test("invented hobbies join the drawn ones in the rotation", () => {
    const invented = ["i1", "i2"];
    const done = awakeMinutes(2026, 7, 15).map((now) => sceneFor(input({ now, invented })).activity);
    for (const a of [...HOBBIES, ...invented]) expect(done).toContain(a);
  });

  test("a turn interrupts a hobby, which is still under way afterwards", () => {
    const reading = at(2026, 7, 15, 9, 3);
    for (const [agentState, pose] of [["thinking", "think"], ["talking", "talk"], ["error", "confused"]] as const) {
      const scene = sceneFor(input({ now: reading, agentState }));
      expect(scene.pose).toBe(pose);
      expect(scene.activity).toBe("read");
    }
    expect(sceneFor(input({ now: reading, awaitingReply: true })).pose).toBe("listen");
  });
});

describe("sceneFor Biscuit", () => {
  test.each([
    ["runs on her wheel all night", at(2026, 7, 15, 23, 30), "wheel"],
    ["takes a short run at the top of the hour", at(2026, 7, 15, 12, 0), "wheel"],
    ["still on that run a minute later", at(2026, 7, 15, 12, 1), "wheel"],
    ["runs again each quarter hour", at(2026, 7, 15, 14, 45), "wheel"],
  ] as const)("%s", (_name, now, biscuit) => {
    expect(sceneFor(input({ now })).biscuit).toBe(biscuit);
  });

  // The server computes the same schedule (internal/agent/biscuit.go) and is
  // checked against the same table.
  test.each(biscuitFixture)("$name: at $at she is $biscuit", ({ at: when, quietStart, quietEnd, biscuit }) => {
    const [date, time] = when.split("T");
    const [y, mo, d] = date.split("-").map(Number);
    const [h, mi] = time.split(":").map(Number);
    const scene = sceneFor(
      input({ now: at(y, mo, d, h, mi), quietStart: quietStart ?? "22:00", quietEnd: quietEnd ?? "07:00" }),
    );
    expect(scene.biscuit).toBe(biscuit);
  });

  test("the fixture covers every state", () => {
    expect(new Set(biscuitFixture.map((row) => row.biscuit))).toEqual(
      new Set(["nap", "wheel", "eat", "drink", "groom", "peek", "dig"]),
    );
  });

  function share(fromMinute: number, toMinute: number) {
    const counts: Record<string, number> = {};
    for (let d = 1; d <= 28; d++) {
      for (let m = fromMinute; m < toMinute; m++) {
        const b = sceneFor(input({ now: at(2026, 3, d, Math.floor(m / 60), m % 60) })).biscuit;
        counts[b] = (counts[b] ?? 0) + 1;
      }
    }
    return counts;
  }

  test("she is mostly on her wheel at night, with short breaks for the rest but never a nap", () => {
    const night = share(0, 7 * 60);
    expect(night.wheel / (28 * 7 * 60)).toBeGreaterThan(0.5);
    expect(night.nap).toBeUndefined();
    for (const state of ["eat", "drink", "groom", "dig"]) expect(night[state]).toBeGreaterThan(0);
  });

  test("she mostly naps by day, with short spells of every other state", () => {
    const day = share(8 * 60, 20 * 60);
    expect(day.nap / (28 * 12 * 60)).toBeGreaterThan(0.5);
    for (const state of ["wheel", "eat", "drink", "groom", "peek", "dig"]) expect(day[state]).toBeGreaterThan(0);
  });
});

describe("sceneFor sky", () => {
  test.each([
    ["well before sunrise", 5, 0, "night"],
    ["30 min before sunrise", 6, 30, "dusk"],
    ["31 min after sunrise", 7, 31, "day"],
    ["midday", 12, 0, "day"],
    ["shortly after sunset", 19, 25, "dusk"],
    ["an hour after sunset", 20, 0, "night"],
  ])("%s", (_name, h, mi, sky) => {
    const now = at(2026, 6, 10, h as number, mi as number);
    expect(sceneFor(input({ now, weather: weatherFor(now) })).sky).toBe(sky);
  });

  test("uses today's sunrise and sunset, not another day's", () => {
    const now = at(2026, 6, 10, 21, 0);
    expect(sceneFor(input({ now, weather: weatherFor(now, { sunset: "19:00" }) })).sky).toBe("night");
  });

  test.each([
    [6, 59, "night"],
    [7, 0, "day"],
    [18, 59, "day"],
    [19, 0, "night"],
  ])("without weather, %i:%i (h:m) is %s", (h, mi, sky) => {
    expect(sceneFor(input({ now: at(2026, 6, 10, h as number, mi as number), weather: null })).sky).toBe(sky);
  });
});

describe("sceneFor sky fallback", () => {
  test.each([
    [12, 0, "day"],
    [20, 0, "night"],
  ])("weather without an entry for today falls back to the clock: %i:%i is %s", (h, mi, sky) => {
    const now = at(2026, 6, 10, h as number, mi as number);
    const weather = weatherFor(now);
    weather.daily = weather.daily.filter((d) => d.date !== "2026-06-10");
    expect(sceneFor(input({ now, weather })).sky).toBe(sky);
  });
});

describe("sceneFor conditions", () => {
  test.each([
    [0, "none"],
    [1, "none"],
    [2, "partly"],
    [3, "overcast"],
    [4, "none"],
    [44, "none"],
    [45, "fog"],
    [48, "fog"],
    [49, "none"],
    [50, "none"],
    [51, "rain"],
    [56, "rain"],
    [57, "rain"],
    [66, "rain"],
    [67, "rain"],
    [68, "none"],
    [70, "none"],
    [71, "snow"],
    [77, "snow"],
    [78, "none"],
    [79, "none"],
    [80, "rain"],
    [82, "rain"],
    [83, "none"],
    [84, "none"],
    [85, "snow"],
    [86, "snow"],
    [87, "none"],
    [94, "none"],
    [95, "thunder"],
    [99, "thunder"],
  ])("current WMO code %i is %s, regardless of today's forecast code", (code, conditions) => {
    const now = at(2026, 6, 10);
    const dailyCode = conditions === "snow" ? 61 : 73;
    expect(sceneFor(input({ now, weather: weatherFor(now, { code, dailyCode }) })).conditions).toBe(conditions);
  });

  test("no weather means a clear window", () => {
    expect(sceneFor(input({ weather: null })).conditions).toBe("none");
  });
});

const HALIFAX = { latitude: 44.65, longitude: -63.57 };

function station(overrides: Partial<WeatherStation> = {}): WeatherStation {
  return {
    updatedAt: "2026-07-15T12:00:00Z",
    hasOutdoor: true,
    hasIndoor: false,
    indoorTempC: 0,
    indoorHumidity: 0,
    pressureHPa: 1013,
    windGust: 0,
    windDirection: 0,
    hasSolar: false,
    solarWM2: 0,
    hasRain: false,
    rainRate: 0,
    rainEvent: 0,
    rainDaily: 0,
    rainWeekly: 0,
    rainMonthly: 0,
    rainYearly: 0,
    ...overrides,
  };
}

function withCurrent(weather: WeatherSnapshot, current: Partial<WeatherSnapshot["current"]>): WeatherSnapshot {
  return { ...weather, current: { ...weather.current, ...current } };
}

function withStation(weather: WeatherSnapshot, overrides: Partial<WeatherStation>): WeatherSnapshot {
  return { ...weather, station: station(overrides) };
}

describe("sceneFor conditions with a rain gauge", () => {
  const now = at(2026, 7, 15);
  const gauge = (code: number, rainRate: number, temperatureC = 10, units = "metric") =>
    sceneFor(
      input({
        now,
        weather: withStation(
          { ...withCurrent(weatherFor(now, { code }), { temperatureC }), units },
          { hasRain: true, rainRate },
        ),
      }),
    ).conditions;

  test.each([
    ["clear", 0],
    ["partly cloudy", 2],
    ["fog", 45],
    ["snow", 73],
  ])("rain on the gauge above freezing shows rain although Open-Meteo says %s", (_name, code) => {
    expect(gauge(code, 0.4)).toBe("rain");
  });

  test("rain on the gauge keeps Open-Meteo's thunder", () => {
    expect(gauge(95, 0.4)).toBe("thunder");
  });

  test.each([
    ["just above 0 C is rain", 0.1, "rain"],
    ["exactly 0 C is snow", 0, "snow"],
    ["below 0 C is snow", -5, "snow"],
  ])("a falling gauge reading at %s", (_name, temperatureC, conditions) => {
    expect(gauge(0, 0.4, temperatureC)).toBe(conditions);
  });

  test("a falling gauge reading at or below 0 C is snow even when Open-Meteo says thunder", () => {
    expect(gauge(95, 0.4, -5)).toBe("snow");
  });

  test.each([
    ["32.1 F is rain", 32.1, "rain"],
    ["exactly 32 F is snow", 32, "snow"],
    ["31 F is snow", 31, "snow"],
    ["10 F is snow, not rain as 10 C would be", 10, "snow"],
    ["50 F is rain", 50, "rain"],
  ])("in imperial units a falling gauge reading at %s", (_name, temperatureF, conditions) => {
    expect(gauge(0, 0.02, temperatureF, "imperial")).toBe(conditions);
  });

  test.each([
    ["rain", 61],
    ["showers", 80],
  ])("a dry gauge turns Open-Meteo's %s into overcast", (_name, code) => {
    expect(gauge(code, 0)).toBe("overcast");
  });

  test.each([
    ["snow", 73, "snow"],
    ["fog", 45, "fog"],
    ["thunder", 95, "thunder"],
    ["clear", 0, "none"],
    ["partly cloudy", 2, "partly"],
    ["overcast", 3, "overcast"],
  ])("a dry gauge keeps Open-Meteo's %s", (_name, code, conditions) => {
    expect(gauge(code, 0)).toBe(conditions);
  });

  test("a station without a rain gauge leaves the conditions to Open-Meteo", () => {
    const weather = withStation(weatherFor(now, { code: 61 }), { hasRain: false, rainRate: 0 });
    expect(sceneFor(input({ now, weather })).conditions).toBe("rain");
    const falling = withStation(weatherFor(now, { code: 0 }), { hasRain: false, rainRate: 3 });
    expect(sceneFor(input({ now, weather: falling })).conditions).toBe("none");
  });

  test("a snapshot without a station block leaves the conditions to Open-Meteo", () => {
    expect(sceneFor(input({ now, weather: weatherFor(now, { code: 61 }) })).conditions).toBe("rain");
    const none = { ...weatherFor(now, { code: 61 }), station: null };
    expect(sceneFor(input({ now, weather: none })).conditions).toBe("rain");
  });
});

describe("sceneFor daytime sky with a solar sensor", () => {
  const now = at(2026, 7, 15, 12, 0);
  const clear = clearSkyIrradiance(solarElevation(now, HALIFAX.latitude, HALIFAX.longitude));
  const reading = (
    code: number,
    solarWM2: number,
    {
      at: when = now,
      location = HALIFAX as typeof HALIFAX | null,
      hasSolar = true,
      sunrise = "07:00",
      sunset = "19:00",
    } = {},
  ) =>
    sceneFor(
      input({
        now: when,
        location: location ?? undefined,
        weather: withStation(weatherFor(when, { code, sunrise, sunset }), { hasSolar, solarWM2 }),
      }),
    ).conditions;

  test("the expected clear-sky value at this time is a strong sun", () => {
    expect(clear).toBeGreaterThan(900);
  });

  test.each([
    ["a full sun", 1, "none"],
    ["a sun above the clear-sky value", 1.1, "none"],
    ["exactly 70 percent of the clear-sky value", 0.7, "none"],
    ["just under 70 percent", 0.7 - 0.001, "partly"],
    ["half", 0.5, "partly"],
    ["exactly 35 percent", 0.35, "partly"],
    ["just under 35 percent", 0.35 - 0.001, "overcast"],
    ["a dark sky", 0, "overcast"],
  ])("%s decides %s whatever Open-Meteo says", (_name, ratio, conditions) => {
    for (const code of [0, 2, 3]) expect(reading(code, clear * ratio)).toBe(conditions);
  });

  test("a dry gauge's overcast is then judged by the sun", () => {
    const weather = withStation(weatherFor(now, { code: 61 }), {
      hasRain: true,
      rainRate: 0,
      hasSolar: true,
      solarWM2: clear,
    });
    expect(sceneFor(input({ now, location: HALIFAX, weather })).conditions).toBe("none");
  });

  test.each([
    ["rain", 61, "rain"],
    ["snow", 73, "snow"],
    ["fog", 45, "fog"],
    ["thunder", 95, "thunder"],
  ])("a bright sun does not clear Open-Meteo's %s", (_name, code, conditions) => {
    expect(reading(code, clear)).toBe(conditions);
  });

  test("falling rain on the gauge is not cleared by a bright sun", () => {
    const weather = withStation(weatherFor(now, { code: 0 }), {
      hasRain: true,
      rainRate: 1,
      hasSolar: true,
      solarWM2: clear,
    });
    expect(sceneFor(input({ now, location: HALIFAX, weather })).conditions).toBe("rain");
  });

  test("a solar sensor without a reading leaves the conditions to Open-Meteo", () => {
    expect(reading(3, clear, { hasSolar: false })).toBe("overcast");
    expect(reading(0, 0, { hasSolar: false })).toBe("none");
  });

  test("without a location the conditions stay Open-Meteo's", () => {
    expect(reading(3, clear, { location: null })).toBe("overcast");
  });

  test("a snapshot without a station block leaves the conditions to Open-Meteo", () => {
    expect(sceneFor(input({ now, location: HALIFAX, weather: weatherFor(now, { code: 3 }) })).conditions).toBe(
      "overcast",
    );
  });

  test("dusk is left to Open-Meteo", () => {
    const options = { sunset: "12:20" };
    expect(sceneFor(input({ now, weather: weatherFor(now, options) })).sky).toBe("dusk");
    expect(reading(3, clear, options)).toBe("overcast");
    expect(reading(0, 0, options)).toBe("none");
  });

  test("night is left to Open-Meteo", () => {
    const options = { sunset: "11:00" };
    expect(sceneFor(input({ now, weather: weatherFor(now, options) })).sky).toBe("night");
    expect(reading(3, clear, options)).toBe("overcast");
    expect(reading(0, 0, options)).toBe("none");
  });

  test("the sun must be at least 10 degrees above the horizon", () => {
    const options = { sunrise: "04:00", sunset: "21:00" };
    const elevation = (d: Date) => solarElevation(d, HALIFAX.latitude, HALIFAX.longitude);
    let minute = at(2026, 7, 15, 5, 0);
    while (elevation(minute) < 10) minute = new Date(minute.getTime() + 60 * 1000);
    const before = new Date(minute.getTime() - 60 * 1000);
    expect(elevation(before)).toBeLessThan(10);
    for (const d of [before, minute]) expect(sceneFor(input({ now: d, weather: weatherFor(d, options) })).sky).toBe("day");

    // Open-Meteo says overcast at both times; a full sun clears the sky only from 10 degrees.
    const full = (d: Date) => clearSkyIrradiance(elevation(d));
    expect(reading(3, full(before), { ...options, at: before })).toBe("overcast");
    expect(reading(3, full(minute), { ...options, at: minute })).toBe("none");
  });
});

describe("sceneFor wind", () => {
  const now = at(2026, 7, 15);
  const windy = (speed: number, { gust, units = "metric" }: { gust?: number; units?: string } = {}) => {
    const base = { ...withCurrent(weatherFor(now), { windSpeed: speed }), units };
    return sceneFor(input({ now, weather: gust === undefined ? base : withStation(base, { windGust: gust }) })).wind;
  };

  test.each([
    [0, "calm"],
    [9.9, "calm"],
    [10, "breeze"],
    [29.9, "breeze"],
    [30, "windy"],
    [49.9, "windy"],
    [50, "strong"],
    [90, "strong"],
  ])("%s km/h is %s", (speed, level) => {
    expect(windy(speed)).toBe(level);
  });

  test.each([
    [6.2, "calm"],
    [6.22, "breeze"],
    [18.6, "breeze"],
    [18.7, "windy"],
    [31, "windy"],
    [31.1, "strong"],
  ])("%s mph is %s", (speed, level) => {
    expect(windy(speed, { units: "imperial" })).toBe(level);
  });

  test("the wind in miles per hour is not read as kilometres per hour", () => {
    expect(windy(20, { units: "imperial" })).toBe("windy");
    expect(windy(20)).toBe("breeze");
  });

  test("a gust above the wind decides, in either units", () => {
    expect(windy(5, { gust: 35 })).toBe("windy");
    expect(windy(5, { gust: 60 })).toBe("strong");
    expect(windy(3, { gust: 20, units: "imperial" })).toBe("windy");
  });

  test("a gust below the wind does not calm it", () => {
    expect(windy(40, { gust: 12 })).toBe("windy");
    expect(windy(40, { gust: 0 })).toBe("windy");
  });

  test("with no weather the air is calm", () => {
    expect(sceneFor(input({ now, weather: null })).wind).toBe("calm");
  });
});

describe("sceneFor tree leaves", () => {
  test.each([
    [1, false],
    [2, false],
    [3, true],
    [4, true],
    [5, true],
    [6, true],
    [7, true],
    [8, true],
    [9, true],
    [10, true],
    [11, true],
    [12, false],
  ])("in month %i the tree has leaves: %s", (month, leaves) => {
    expect(sceneFor(input({ now: at(2026, month, 15) })).leaves).toBe(leaves);
  });

  test("the tree is bare from the first of December to the end of February", () => {
    expect(sceneFor(input({ now: at(2026, 11, 30) })).leaves).toBe(true);
    expect(sceneFor(input({ now: at(2026, 12, 1) })).leaves).toBe(false);
    expect(sceneFor(input({ now: at(2026, 2, 28) })).leaves).toBe(false);
    expect(sceneFor(input({ now: at(2026, 3, 1) })).leaves).toBe(true);
  });
});

describe("roomLightFor", () => {
  const noon = at(2026, 7, 15, 12);
  const night = at(2026, 7, 15, 23, 30);
  // Asleep and up at night are the same scene, told apart by whether he is in bed.
  const atNight = sceneFor(input({ agentState: "idle", now: night }));
  const answering = sceneFor(input({ agentState: "talking", now: night }));
  const up = sceneFor(input({ agentState: "idle", now: noon }));

  test.each([
    ["asleep in bed, kitchen lights off", atNight, true, true, { dark: true, lamp: false }],
    ["asleep in bed, kitchen lights on or not configured", atNight, true, false, { dark: true, lamp: false }],
    ["woken to answer, kitchen lights off", answering, false, true, { dark: true, lamp: true }],
    ["woken to answer, kitchen lights on or not configured", answering, false, false, { dark: true, lamp: true }],
    ["up at night and not yet back in bed, kitchen lights on", atNight, false, false, { dark: true, lamp: true }],
    ["awake, kitchen lights off", up, false, true, { dark: true, lamp: true }],
    ["awake, kitchen lights on or not configured", up, false, false, { dark: false, lamp: false }],
  ] as const)("%s", (_name, scene, inBed, kitchenDark, expected) => {
    expect(roomLightFor(scene, inBed, kitchenDark)).toEqual(expected);
  });

  test("waiting for an answer at night keeps him up with his lamp on", () => {
    const listening = sceneFor(input({ agentState: "idle", awaitingReply: true, now: night }));
    expect(roomLightFor(listening, false, false)).toEqual({ dark: true, lamp: true });
  });
});
