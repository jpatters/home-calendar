import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import VoicesPanel from "./VoicesPanel";
import Admin from "./Admin";
import { buildConfig, buildLive } from "../display/displayFixtures";
import type { Calendar, Voice } from "../types";

type Handler = (init?: RequestInit, id?: string) => Response | Promise<Response>;

let voices: Voice[] = [];
let calendars: Calendar[] = [];
let routes: Record<string, Handler> = {};
const fetchMock = vi.fn();

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

function bodyOf<T>(init?: RequestInit): T {
  return JSON.parse(String(init?.body)) as T;
}

function voice(id: string, name = "", heard = 1, clips: string[] = [], calendarIds: string[] = []): Voice {
  return {
    id,
    name,
    heard,
    firstHeard: "2026-11-20T10:00:00Z",
    lastHeard: "2026-11-28T10:00:00Z",
    clips,
    calendars: calendarIds,
  };
}

function mergeInto(from: string, into: string) {
  const a = voices.find((v) => v.id === from)!;
  const b = voices.find((v) => v.id === into)!;
  const merged = { ...b, name: b.name || a.name, heard: a.heard + b.heard, clips: [...b.clips, ...a.clips] };
  voices = voices.filter((v) => v.id !== from).map((v) => (v.id === into ? merged : v));
  return merged;
}

// The server's voice endpoints, backed by `voices`. Renames have no default
// route: each test that saves a name gives the PUT response it expects.
function defaultRoutes(): Record<string, Handler> {
  return {
    "GET /api/voices": () => json({ voices }),
    "GET /api/config": () => json({ ...buildConfig(), calendars }),
    "PUT /api/voices/:id": (init, id) => {
      const { calendars: ids } = bodyOf<{ calendars: string[] }>(init);
      voices = voices.map((v) => (v.id === id ? { ...v, calendars: ids } : v));
      return json(voices.find((v) => v.id === id));
    },
    "POST /api/voices/:id/merge": (init, id) => {
      mergeInto(id!, bodyOf<{ into: string }>(init).into);
      return new Response(null, { status: 204 });
    },
    "DELETE /api/voices/:id": (_init, id) => {
      voices = voices.filter((v) => v.id !== id);
      return new Response(null, { status: 204 });
    },
  };
}

beforeEach(() => {
  voices = [];
  calendars = [];
  routes = defaultRoutes();
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    const path = new URL(String(url), "http://localhost").pathname;
    const method = init?.method ?? "GET";
    const merge = path.match(/^\/api\/voices\/([^/]+)\/merge$/);
    const item = path.match(/^\/api\/voices\/([^/]+)$/);
    const handler = merge
      ? routes[`${method} /api/voices/:id/merge`]
      : item
        ? routes[`${method} /api/voices/:id`]
        : routes[`${method} ${path}`];
    const id = merge?.[1] ?? item?.[1];
    return handler ? handler(init, id) : new Response("not found", { status: 404 });
  });
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function row(label: string) {
  return within(screen.getByRole("listitem", { name: label }));
}

function sent(method: string) {
  return fetchMock.mock.calls.filter(([, init]) => (init?.method ?? "GET") === method);
}

describe("VoicesPanel", () => {
  test("lists each voice by name, or as unnamed, with how often it was heard", async () => {
    voices = [voice("v2", "Ellie", 7), voice("v3", "", 1)];
    render(<VoicesPanel />);

    expect(await screen.findByRole("listitem", { name: "Ellie" })).toBeTruthy();
    expect(row("Ellie").getByText("Heard 7 times")).toBeTruthy();
    expect(row("Unnamed voice v3").getByText("Heard 1 time")).toBeTruthy();
  });

  test("says when Ziggy hasn't heard anyone yet", async () => {
    render(<VoicesPanel />);
    expect(await screen.findByText("Ziggy hasn't heard anyone yet.")).toBeTruthy();
  });

  test("offers each kept clip for playback", async () => {
    voices = [voice("v3", "", 2, ["c1", "c2"])];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });

    const first = screen.getByLabelText("Clip 1 of v3");
    const second = screen.getByLabelText("Clip 2 of v3");
    expect(first.getAttribute("src")).toBe("/api/voices/v3/clips/c1");
    expect(second.getAttribute("src")).toBe("/api/voices/v3/clips/c2");
    // Clips are only fetched when someone presses play, not on page load.
    expect(first.getAttribute("preload")).toBe("none");
  });

  test("naming a voice saves the name", async () => {
    voices = [voice("v3")];
    routes["PUT /api/voices/:id"] = () => json(voice("v3", "Ellie"));
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });
    voices = [voice("v3", "Ellie")];

    fireEvent.change(row("Unnamed voice v3").getByRole("textbox", { name: "Name" }), { target: { value: "Ellie" } });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Save" }));
    });

    const [url, init] = sent("PUT")[0];
    expect(url).toBe("/api/voices/v3");
    expect(bodyOf(init)).toEqual({ name: "Ellie" });
    expect(screen.getAllByRole("listitem").map((li) => li.getAttribute("aria-label"))).toEqual(["Ellie"]);
  });

  test("giving a voice a name another voice already has shows them as one voice", async () => {
    voices = [voice("v1", "Ellie", 4), voice("v3", "", 2)];
    routes["PUT /api/voices/:id"] = () => json(voice("v1", "Ellie", 6));
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });
    voices = [voice("v1", "Ellie", 6)];

    fireEvent.change(row("Unnamed voice v3").getByRole("textbox", { name: "Name" }), { target: { value: "ellie" } });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Save" }));
    });

    const [url, init] = sent("PUT")[0];
    expect(url).toBe("/api/voices/v3");
    expect(bodyOf(init)).toEqual({ name: "ellie" });
    expect(screen.getAllByRole("listitem").map((li) => li.getAttribute("aria-label"))).toEqual(["Ellie"]);
    expect(row("Ellie").getByText("Heard 6 times")).toBeTruthy();
  });

  test("an unsaved name for one voice survives saving another", async () => {
    voices = [voice("v1"), voice("v2")];
    routes["PUT /api/voices/:id"] = () => json(voice("v2", "Sam"));
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v1" });
    voices = [voice("v1"), voice("v2", "Sam")];

    fireEvent.change(row("Unnamed voice v1").getByRole("textbox", { name: "Name" }), { target: { value: "Ell" } });
    fireEvent.change(row("Unnamed voice v2").getByRole("textbox", { name: "Name" }), { target: { value: "Sam" } });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v2").getByRole("button", { name: "Save" }));
    });

    expect(await screen.findByRole("listitem", { name: "Sam" })).toBeTruthy();
    expect((row("Unnamed voice v1").getByRole("textbox", { name: "Name" }) as HTMLInputElement).value).toBe("Ell");
  });

  test("save is only offered once the name has changed and isn't blank", async () => {
    voices = [voice("v2", "Ellie")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Ellie" });
    const save = () => row("Ellie").getByRole("button", { name: "Save" }) as HTMLButtonElement;
    const name = row("Ellie").getByRole("textbox", { name: "Name" });

    expect(save().disabled).toBe(true);
    fireEvent.change(name, { target: { value: "   " } });
    expect(save().disabled).toBe(true);
    fireEvent.change(name, { target: { value: "Elle" } });
    expect(save().disabled).toBe(false);
  });

  test("merging sends the voice into the chosen one", async () => {
    voices = [voice("v1", "Ellie", 4), voice("v2", "Jordan", 3), voice("v3", "", 2)];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });

    fireEvent.change(row("Unnamed voice v3").getByRole("combobox", { name: "Same person as…" }), {
      target: { value: "v1" },
    });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Merge" }));
    });

    const [url, init] = sent("POST")[0];
    expect(url).toBe("/api/voices/v3/merge");
    expect(bodyOf(init)).toEqual({ into: "v1" });
    expect(screen.queryByRole("listitem", { name: "Unnamed voice v3" })).toBeNull();
    expect(row("Ellie").getByText("Heard 6 times")).toBeTruthy();
  });

  test("a voice can only be merged into one of the other voices", async () => {
    voices = [voice("v1", "Ellie"), voice("v3")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });

    const select = row("Unnamed voice v3").getByRole("combobox", { name: "Same person as…" });
    const choices = within(select)
      .getAllByRole("option")
      .map((o) => (o as HTMLOptionElement).value)
      .filter(Boolean);
    expect(choices).toEqual(["v1"]);
    expect((row("Unnamed voice v3").getByRole("button", { name: "Merge" }) as HTMLButtonElement).disabled).toBe(true);
  });

  test("deleting a voice asks first, then removes it", async () => {
    voices = [voice("v2", "Ellie"), voice("v3")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });

    fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Delete" }));
    expect(sent("DELETE")).toHaveLength(0);
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Really delete?" }));
    });

    expect(sent("DELETE")[0][0]).toBe("/api/voices/v3");
    expect(voices.map((v) => v.id)).toEqual(["v2"]);
    expect(screen.queryByRole("listitem", { name: "Unnamed voice v3" })).toBeNull();
  });

  test("cancelling a delete keeps the voice and sends nothing", async () => {
    voices = [voice("v3")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });

    fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Delete" }));
    fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Cancel" }));

    expect(sent("DELETE")).toHaveLength(0);
    expect(row("Unnamed voice v3").getByRole("button", { name: "Delete" })).toBeTruthy();
  });

  test("a rejected change shows the server's error and reloads the voices", async () => {
    voices = [voice("v2", "Ellie"), voice("v3")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });
    routes["PUT /api/voices/:id"] = () => json({ error: "That voice doesn't exist." }, 404);
    voices = [voice("v2", "Ellie")];

    fireEvent.change(row("Unnamed voice v3").getByRole("textbox", { name: "Name" }), { target: { value: "Sam" } });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Save" }));
    });

    expect(await screen.findByText("That voice doesn't exist.")).toBeTruthy();
    expect(screen.queryByRole("listitem", { name: "Unnamed voice v3" })).toBeNull();
    expect(screen.getByRole("listitem", { name: "Ellie" })).toBeTruthy();
  });

  test("a name the server refuses stays in the box to fix", async () => {
    voices = [voice("v2", "Ellie"), voice("v3")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Unnamed voice v3" });
    routes["PUT /api/voices/:id"] = () => json({ error: "A voice's name must be between 1 and 40 characters." }, 400);

    fireEvent.change(row("Unnamed voice v3").getByRole("textbox", { name: "Name" }), { target: { value: "Samantha the Great" } });
    await act(async () => {
      fireEvent.click(row("Unnamed voice v3").getByRole("button", { name: "Save" }));
    });

    expect(await screen.findByText(/between 1 and 40/)).toBeTruthy();
    expect((row("Unnamed voice v3").getByRole("textbox", { name: "Name" }) as HTMLInputElement).value).toBe("Samantha the Great");
  });

  test("a name that only differs in surrounding spaces isn't a change", async () => {
    voices = [voice("v2", "Ellie")];
    render(<VoicesPanel />);
    await screen.findByRole("listitem", { name: "Ellie" });

    fireEvent.change(row("Ellie").getByRole("textbox", { name: "Name" }), { target: { value: "Ellie " } });

    expect((row("Ellie").getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
  });

  test("says so when the voices can't be loaded", async () => {
    routes["GET /api/voices"] = () => json({ error: "boom" }, 500);
    render(<VoicesPanel />);
    expect(await screen.findByText(/couldn't load/i)).toBeTruthy();
  });

  describe("calendars", () => {
    const cal = (id: string, name: string): Calendar => ({ id, name, color: "#4285f4", url: "" });

    beforeEach(() => {
      calendars = [cal("c1", "Ellie"), cal("c2", "School"), cal("c3", "Family")];
    });

    test("each named voice has a checkbox per configured calendar, ticked for its own", async () => {
      voices = [voice("v2", "Ellie", 7, [], ["c2"])];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });

      const group = within(await row("Ellie").findByRole("group", { name: "Calendars that are Ellie's" }));
      const boxes = group.getAllByRole("checkbox") as HTMLInputElement[];
      expect(boxes.map((b) => [b.labels?.[0]?.textContent, b.checked])).toEqual([
        ["Ellie", false],
        ["School", true],
        ["Family", false],
      ]);
    });

    test("unnamed voices have no calendar choices", async () => {
      voices = [voice("v3")];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Unnamed voice v3" });

      expect(row("Unnamed voice v3").queryByRole("group")).toBeNull();
    });

    test("a calendar id that is no longer configured isn't shown or sent back", async () => {
      voices = [voice("v2", "Ellie", 7, [], ["gone", "c2"])];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });
      await row("Ellie").findByRole("group");

      expect(row("Ellie").getAllByRole("checkbox")).toHaveLength(3);
      await act(async () => {
        fireEvent.click(row("Ellie").getByRole("checkbox", { name: "Ellie" }));
      });

      expect(bodyOf(sent("PUT")[0][1])).toEqual({ calendars: ["c2", "c1"] });
    });

    test("ticking and unticking a calendar saves the voice's calendars", async () => {
      voices = [voice("v2", "Ellie", 7, [], ["c1"])];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });
      await row("Ellie").findByRole("group");

      await act(async () => {
        fireEvent.click(row("Ellie").getByRole("checkbox", { name: "School" }));
      });
      expect(sent("PUT")[0][0]).toBe("/api/voices/v2");
      expect(bodyOf(sent("PUT")[0][1])).toEqual({ calendars: ["c1", "c2"] });
      expect((row("Ellie").getByRole("checkbox", { name: "School" }) as HTMLInputElement).checked).toBe(true);

      await act(async () => {
        fireEvent.click(row("Ellie").getByRole("checkbox", { name: "Ellie" }));
      });
      expect(bodyOf(sent("PUT")[1][1])).toEqual({ calendars: ["c2"] });
      expect((row("Ellie").getByRole("checkbox", { name: "Ellie" }) as HTMLInputElement).checked).toBe(false);
    });

    test("shows the server's error when the calendars can't be saved", async () => {
      voices = [voice("v2", "Ellie")];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });
      await row("Ellie").findByRole("group");
      routes["PUT /api/voices/:id"] = () => json({ error: "The voices couldn't be saved." }, 500);

      await act(async () => {
        fireEvent.click(row("Ellie").getByRole("checkbox", { name: "School" }));
      });

      expect(await screen.findByText("The voices couldn't be saved.")).toBeTruthy();
      expect((row("Ellie").getByRole("checkbox", { name: "School" }) as HTMLInputElement).checked).toBe(false);
    });

    test("with no calendars configured, or the config unavailable, no choices are offered", async () => {
      calendars = [];
      voices = [voice("v2", "Ellie")];
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });
      expect(row("Ellie").queryByRole("group")).toBeNull();
      cleanup();

      calendars = [cal("c1", "Ellie")];
      routes["GET /api/config"] = () => json({ error: "boom" }, 500);
      render(<VoicesPanel />);
      await screen.findByRole("listitem", { name: "Ellie" });
      expect(row("Ellie").queryByRole("group")).toBeNull();
    });
  });

  test("is reached from the admin sidebar", async () => {
    voices = [voice("v2", "Ellie", 3)];
    render(
      <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
        <Admin live={buildLive(buildConfig())} />
      </MemoryRouter>,
    );

    fireEvent.click(within(screen.getByRole("navigation", { name: "Settings sections" })).getByRole("button", { name: "Voices" }));

    expect(await screen.findByRole("listitem", { name: "Ellie" })).toBeTruthy();
  });
});
