import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import DiaryPanel, { dayLabel } from "./DiaryPanel";
import Admin from "./Admin";
import { buildConfig, buildLive } from "../display/displayFixtures";
import type { DiaryEntry } from "../types";

type Handler = (date?: string) => Response | Promise<Response>;

let entries: DiaryEntry[] = [];
let routes: Record<string, Handler> = {};
const fetchMock = vi.fn();

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

function entry(date: string, text: string, biscuit: string): DiaryEntry {
  return { date, text, biscuit, written: `${date}T23:00:00Z` };
}

const friday = entry("2026-11-27", "I read on my rug all afternoon.", "Biscuit found a sunflower seed.");
const saturday = entry("2026-11-28", "I watched the snow fall.", "Biscuit hid the seed in her nest.");
const sunday = entry("2026-11-29", "Ellie asked about dinner.", "Biscuit began a tunnel.");

// The server's diary endpoints, backed by `entries` (oldest first, as the
// store keeps them); tests replace entries in `routes` to simulate slow or
// failed requests.
function defaultRoutes(): Record<string, Handler> {
  return {
    "GET /api/diary": () => json({ entries: [...entries].reverse() }),
    "DELETE /api/diary/:date": (date) => {
      if (!entries.some((e) => e.date === date)) return json({ error: "That day has no diary entry." }, 404);
      entries = entries.filter((e) => e.date !== date);
      return new Response(null, { status: 204 });
    },
    "POST /api/diary/write": () => {
      entries = [...entries, sunday];
      return json(sunday);
    },
  };
}

beforeEach(() => {
  entries = [];
  routes = defaultRoutes();
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = init?.method ?? "GET";
    const item = method === "DELETE" ? path.match(/^\/api\/diary\/(.+)$/) : null;
    const handler = item ? routes[`${method} /api/diary/:date`] : routes[`${method} ${path}`];
    return handler ? handler(item?.[1]) : new Response("not found", { status: 404 });
  });
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function rowOf(date: string) {
  return within(screen.getByRole("heading", { name: dayLabel(date) }).closest("li") as HTMLElement);
}

describe("DiaryPanel", () => {
  test("lists Ziggy's entries newest first with their date, text and Biscuit line", async () => {
    entries = [friday, saturday, sunday];
    render(<DiaryPanel />);

    const days = (await screen.findAllByRole("heading", { level: 3 })).map((h) => h.textContent);
    expect(days).toEqual([dayLabel("2026-11-29"), dayLabel("2026-11-28"), dayLabel("2026-11-27")]);
    const row = rowOf("2026-11-28");
    expect(row.getByText("I watched the snow fall.")).toBeTruthy();
    expect(row.getByText("Biscuit hid the seed in her nest.")).toBeTruthy();
  });

  test("names the day in the viewer's own language, whatever zone the browser is in", () => {
    expect(dayLabel("2026-11-29")).toBe(
      new Date(2026, 10, 29).toLocaleDateString(undefined, { weekday: "long", year: "numeric", month: "long", day: "numeric" }),
    );
  });

  test("says when Ziggy hasn't written anything yet", async () => {
    render(<DiaryPanel />);
    expect(await screen.findByText(/hasn't written any diary entries yet/i)).toBeTruthy();
  });

  test("says so when the diary can't be loaded", async () => {
    routes["GET /api/diary"] = () => json({ error: "boom" }, 500);
    render(<DiaryPanel />);
    expect(await screen.findByText(/couldn't load/i)).toBeTruthy();
  });

  test("deleting an entry removes it", async () => {
    entries = [friday, saturday];
    render(<DiaryPanel />);
    await screen.findByRole("heading", { name: dayLabel("2026-11-27") });

    await act(async () => {
      fireEvent.click(rowOf("2026-11-27").getByRole("button", { name: "Delete" }));
    });

    expect(entries).toEqual([saturday]);
    expect(screen.queryByRole("heading", { name: dayLabel("2026-11-27") })).toBeNull();
    expect(screen.getByRole("heading", { name: dayLabel("2026-11-28") })).toBeTruthy();
  });

  test("shows the server's error when a delete fails", async () => {
    entries = [friday];
    routes["DELETE /api/diary/:date"] = () => json({ error: "The diary entry couldn't be deleted." }, 500);
    render(<DiaryPanel />);
    await screen.findByRole("heading", { name: dayLabel("2026-11-27") });

    await act(async () => {
      fireEvent.click(rowOf("2026-11-27").getByRole("button", { name: "Delete" }));
    });

    expect(await screen.findByText("The diary entry couldn't be deleted.")).toBeTruthy();
    expect(screen.getByRole("heading", { name: dayLabel("2026-11-27") })).toBeTruthy();
  });

  test("writing today's entry waits for Ziggy, then shows it first", async () => {
    entries = [saturday];
    let finish: () => void = () => {};
    routes["POST /api/diary/write"] = () =>
      new Promise((resolve) => {
        finish = () => {
          entries = [...entries, sunday];
          resolve(json(sunday));
        };
      });
    render(<DiaryPanel />);
    await screen.findByRole("heading", { name: dayLabel("2026-11-28") });

    fireEvent.click(screen.getByRole("button", { name: "Write today's entry now" }));

    const waiting = await screen.findByRole("button", { name: /writing/i });
    expect((waiting as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/can take a few minutes/i)).toBeTruthy();

    await act(async () => finish());

    const days = (await screen.findAllByRole("heading", { level: 3 })).map((h) => h.textContent);
    expect(days).toEqual([dayLabel("2026-11-29"), dayLabel("2026-11-28")]);
    expect(screen.getByText("Ellie asked about dinner.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Write today's entry now" }) as HTMLButtonElement).disabled).toBe(false);
  });

  test("shows the server's sentence when today's entry can't be written", async () => {
    routes["POST /api/diary/write"] = () =>
      json({ error: "Ziggy has already written the diary entry for 2026-11-29. Delete it first to have him write it again." }, 409);
    render(<DiaryPanel />);
    await screen.findByText(/hasn't written any diary entries yet/i);

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Write today's entry now" }));
    });

    expect(await screen.findByText(/already written the diary entry for 2026-11-29/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Write today's entry now" }) as HTMLButtonElement).disabled).toBe(false);
  });

  test("is reached from the admin sidebar", async () => {
    entries = [saturday];
    render(
      <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
        <Admin live={buildLive(buildConfig())} />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Diary" }));

    expect(await screen.findByText("I watched the snow fall.")).toBeTruthy();
  });
});
