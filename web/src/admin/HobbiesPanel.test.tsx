import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import HobbiesPanel from "./HobbiesPanel";
import Admin from "./Admin";
import { buildConfig, buildLive } from "../display/displayFixtures";
import type { InventedHobby } from "../types";

type Handler = (id?: string) => Response | Promise<Response>;

let hobbies: InventedHobby[] = [];
let routes: Record<string, Handler> = {};
const fetchMock = vi.fn();

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

function hobby(id: string, name: string, doing: string, created: string): InventedHobby {
  return {
    id,
    name,
    doing,
    posture: "stand",
    spot: "middle",
    palette: { "1": "#d83b3b", "2": "#4f86c6" },
    frames: [Array(10).fill("..11....22.."), Array(10).fill("....1122....")],
    created,
  };
}

const juggling = hobby("i1", "Juggling", "juggling three beanbags", "2026-11-01T03:00:00Z");
const knitting = hobby("i2", "Knitting", "knitting a tiny scarf", "2026-11-08T03:00:00Z");
const origami = hobby("i3", "Origami", "folding a paper crane", "2026-11-29T15:00:00Z");

// The server's hobby endpoints, backed by `hobbies` (oldest first); tests
// replace entries in `routes` to simulate slow or failed requests.
function defaultRoutes(): Record<string, Handler> {
  return {
    "GET /api/hobbies": () => json({ hobbies }),
    "DELETE /api/hobbies/:id": (id) => {
      if (!hobbies.some((h) => h.id === id)) return json({ error: "That hobby doesn't exist." }, 404);
      hobbies = hobbies.filter((h) => h.id !== id);
      return new Response(null, { status: 204 });
    },
    "POST /api/hobbies/invent": () => {
      hobbies = [...hobbies, origami];
      return json(origami);
    },
  };
}

beforeEach(() => {
  hobbies = [];
  routes = defaultRoutes();
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = init?.method ?? "GET";
    const item = method === "DELETE" ? path.match(/^\/api\/hobbies\/(.+)$/) : null;
    const handler = item ? routes[`${method} /api/hobbies/:id`] : routes[`${method} ${path}`];
    return handler ? handler(item?.[1]) : new Response("not found", { status: 404 });
  });
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function rowOf(name: string) {
  return within(screen.getByRole("heading", { name }).closest("li") as HTMLElement);
}

describe("HobbiesPanel", () => {
  test("lists the hobbies Ziggy invented, newest first, with what he does and when", async () => {
    hobbies = [juggling, knitting];
    render(<HobbiesPanel />);

    const names = (await screen.findAllByRole("heading", { level: 3 })).map((h) => h.textContent);
    expect(names).toEqual(["Knitting", "Juggling"]);
    const row = rowOf("Juggling");
    expect(row.getByText("Ziggy is juggling three beanbags")).toBeTruthy();
    expect(row.getByText(`Added ${new Date(juggling.created).toLocaleDateString()}`)).toBeTruthy();
    expect(row.getByRole("img", { name: "Ziggy juggling three beanbags" })).toBeTruthy();
  });

  test("says when Ziggy hasn't invented any hobbies yet", async () => {
    render(<HobbiesPanel />);
    expect(await screen.findByText(/hasn't invented any hobbies yet/i)).toBeTruthy();
  });

  test("says so when the hobbies can't be loaded", async () => {
    routes["GET /api/hobbies"] = () => json({ error: "boom" }, 500);
    render(<HobbiesPanel />);
    expect(await screen.findByText(/couldn't load/i)).toBeTruthy();
  });

  test("deleting a hobby removes it", async () => {
    hobbies = [juggling, knitting];
    render(<HobbiesPanel />);
    await screen.findByRole("heading", { name: "Juggling" });

    await act(async () => {
      fireEvent.click(rowOf("Juggling").getByRole("button", { name: "Delete" }));
    });

    expect(hobbies).toEqual([knitting]);
    expect(screen.queryByRole("heading", { name: "Juggling" })).toBeNull();
    expect(screen.getByRole("heading", { name: "Knitting" })).toBeTruthy();
  });

  test("shows the server's error when a delete fails", async () => {
    hobbies = [juggling];
    routes["DELETE /api/hobbies/:id"] = () => json({ error: "Couldn't save the hobbies." }, 500);
    render(<HobbiesPanel />);
    await screen.findByRole("heading", { name: "Juggling" });

    await act(async () => {
      fireEvent.click(rowOf("Juggling").getByRole("button", { name: "Delete" }));
    });

    expect(await screen.findByText("Couldn't save the hobbies.")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Juggling" })).toBeTruthy();
  });

  test("inventing one waits for Ziggy, then shows the new hobby first", async () => {
    hobbies = [juggling];
    let finish: () => void = () => {};
    routes["POST /api/hobbies/invent"] = () =>
      new Promise((resolve) => {
        finish = () => {
          hobbies = [...hobbies, origami];
          resolve(json(origami));
        };
      });
    render(<HobbiesPanel />);
    await screen.findByRole("heading", { name: "Juggling" });

    fireEvent.click(screen.getByRole("button", { name: "Invent one now" }));

    const waiting = await screen.findByRole("button", { name: /inventing/i });
    expect((waiting as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/can take a few minutes/i)).toBeTruthy();

    await act(async () => finish());

    const names = (await screen.findAllByRole("heading", { level: 3 })).map((h) => h.textContent);
    expect(names).toEqual(["Origami", "Juggling"]);
    expect(screen.getByText("Ziggy is folding a paper crane")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Invent one now" }) as HTMLButtonElement).disabled).toBe(false);
  });

  test("shows the server's error when inventing fails", async () => {
    routes["POST /api/hobbies/invent"] = () => json({ error: "Ziggy's drawing didn't work out. Try again." }, 502);
    render(<HobbiesPanel />);
    await screen.findByText(/hasn't invented any hobbies yet/i);

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Invent one now" }));
    });

    expect(await screen.findByText("Ziggy's drawing didn't work out. Try again.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Invent one now" }) as HTMLButtonElement).disabled).toBe(false);
  });

  test("is reached from the admin sidebar", async () => {
    hobbies = [juggling];
    render(
      <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
        <Admin live={buildLive(buildConfig())} />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Hobbies" }));

    expect(await screen.findByRole("heading", { name: "Juggling" })).toBeTruthy();
  });
});
