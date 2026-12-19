import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import Display from "./Display";
import { buildConfig, buildLive } from "./displayFixtures";
import { sceneFor } from "./agent/scene";
import { jerseyColours } from "./agent/sprites/jerseys";
import type { HockeySnapshot, InventedHobby, WeatherSnapshot } from "../types";

vi.mock("./CalendarView", () => ({
  default: () => <div data-testid="calendar-view" />,
}));

vi.mock("../browser", () => ({
  reloadPage: vi.fn(),
}));

import { reloadPage } from "../browser";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
});

describe("Display widget enable/disable", () => {
  test("weather widget is hidden when weather.enabled is false", () => {
    const live = buildLive(buildConfig({ weatherEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".weather-widget")).toBeNull();
  });

  test("weather widget is rendered when weather.enabled is true", () => {
    const live = buildLive(buildConfig({ weatherEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".weather-widget")).not.toBeNull();
  });

  test("tide widget is hidden when tide.enabled is false", () => {
    const live = buildLive(buildConfig({ tideEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".tide-widget")).toBeNull();
  });

  test("tide widget is rendered when tide.enabled is true", () => {
    const live = buildLive(buildConfig({ tideEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".tide-widget")).not.toBeNull();
  });

  test("snowday widget is hidden when snowDay.enabled is false", () => {
    const live = buildLive(buildConfig({ snowDayEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".snowday-widget")).toBeNull();
  });

  test("snowday widget is rendered when snowDay.enabled is true", () => {
    const live = buildLive(buildConfig({ snowDayEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".snowday-widget")).not.toBeNull();
  });

  test("clock widget is hidden when display.clockEnabled is false", () => {
    const live = buildLive(buildConfig({ clockEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".clock-widget")).toBeNull();
  });

  test("clock widget is rendered when display.clockEnabled is true", () => {
    const live = buildLive(buildConfig({ clockEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".clock-widget")).not.toBeNull();
  });

  test("calendar pane is hidden when display.calendarEnabled is false", () => {
    const live = buildLive(buildConfig({ calendarEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".calendar-pane")).toBeNull();
  });

  test("calendar pane is rendered when display.calendarEnabled is true", () => {
    const live = buildLive(buildConfig({ calendarEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".calendar-pane")).not.toBeNull();
  });

  test("hockey widget is hidden when hockey.enabled is false", () => {
    const live = buildLive(buildConfig({ hockeyEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".hockey-widget")).toBeNull();
  });

  test("hockey widget is rendered when hockey.enabled is true", () => {
    const live = buildLive(buildConfig({ hockeyEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".hockey-widget")).not.toBeNull();
  });

  test("pool widget is hidden when pool.enabled is false", () => {
    const live = buildLive(buildConfig({ poolEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".pool-widget")).toBeNull();
  });

  test("pool widget is rendered when pool.enabled is true", () => {
    const live = buildLive(buildConfig({ poolEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".pool-widget")).not.toBeNull();
  });

  test("hot tub widget is hidden when hotTub.enabled is false", () => {
    const live = buildLive(buildConfig({ hotTubEnabled: false }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".hottub-widget")).toBeNull();
  });

  test("hot tub widget is rendered when hotTub.enabled is true", () => {
    const live = buildLive(buildConfig({ hotTubEnabled: true }));
    const { container } = render(<Display live={live} />);
    expect(container.querySelector(".hottub-widget")).not.toBeNull();
  });
});

describe("Display hot tub modal", () => {
  test("tapping the hot tub widget opens the hot tub dialog", () => {
    const live = {
      ...buildLive(buildConfig({ hotTubEnabled: true })),
      hottub: {
        updatedAt: "2026-09-10T12:00:00Z",
        temperatureF: 67,
        targetF: 102,
        minTargetF: 59,
        maxTargetF: 106,
        heating: true,
      },
    };
    render(<Display live={live} />);
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /hot tub details/i }));
    expect(screen.getByRole("dialog", { name: /hot tub/i })).toBeTruthy();
  });
});

describe("Display pool modal", () => {
  test("tapping the pool widget opens the pool dialog", () => {
    const live = {
      ...buildLive(buildConfig({ poolEnabled: true })),
      pool: {
        updatedAt: "2026-08-06T12:00:00Z",
        temperatureC: 25.2,
        targetC: 27,
        minTargetC: 10,
        maxTargetC: 40,
        heating: true,
      },
    };
    render(<Display live={live} />);
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /pool details/i }));
    expect(screen.getByRole("dialog", { name: /pool/i })).toBeTruthy();
  });
});

describe("Display refresh button", () => {
  test("reloads the page when the refresh button is pressed", () => {
    const live = buildLive(buildConfig());
    render(<Display live={live} />);
    fireEvent.click(screen.getByRole("button", { name: /refresh/i }));
    expect(reloadPage).toHaveBeenCalledTimes(1);
  });

  test("reloads the page even while the live connection is down", () => {
    const live = { ...buildLive(buildConfig()), connected: false };
    render(<Display live={live} />);
    fireEvent.click(screen.getByRole("button", { name: /refresh/i }));
    expect(reloadPage).toHaveBeenCalledTimes(1);
  });
});

describe("Display assistant", () => {
  test("Ziggy takes up the hobbies he invented", () => {
    const juggling: InventedHobby = {
      id: "i1",
      name: "Juggling",
      doing: "juggling three beanbags",
      posture: "stand",
      spot: "middle",
      palette: { "1": "#d83b3b" },
      frames: [Array(10).fill("..11....11.."), Array(10).fill("....1111....")],
      created: "2026-07-14T03:00:00Z",
    };
    const scheduled = (d: Date) =>
      sceneFor({ now: d, weather: null, agentState: "idle", quietStart: "22:00", quietEnd: "07:00", invented: ["i1"] })
        .activity === "i1";
    let now = new Date(2026, 6, 15, 7, 5);
    while (!scheduled(now)) now = new Date(now.getTime() + 15 * 60 * 1000);
    vi.useFakeTimers();
    vi.setSystemTime(now);

    render(<Display live={{ ...buildLive(buildConfig({ agentEnabled: true })), hobbies: [juggling] }} />);

    expect(screen.getByRole("img", { name: "Assistant is juggling three beanbags" })).toBeTruthy();
  });

  test("Vikram sits at his desk in the call centre instead of Ziggy's room", () => {
    render(<Display live={buildLive(buildConfig({ agentEnabled: true, agentPersona: "callcentre" }))} />);

    expect(screen.getByRole("group", { name: "Call centre" })).toBeTruthy();
    expect(screen.queryByRole("group", { name: /^Room is/ })).toBeNull();
    expect(screen.queryByRole("group", { name: /^Biscuit is/ })).toBeNull();
  });

  test("Ziggy's room comes back when he is the personality again", () => {
    const { rerender } = render(
      <Display live={buildLive(buildConfig({ agentEnabled: true, agentPersona: "callcentre" }))} />,
    );
    rerender(<Display live={buildLive(buildConfig({ agentEnabled: true, agentPersona: "ziggy" }))} />);

    expect(screen.queryByRole("group", { name: "Call centre" })).toBeNull();
    expect(screen.getByRole("group", { name: /^Biscuit is/ })).toBeTruthy();
  });

  describe("room lights", () => {
    // Ziggy is up, so the room follows the kitchen lights.
    const atNoon = () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date(2026, 6, 15, 12, 0));
    };

    test("Ziggy's room is lit unless the server says it is dark", () => {
      atNoon();
      render(<Display live={buildLive(buildConfig({ agentEnabled: true }))} />);
      expect(screen.getByRole("group", { name: "Room is lit" })).toBeTruthy();
      expect(screen.getByRole("group", { name: "Lamp is off" })).toBeTruthy();
    });

    test("Ziggy's room is dark and his lamp is on when the kitchen lights are off", () => {
      atNoon();
      render(<Display live={{ ...buildLive(buildConfig({ agentEnabled: true })), room: { dark: true } }} />);
      expect(screen.getByRole("group", { name: "Room is dark" })).toBeTruthy();
      expect(screen.getByRole("group", { name: "Lamp is on" })).toBeTruthy();
    });
  });

  describe("window", () => {
    // Open-Meteo says overcast; the station's solar sensor reads a clear sky at the configured place.
    // The place's local mean time is the clock's, so noon is high in the sky wherever the tests run.
    const noon = new Date(2026, 6, 15, 12, 0);
    const longitude = -noon.getTimezoneOffset() / 4;
    const overcastWithBrightSun = (): WeatherSnapshot => ({
      updatedAt: noon.toISOString(),
      units: "metric",
      timezone: "UTC",
      current: {
        time: "2026-07-15T12:00",
        temperatureC: 20,
        apparentC: 20,
        humidity: 50,
        windSpeed: 5,
        weatherCode: 3,
        isDay: true,
        precipitation: 0,
      },
      daily: [
        {
          date: "2026-07-15",
          maxC: 22,
          minC: 12,
          weatherCode: 3,
          sunrise: "2026-07-15T05:00",
          sunset: "2026-07-15T21:00",
          precipMM: 0,
          windSpeedMax: 5,
        },
      ],
      station: {
        updatedAt: noon.toISOString(),
        hasOutdoor: true,
        hasIndoor: false,
        indoorTempC: 0,
        indoorHumidity: 0,
        pressureHPa: 1013,
        windGust: 0,
        windDirection: 0,
        hasSolar: true,
        solarWM2: 900,
        hasRain: false,
        rainRate: 0,
        rainEvent: 0,
        rainDaily: 0,
        rainWeekly: 0,
        rainMonthly: 0,
        rainYearly: 0,
      },
    });
    const sunDrawn = (live: ReturnType<typeof buildLive>) => {
      vi.useFakeTimers();
      vi.setSystemTime(noon);
      render(<Display live={live} />);
      return screen.getByRole("region", { name: "Assistant" }).querySelector('rect[fill="#ffd84a"]') !== null;
    };
    const liveAt = (latitude: number) => {
      const config = buildConfig({ agentEnabled: true });
      config.weather = { ...config.weather, latitude, longitude };
      return { ...buildLive(config), weather: overcastWithBrightSun() };
    };

    test("follows the station's solar reading at the configured latitude and longitude", () => {
      expect(sunDrawn(liveAt(45))).toBe(true);
    });

    test("a sun below the horizon at the configured place leaves the window to Open-Meteo", () => {
      // At 80 degrees south it is polar night in July, so the sun does not rise.
      expect(sunDrawn(liveAt(-80))).toBe(false);
    });
  });

  describe("team jersey", () => {
    const leafsWonYesterday: HockeySnapshot = {
      updatedAt: "2026-07-15T12:00:00Z",
      teamAbbr: "TOR",
      teamName: "Toronto Maple Leafs",
      liveGame: null,
      nextGame: null,
      latestGame: {
        gameTime: new Date(2026, 6, 14, 19, 0).toISOString(),
        opponent: "Boston Bruins",
        opponentAbbr: "BOS",
        homeAway: "home",
        status: "OFF",
        isFinal: true,
        teamScore: 4,
        opponentScore: 2,
        gameType: 2,
      },
    };
    const fills = () =>
      Array.from(screen.getByRole("region", { name: "Assistant" }).querySelectorAll("rect")).map((r) =>
        r.getAttribute("fill"),
      );
    const liveWith = (hockeyEnabled: boolean) => {
      const config = buildConfig({ agentEnabled: true, hockeyEnabled });
      config.hockey = { ...config.hockey, teamAbbr: "TOR", teamName: "Toronto Maple Leafs" };
      return { ...buildLive(config), hockey: leafsWonYesterday };
    };

    test("Ziggy wears the jersey of a followed team that won yesterday", () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date(2026, 6, 15, 12, 0));
      render(<Display live={liveWith(true)} />);
      expect(fills()).toContain(jerseyColours("hockey", "TOR").body);
    });

    test("Ziggy ignores a team whose widget is disabled", () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date(2026, 6, 15, 12, 0));
      render(<Display live={liveWith(false)} />);
      expect(fills()).not.toContain(jerseyColours("hockey", "TOR").body);
    });
  });
});
