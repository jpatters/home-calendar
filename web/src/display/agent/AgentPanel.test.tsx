import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import AgentPanel from "./AgentPanel";
import biscuitFixture from "./biscuit.fixture.json";
import { BEDSIDE_X, INVENTED_X, LOOKOUT_X, ROOM_W } from "./sprites/room";
import { sceneFor, type TeamGame } from "./scene";
import { jerseyColours } from "./sprites/jerseys";
import { clearSkyIrradiance, solarElevation } from "./sun";
import type { AgentSnapshot, InventedHobby, WeatherSnapshot } from "../../types";

type Settings = { textInputEnabled: boolean; quietStart: string; quietEnd: string; voiceDelayMs: number };

function settings(overrides: Partial<Settings> = {}): Settings {
  return {
    textInputEnabled: false,
    quietStart: "22:00",
    quietEnd: "07:00",
    voiceDelayMs: 0,
    ...overrides,
  };
}

function snapshot(overrides: Partial<AgentSnapshot> = {}): AgentSnapshot {
  return {
    state: "idle",
    heard: "",
    reply: "",
    at: new Date().toISOString(),
    ready: true,
    calendarWritable: false,
    ...overrides,
  };
}

function advance(ms: number) {
  act(() => {
    vi.advanceTimersByTime(ms);
  });
}

beforeEach(() => {
  vi.useFakeTimers();
  // Pottering about: no hobby is under way.
  vi.setSystemTime(new Date(2026, 6, 15, 8, 6));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("AgentPanel", () => {
  test("renders an idle assistant panel with no agent snapshot", () => {
    render(<AgentPanel agent={null} weather={null} settings={settings()} />);
    expect(screen.getByRole("region", { name: "Assistant" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
  });

  test("shows the reply in a speech bubble when a talking snapshot arrives", () => {
    const { rerender } = render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.queryByText("Hello there!")).toBeNull();

    rerender(
      <AgentPanel agent={snapshot({ state: "talking", reply: "Hello there!" })} weather={null} settings={settings()} />,
    );

    expect(screen.getByText("Hello there!")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
  });

  test.each([
    ["a short reply talks for the 2 second minimum", "Hello there!", 2000],
    ["talking time scales with reply length", "a".repeat(100), 6000],
    ["a very long reply talks for at most 12 seconds", "b".repeat(400), 12000],
  ])("%s, then returns to idle", (_name, reply, ms) => {
    render(<AgentPanel agent={snapshot({ state: "talking", reply })} weather={null} settings={settings()} />);

    advance(ms - 100);
    expect(screen.getByText(reply)).toBeTruthy();

    advance(200);
    expect(screen.queryByText(reply)).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
  });

  test("a spoken answer keeps thinking for the voice delay, then talks for its full time", () => {
    render(
      <AgentPanel
        agent={snapshot({ state: "talking", reply: "Hello there!", spoken: true })}
        weather={null}
        settings={settings({ voiceDelayMs: 1500 })}
      />,
    );
    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
    expect(screen.queryByText("Hello there!")).toBeNull();

    advance(1400);
    expect(screen.queryByText("Hello there!")).toBeNull();

    advance(200);
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    expect(screen.getByText("Hello there!")).toBeTruthy();

    advance(1800);
    expect(screen.getByText("Hello there!")).toBeTruthy();

    advance(200);
    expect(screen.queryByText("Hello there!")).toBeNull();
  });

  test("a spoken apology also waits for the voice delay", () => {
    render(
      <AgentPanel
        agent={snapshot({ state: "error", reply: "Sorry, try again.", spoken: true })}
        weather={null}
        settings={settings({ voiceDelayMs: 1000 })}
      />,
    );
    expect(screen.queryByText("Sorry, try again.")).toBeNull();

    advance(1100);
    expect(screen.getByRole("img", { name: "Assistant is confused" })).toBeTruthy();
  });

  test("a typed answer talks immediately whatever the voice delay", () => {
    render(
      <AgentPanel
        agent={snapshot({ state: "talking", reply: "Typed reply." })}
        weather={null}
        settings={settings({ voiceDelayMs: 1500 })}
      />,
    );
    expect(screen.getByText("Typed reply.")).toBeTruthy();
  });

  test("stays at the window through the voice delay after looking out", () => {
    const windowLeft = `${(LOOKOUT_X / ROOM_W) * 100}%`;
    const position = () => (document.querySelector(".agent-character") as HTMLElement).style.left;
    const { rerender } = render(
      <AgentPanel
        agent={snapshot({ state: "thinking", tool: "get_weather", spoken: true })}
        weather={null}
        settings={settings({ voiceDelayMs: 1500 })}
      />,
    );

    rerender(
      <AgentPanel
        agent={snapshot({ state: "talking", reply: "It's raining.", spoken: true })}
        weather={null}
        settings={settings({ voiceDelayMs: 1500 })}
      />,
    );
    expect(position()).toBe(windowLeft);

    advance(1600);
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    expect(position()).toBe(windowLeft);
  });

  test("a reply that grows as it is written shows the new text and talks for the whole of it", () => {
    const at = new Date().toISOString();
    const whole = `It's sunny ${"and warm ".repeat(10)}today.`;
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "talking", reply: "It's sunny ", at })} weather={null} settings={settings()} />,
    );
    advance(1500);

    rerender(<AgentPanel agent={snapshot({ state: "talking", reply: whole, at })} weather={null} settings={settings()} />);
    expect(screen.getByText(whole)).toBeTruthy();

    advance(whole.length * 60 - 1600);
    expect(screen.getByText(whole)).toBeTruthy();

    advance(200);
    expect(screen.queryByText(whole)).toBeNull();
  });

  test("a new talking snapshot with the same reply restarts the talking time", () => {
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "talking", reply: "Again." })} weather={null} settings={settings()} />,
    );
    advance(1500);

    rerender(
      <AgentPanel
        agent={snapshot({ state: "talking", reply: "Again.", at: new Date().toISOString() })}
        weather={null}
        settings={settings()}
      />,
    );
    advance(1500);

    expect(screen.getByText("Again.")).toBeTruthy();
  });

  test("a talking snapshot whose talk time already elapsed before mounting stays idle", () => {
    const at = new Date(Date.now() - 5000).toISOString();
    render(
      <AgentPanel agent={snapshot({ state: "talking", reply: "Old news.", at })} weather={null} settings={settings()} />,
    );
    expect(screen.queryByText("Old news.")).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
  });

  test("mounting partway through a talk window talks only for the remainder", () => {
    const at = new Date(Date.now() - 1500).toISOString();
    render(
      <AgentPanel agent={snapshot({ state: "talking", reply: "Halfway.", at })} weather={null} settings={settings()} />,
    );
    expect(screen.getByText("Halfway.")).toBeTruthy();

    advance(600);

    expect(screen.queryByText("Halfway.")).toBeNull();
  });

  const character = () => document.querySelector(".agent-character") as HTMLElement;
  const fullHeight = () => screen.getByRole("img").getAttribute("viewBox") === "0 0 16 28";

  test("after talking during quiet hours the assistant walks to bed, then goes back to sleep", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    render(
      <AgentPanel agent={snapshot({ state: "talking", reply: "Goodnight." })} weather={null} settings={settings()} />,
    );
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();

    advance(2100);

    expect(screen.queryByText("Goodnight.")).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();
    expect(fullHeight()).toBe(true);
    expect(character().style.left).toBe(`${(BEDSIDE_X / ROOM_W) * 100}%`);

    advance(3100);

    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    expect(fullHeight()).toBe(false);
  });

  test("falls asleep within a minute of quiet hours beginning while the panel is open", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 21, 59, 59));
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();

    advance(60 * 1000);
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();

    advance(3100);
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
  });

  test("after asking a question at night the assistant waits up for the answer before going to bed", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    const question = "Which calendar should I add it to?";
    render(<AgentPanel agent={snapshot({ state: "talking", reply: question })} weather={null} settings={settings()} />);

    advance(question.length * 60 + 100);
    expect(screen.queryByText(question)).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is waiting for an answer" })).toBeTruthy();

    advance(9000);
    expect(screen.getByRole("img", { name: "Assistant is waiting for an answer" })).toBeTruthy();

    advance(1100);
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();
  });

  test.each([false, true])("a reply that isn't a question doesn't wait for a follow-up (spoken: %s)", (spoken) => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    const reply = "The kitchen lights are off.";
    render(<AgentPanel agent={snapshot({ state: "talking", reply, spoken })} weather={null} settings={settings()} />);

    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();
  });

  test("an answer while waiting is handled as a new turn", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    const question = "Which calendar?";
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "talking", reply: question })} weather={null} settings={settings()} />,
    );
    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is waiting for an answer" })).toBeTruthy();

    rerender(
      <AgentPanel
        agent={snapshot({ state: "thinking", heard: "the family one", at: new Date().toISOString() })}
        weather={null}
        settings={settings()}
      />,
    );
    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
  });

  test("opening the display during quiet hours finds the assistant already asleep", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
  });

  test("getting into bed is immediate, not a slide across the bed", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 21, 59, 59));
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    advance(60 * 1000);
    advance(3100);

    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    expect(character().classList.contains("no-walk")).toBe(true);
  });

  test("woken in bed, the assistant gets up at the bedside and walks from there", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    const { rerender } = render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);

    rerender(<AgentPanel agent={snapshot({ state: "thinking" })} weather={null} settings={settings()} />);

    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
    expect(fullHeight()).toBe(true);
    expect(character().style.left).toBe(`${(BEDSIDE_X / ROOM_W) * 100}%`);
    expect(character().classList.contains("no-walk")).toBe(true);

    advance(100);

    expect(character().style.left).not.toBe(`${(BEDSIDE_X / ROOM_W) * 100}%`);
    expect(character().classList.contains("no-walk")).toBe(false);
  });

  test("woken while walking to bed, the assistant answers instead of getting into bed", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 21, 59, 59));
    const { rerender } = render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    advance(60 * 1000);
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();

    rerender(<AgentPanel agent={snapshot({ state: "thinking" })} weather={null} settings={settings()} />);
    advance(3100);

    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
  });

  test("shows an ellipsis bubble while thinking", () => {
    render(
      <AgentPanel agent={snapshot({ state: "thinking", reply: "stale" })} weather={null} settings={settings()} />,
    );
    expect(screen.getByText("…")).toBeTruthy();
    expect(screen.queryByText("stale")).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
  });

  test("walks to the window and looks out while checking the weather", () => {
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "thinking", heard: "is it raining?" })} weather={null} settings={settings()} />,
    );
    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();

    rerender(
      <AgentPanel
        agent={snapshot({ state: "thinking", heard: "is it raining?", tool: "get_weather" })}
        weather={null}
        settings={settings()}
      />,
    );

    expect(screen.getByRole("img", { name: "Assistant is looking out the window" })).toBeTruthy();
  });

  test("answers from the window after looking out, then wanders away once done talking", () => {
    const windowLeft = `${(LOOKOUT_X / ROOM_W) * 100}%`;
    const position = () => (document.querySelector(".agent-character") as HTMLElement).style.left;
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "thinking", tool: "get_weather" })} weather={null} settings={settings()} />,
    );
    expect(position()).toBe(windowLeft);

    rerender(
      <AgentPanel agent={snapshot({ state: "talking", reply: "It's raining." })} weather={null} settings={settings()} />,
    );
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    expect(position()).toBe(windowLeft);

    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
    expect(position()).not.toBe(windowLeft);
  });

  test.each([
    [new Date(2026, 6, 15, 9, 3), "reading"],
    [new Date(2026, 6, 15, 7, 33), "playing a video game"],
    [new Date(2026, 6, 15, 7, 17), "painting"],
    [new Date(2026, 6, 15, 7, 3), "playing the guitar"],
    [new Date(2026, 6, 15, 11, 15), "cheering Biscuit on"],
  ])("keeps busy with a hobby: at %s he is %s", (now, doing) => {
    vi.setSystemTime(now);
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.getByRole("img", { name: `Assistant is ${doing}` })).toBeTruthy();
  });

  const BISCUIT_LABEL = {
    nap: "napping in her nest",
    wheel: "running on her wheel",
    eat: "eating",
    drink: "drinking",
    groom: "washing her face",
    peek: "looking out at the room",
    dig: "digging in her bedding",
  };

  test.each(biscuitFixture.filter((row) => !row.quietStart))("says what Biscuit is doing: $name", ({ at, biscuit }) => {
    const [y, mo, d, h, mi] = at.split(/[-T:]/).map(Number);
    vi.setSystemTime(new Date(y, mo - 1, d, h, mi));
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.getByRole("group", { name: `Biscuit is ${BISCUIT_LABEL[biscuit as keyof typeof BISCUIT_LABEL]}` })).toBeTruthy();
  });

  test("goes back to his hobby where he left it after answering", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 9, 3));
    const position = () => character().style.left;
    const { rerender } = render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    const reading = position();

    rerender(<AgentPanel agent={snapshot({ state: "talking", reply: "Hi!" })} weather={null} settings={settings()} />);
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    expect(position()).toBe(reading);

    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is reading" })).toBeTruthy();
    expect(position()).toBe(reading);
  });

  test("walks over to his next hobby before starting it", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 9, 14, 30));
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} />);
    expect(screen.getByRole("img", { name: "Assistant is reading" })).toBeTruthy();
    const reading = character().style.left;

    advance(60 * 1000);
    expect(character().style.left).not.toBe(reading);
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();

    advance(3100);
    expect(screen.getByRole("img", { name: "Assistant is playing a video game" })).toBeTruthy();
  });

  test("goes back to his hobby after looking out the window", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 9, 3));
    const { rerender } = render(
      <AgentPanel agent={snapshot({ state: "thinking", tool: "get_weather" })} weather={null} settings={settings()} />,
    );
    rerender(<AgentPanel agent={snapshot({ state: "talking", reply: "Sunny." })} weather={null} settings={settings()} />);

    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
    advance(3100);
    expect(screen.getByRole("img", { name: "Assistant is reading" })).toBeTruthy();
  });

  test("looks confused on error and shows the apology", () => {
    render(
      <AgentPanel
        agent={snapshot({ state: "error", reply: "I'm not set up yet." })}
        weather={null}
        settings={settings()}
      />,
    );
    expect(screen.getByRole("img", { name: "Assistant is confused" })).toBeTruthy();
    expect(screen.getByText("I'm not set up yet.")).toBeTruthy();
  });

  test("recovers from an error once the apology has been shown", () => {
    render(
      <AgentPanel
        agent={snapshot({ state: "error", reply: "I'm not set up yet." })}
        weather={null}
        settings={settings()}
      />,
    );
    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
    expect(screen.queryByText("I'm not set up yet.")).toBeNull();
  });

  test("an error from before the page loaded is not shown", () => {
    const longAgo = new Date(Date.now() - 60 * 60 * 1000).toISOString();
    render(
      <AgentPanel
        agent={snapshot({ state: "error", reply: "Something broke.", at: longAgo })}
        weather={null}
        settings={settings()}
      />,
    );
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
    expect(screen.queryByText("Something broke.")).toBeNull();
  });

  test("offers no way to type when text input is disabled", () => {
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings({ textInputEnabled: false })} />);
    expect(screen.queryByRole("button", { name: "Talk to assistant" })).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  test("tapping the assistant opens a text input when enabled", () => {
    render(<AgentPanel agent={snapshot()} weather={null} settings={settings({ textInputEnabled: true })} />);
    expect(screen.queryByRole("textbox")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Talk to assistant" }));

    expect(screen.getByRole("textbox")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Send" })).toBeTruthy();
  });

  test("submitting sends the typed text and closes the input", async () => {
    const sent: string[] = [];
    const onSend = async (text: string) => {
      sent.push(text);
    };
    render(
      <AgentPanel
        agent={snapshot()}
        weather={null}
        settings={settings({ textInputEnabled: true })}
        onSend={onSend}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Talk to assistant" }));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "what's for dinner?" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
    });

    expect(sent).toEqual(["what's for dinner?"]);
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  function openInput(onSend: (text: string) => Promise<void>) {
    render(
      <AgentPanel agent={snapshot()} weather={null} settings={settings({ textInputEnabled: true })} onSend={onSend} />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Talk to assistant" }));
  }

  test("pressing Enter submits the typed text", async () => {
    const sent: string[] = [];
    openInput(async (text) => {
      sent.push(text);
    });

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "turn on the lights" } });
    await act(async () => {
      fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" });
    });

    expect(sent).toEqual(["turn on the lights"]);
  });

  test("a whitespace-only message is not sent", async () => {
    const sent: string[] = [];
    openInput(async (text) => {
      sent.push(text);
    });

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "   " } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
    });

    expect(sent).toEqual([]);
  });

  test("a send that cannot reach the server shows a confused apology, then returns to idle", async () => {
    const apology = "I couldn't reach the server. Try again.";
    openInput(async () => {
      throw new Error("network down");
    });

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "hello?" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
    });

    expect(screen.getByRole("img", { name: "Assistant is confused" })).toBeTruthy();
    expect(screen.getByText(apology)).toBeTruthy();

    advance(apology.length * 60 - 100);
    expect(screen.getByText(apology)).toBeTruthy();

    advance(200);
    expect(screen.queryByText(apology)).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
  });
});

describe("AgentPanel invented hobbies", () => {
  const juggling: InventedHobby = {
    id: "i1",
    name: "Juggling",
    doing: "juggling three beanbags",
    posture: "stand",
    spot: "middle",
    palette: { "1": "#123456", "2": "#abcdef" },
    frames: [
      ["..11....22..", "..11....22..", "............", ".....11.....", ".....11.....", ...Array(5).fill("............")],
      [".....11.....", ".....11.....", "............", "..11....22..", "..11....22..", ...Array(5).fill("............")],
    ],
    created: "2026-07-14T03:00:00Z",
  };

  const character = () => document.querySelector(".agent-character") as HTMLElement;
  const at = (x: number) => `${(x / ROOM_W) * 100}%`;

  // The first quarter hour of the day the schedule gives the invented hobby,
  // straight after a drawn hobby elsewhere in the room.
  function quarterOf(invented: string[]): Date {
    const activity = (d: Date) => sceneFor({ now: d, weather: null, agentState: "idle", quietStart: "22:00", quietEnd: "07:00", invented }).activity;
    for (let minute = 7 * 60 + 15; minute < 22 * 60; minute += 15) {
      const start = new Date(2026, 6, 15, 0, minute);
      const before = activity(new Date(start.getTime() - 60 * 1000));
      if (activity(start) === invented[invented.length - 1] && ["read", "game", "paint", "music"].includes(String(before))) {
        return start;
      }
    }
    throw new Error("the schedule never gives the invented hobby");
  }

  function renderPanel(hobbies: InventedHobby[]) {
    return render(<AgentPanel agent={snapshot()} weather={null} settings={settings()} invented={hobbies} />);
  }

  test("does an invented hobby when the schedule gives it", () => {
    vi.setSystemTime(new Date(quarterOf(["i1"]).getTime() + 3 * 60 * 1000));
    renderPanel([juggling]);
    expect(screen.getByRole("img", { name: "Assistant is juggling three beanbags" })).toBeTruthy();
    expect(character().style.left).toBe(at(INVENTED_X.middle));
  });

  test("walks to the invented hobby's spot before taking it up", () => {
    vi.setSystemTime(new Date(quarterOf(["i1"]).getTime() - 30 * 1000));
    renderPanel([juggling]);

    advance(60 * 1000);
    expect(character().style.left).toBe(at(INVENTED_X.middle));
    expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();

    advance(3100);
    expect(screen.getByRole("img", { name: "Assistant is juggling three beanbags" })).toBeTruthy();
  });

  test("draws the invented prop in its own colours", () => {
    vi.setSystemTime(new Date(quarterOf(["i1"]).getTime() + 3 * 60 * 1000));
    renderPanel([juggling]);
    const fills = Array.from(screen.getByRole("img").querySelectorAll("rect")).map((r) => r.getAttribute("fill"));
    expect(fills).toContain("#123456");
    expect(fills).toContain("#abcdef");
  });

  test("sits on the rug for a sitting hobby", () => {
    vi.setSystemTime(new Date(quarterOf(["i1"]).getTime() + 3 * 60 * 1000));
    renderPanel([{ ...juggling, posture: "sit", spot: "rug" }]);
    expect(screen.getByRole("img", { name: "Assistant is juggling three beanbags" }).getAttribute("viewBox")).toBe("0 0 16 25");
    expect(character().style.left).toBe(at(INVENTED_X.rug));
  });

  test("a newly invented hobby joins the rotation without reloading", () => {
    const start = quarterOf(["i1"]);
    vi.setSystemTime(new Date(start.getTime() + 3 * 60 * 1000));
    const { rerender } = renderPanel([]);
    expect(screen.queryByRole("img", { name: "Assistant is juggling three beanbags" })).toBeNull();

    rerender(<AgentPanel agent={snapshot()} weather={null} settings={settings()} invented={[juggling]} />);
    advance(3100);

    expect(screen.getByRole("img", { name: "Assistant is juggling three beanbags" })).toBeTruthy();
  });
});

describe("AgentPanel team jersey", () => {
  const leafsWin = (start: Date): TeamGame => ({
    sport: "hockey",
    abbr: "TOR",
    name: "Toronto Maple Leafs",
    start: start.toISOString(),
    final: true,
    teamScore: 4,
    opponentScore: 2,
  });
  const fillsOf = () => Array.from(screen.getByRole("img").querySelectorAll("rect")).map((r) => r.getAttribute("fill"));

  test("Ziggy wears the jersey in the team's colours the day after it won", () => {
    render(
      <AgentPanel agent={null} weather={null} settings={settings()} teamGames={[leafsWin(new Date(2026, 6, 14, 19, 0))]} />,
    );
    const colours = jerseyColours("hockey", "TOR");
    expect(fillsOf()).toContain(colours.body);
    expect(fillsOf()).toContain(colours.trim);
  });

  test("Ziggy is back in his season outfit once the win is two days old", () => {
    render(
      <AgentPanel agent={null} weather={null} settings={settings()} teamGames={[leafsWin(new Date(2026, 6, 13, 19, 0))]} />,
    );
    expect(fillsOf()).not.toContain(jerseyColours("hockey", "TOR").body);
  });
});

describe("AgentPanel with the kitchen lights off", () => {
  const luminance = (hex: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const fills = (selector: string) =>
    Array.from(screen.getByRole("region", { name: "Assistant" }).querySelectorAll(`${selector} rect`)).map(
      (r) => r.getAttribute("fill")!,
    );
  const roomFills = () => fills(".agent-room-sprite");
  const ziggyFills = () => fills(".agent-character");
  const panel = (roomDark: boolean, over: Partial<Parameters<typeof AgentPanel>[0]> = {}) => (
    <AgentPanel agent={null} weather={null} settings={settings()} roomDark={roomDark} {...over} />
  );

  test("the room says whether it is lit or dark", () => {
    const { rerender } = render(panel(false));
    expect(screen.getByRole("group", { name: "Room is lit" })).toBeTruthy();

    rerender(panel(true));

    expect(screen.getByRole("group", { name: "Room is dark" })).toBeTruthy();
    expect(screen.queryByRole("group", { name: "Room is lit" })).toBeNull();
  });

  test("the room is lit when nothing says otherwise", () => {
    render(<AgentPanel agent={null} weather={null} settings={settings()} />);
    expect(screen.getByRole("group", { name: "Room is lit" })).toBeTruthy();
  });

  test("the walls and floor are darker but the window keeps its sky", () => {
    const { rerender } = render(panel(false));
    const litFills = roomFills();
    rerender(panel(true));
    const darkFills = roomFills();

    // The lamp's glow comes after the room's own shapes.
    expect(darkFills.length).toBeGreaterThanOrEqual(litFills.length);
    expect(luminance(darkFills[0])).toBeLessThan(luminance(litFills[0]) / 1.5);
    const day = "#7cc8f5";
    expect(litFills).toContain(day);
    expect(darkFills).toContain(day);
  });

  test("Ziggy is dimmed less than the room, so he stays easy to see", () => {
    const { rerender } = render(panel(false));
    const litZiggy = ziggyFills();
    const litWall = roomFills()[0];
    rerender(panel(true));
    const darkZiggy = ziggyFills();
    const darkWall = roomFills()[0];

    expect(darkZiggy).toHaveLength(litZiggy.length);
    const skin = litZiggy.indexOf("#f4c9a3");
    expect(skin).toBeGreaterThanOrEqual(0);
    const kept = luminance(darkZiggy[skin]) / luminance(litZiggy[skin]);
    const wallKept = luminance(darkWall) / luminance(litWall);
    expect(kept).toBeLessThan(1);
    expect(kept).toBeGreaterThan(wallKept * 1.5);
    expect(luminance(darkZiggy[skin])).toBeGreaterThan(luminance(darkWall) * 1.5);
  });

  test("Ziggy keeps doing what he was doing, and the speech bubble is as it was", () => {
    const talking = snapshot({ state: "talking", reply: "It's dark in here." });
    const { rerender } = render(panel(false, { agent: talking }));
    rerender(panel(true, { agent: talking }));

    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    const bubble = screen.getByText("It's dark in here.");
    expect(bubble.getAttribute("style")).toBeNull();
  });

  test("asleep in bed the room is dark with the kitchen lights on or off, and the z z z is as it was", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 23, 30));
    const { rerender } = render(panel(false));
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    expect(screen.getByRole("group", { name: "Room is dark" })).toBeTruthy();

    rerender(panel(true));
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    expect(screen.getByRole("group", { name: "Room is dark" })).toBeTruthy();
    expect(screen.getByText("z z z").getAttribute("style")).toBeNull();

    vi.setSystemTime(new Date(2026, 6, 15, 12, 6));
    advance(60 * 1000);
    expect(screen.queryByRole("img", { name: "Assistant is sleeping" })).toBeNull();
    expect(screen.getByRole("group", { name: "Room is dark" })).toBeTruthy();
  });
});

describe("AgentPanel room light and lamp", () => {
  const NIGHT = new Date(2026, 6, 15, 23, 30);
  const lights = { "lights off": true, "lights on": false, "not configured": undefined } as const;
  const lamp = (state: "on" | "off") => screen.queryByRole("group", { name: `Lamp is ${state}` });
  const room = (state: "lit" | "dark") => screen.queryByRole("group", { name: `Room is ${state}` });
  const luminance = (hex: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const wall = () => document.querySelector(".agent-room-sprite rect")!.getAttribute("fill")!;
  // The brightest colour in Ziggy's sprite: his head is drawn whether he is up or in bed.
  const brightest = () =>
    Math.max(...Array.from(document.querySelectorAll(".agent-character rect")).map((r) => luminance(r.getAttribute("fill")!)));

  describe.each(Object.entries(lights))("with the kitchen lights %s", (_name, roomDark) => {
    test("asleep in bed: dark room, lamp off", () => {
      vi.setSystemTime(NIGHT);
      render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark={roomDark} />);
      expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
      expect(room("dark")).toBeTruthy();
      expect(lamp("off")).toBeTruthy();
    });

    test("woken in his sleep to answer: dark room, lamp on", () => {
      vi.setSystemTime(NIGHT);
      const { rerender } = render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark={roomDark} />);
      rerender(
        <AgentPanel agent={snapshot({ state: "thinking" })} weather={null} settings={settings()} roomDark={roomDark} />,
      );
      expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
      expect(room("dark")).toBeTruthy();
      expect(lamp("on")).toBeTruthy();
    });

    test("awake: lit with the lamp off when the lights are on or not configured, dark with the lamp on when they are off", () => {
      render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark={roomDark} />);
      expect(screen.getByRole("img", { name: "Assistant is idle" })).toBeTruthy();
      expect(room(roomDark ? "dark" : "lit")).toBeTruthy();
      expect(lamp(roomDark ? "on" : "off")).toBeTruthy();
    });
  });

  test("he keeps the lamp on while he is up at night, until he is back in bed", () => {
    vi.setSystemTime(NIGHT);
    const { rerender } = render(<AgentPanel agent={null} weather={null} settings={settings()} />);
    rerender(<AgentPanel agent={snapshot({ state: "talking", reply: "Hi." })} weather={null} settings={settings()} />);
    expect(lamp("on")).toBeTruthy();

    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is going to bed" })).toBeTruthy();
    expect(lamp("on")).toBeTruthy();
    expect(room("dark")).toBeTruthy();

    advance(3100);
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    expect(lamp("off")).toBeTruthy();
    expect(room("dark")).toBeTruthy();
  });

  test("waiting for an answer at night keeps the lamp on", () => {
    vi.setSystemTime(NIGHT);
    const { rerender } = render(<AgentPanel agent={null} weather={null} settings={settings()} />);
    rerender(<AgentPanel agent={snapshot({ state: "talking", reply: "Which one?" })} weather={null} settings={settings()} />);
    advance(2100);
    expect(screen.getByRole("img", { name: "Assistant is waiting for an answer" })).toBeTruthy();
    expect(lamp("on")).toBeTruthy();
  });

  test("the lamp lights the room: lighter than asleep in the dark, darker than a lit room", () => {
    const { rerender } = render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark={false} />);
    const litWall = luminance(wall());
    rerender(<AgentPanel agent={null} weather={null} settings={settings()} roomDark />);
    const lampWall = luminance(wall());

    cleanup();
    vi.setSystemTime(NIGHT);
    render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark />);
    const sleepWall = luminance(wall());

    expect(lampWall).toBeLessThan(litWall);
    expect(lampWall).toBeGreaterThan(sleepWall * 1.5);
  });

  test("Ziggy is tinted less with the lamp on than asleep in the dark, and still more than in a lit room", () => {
    render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark />);
    const withLamp = brightest();

    cleanup();
    render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark={false} />);
    const lit = brightest();

    cleanup();
    vi.setSystemTime(NIGHT);
    render(<AgentPanel agent={null} weather={null} settings={settings()} roomDark />);
    expect(screen.getByRole("img", { name: "Assistant is sleeping" })).toBeTruthy();
    const asleep = brightest();

    expect(withLamp).toBeLessThan(lit);
    expect(withLamp).toBeGreaterThan(asleep);
  });
});

describe("AgentPanel window", () => {
  const SUN = "#ffd84a";
  const TRUNK = "#6b4528";
  const noon = () => new Date(2026, 6, 15, 12, 0);
  // A place whose local mean time is the clock's, so that noon is high in the sky wherever the tests run.
  const place = () => ({ latitude: 45, longitude: -noon().getTimezoneOffset() / 4 });

  function weather(code: number, windSpeed: number, solar?: number): WeatherSnapshot {
    return {
      updatedAt: noon().toISOString(),
      units: "metric",
      timezone: "UTC",
      current: {
        time: "2026-07-15T12:00",
        temperatureC: 20,
        apparentC: 20,
        humidity: 50,
        windSpeed,
        weatherCode: code,
        isDay: true,
        precipitation: 0,
      },
      daily: [
        {
          date: "2026-07-15",
          maxC: 22,
          minC: 12,
          weatherCode: code,
          sunrise: "2026-07-15T05:00",
          sunset: "2026-07-15T21:00",
          precipMM: 0,
          windSpeedMax: windSpeed,
        },
      ],
      station:
        solar === undefined
          ? null
          : {
              updatedAt: noon().toISOString(),
              hasOutdoor: true,
              hasIndoor: false,
              indoorTempC: 0,
              indoorHumidity: 0,
              pressureHPa: 1013,
              windGust: 0,
              windDirection: 0,
              hasSolar: true,
              solarWM2: solar,
              hasRain: false,
              rainRate: 0,
              rainEvent: 0,
              rainDaily: 0,
              rainWeekly: 0,
              rainMonthly: 0,
              rainYearly: 0,
            },
    };
  }

  const clearSky = () => {
    const { latitude, longitude } = place();
    return clearSkyIrradiance(solarElevation(noon(), latitude, longitude));
  };
  const drawn = (container: HTMLElement, fill: string) => container.querySelectorAll(`rect[fill="${fill}"]`);

  beforeEach(() => {
    vi.setSystemTime(noon());
  });

  test("the sun shines in the window when the station's solar reading says the sky is clear, though Open-Meteo says overcast", () => {
    const { container } = render(
      <AgentPanel agent={null} weather={weather(3, 5, clearSky())} location={place()} settings={settings()} />,
    );
    expect(drawn(container, SUN).length).toBeGreaterThan(0);
  });

  test("the sun is hidden when the station's solar reading says the sky is dark", () => {
    const { container } = render(
      <AgentPanel agent={null} weather={weather(0, 5, 0)} location={place()} settings={settings()} />,
    );
    expect(drawn(container, SUN)).toHaveLength(0);
  });

  test("without a location Open-Meteo decides", () => {
    const { container } = render(<AgentPanel agent={null} weather={weather(3, 5, clearSky())} settings={settings()} />);
    expect(drawn(container, SUN)).toHaveLength(0);
  });

  const trunkPositions = (container: HTMLElement) =>
    Array.from(drawn(container, TRUNK), (r) => `${r.getAttribute("x")},${r.getAttribute("y")}`).join(" ");

  test("the tree in the window sways in a strong wind", () => {
    const { container } = render(<AgentPanel agent={null} weather={weather(0, 70)} settings={settings()} />);
    const seen = new Set<string>();
    for (let i = 0; i < 20; i++) {
      seen.add(trunkPositions(container));
      advance(200);
    }
    expect(seen.size).toBeGreaterThan(1);
  });

  test("the tree in the window stands still in calm air", () => {
    const { container } = render(<AgentPanel agent={null} weather={weather(0, 2)} settings={settings()} />);
    const seen = new Set<string>();
    for (let i = 0; i < 20; i++) {
      seen.add(trunkPositions(container));
      advance(200);
    }
    expect(seen.size).toBe(1);
    expect(drawn(container, TRUNK).length).toBeGreaterThan(0);
  });
});
