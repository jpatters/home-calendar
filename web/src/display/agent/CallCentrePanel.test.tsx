import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import CallCentrePanel from "./CallCentrePanel";
import type { AgentSnapshot } from "../../types";

type Settings = { textInputEnabled: boolean; quietStart: string; quietEnd: string; voiceDelayMs: number };

function settings(overrides: Partial<Settings> = {}): Settings {
  return { textInputEnabled: false, quietStart: "22:00", quietEnd: "07:00", voiceDelayMs: 0, ...overrides };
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
  vi.setSystemTime(new Date(2026, 6, 15, 8, 6));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("CallCentrePanel", () => {
  test("shows Vikram typing at his desk in the call centre when nobody needs him", () => {
    render(<CallCentrePanel agent={null} settings={settings()} />);

    expect(screen.getByRole("region", { name: "Assistant" })).toBeTruthy();
    expect(screen.getByRole("group", { name: "Call centre" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "Assistant is typing" })).toBeTruthy();
  });

  test("has other agents at their desks in the background", () => {
    render(<CallCentrePanel agent={null} settings={settings()} />);

    expect(screen.getByRole("group", { name: "Other agents at their desks" })).toBeTruthy();
  });

  test("the wall clock shows the time", () => {
    render(<CallCentrePanel agent={null} settings={settings()} />);

    expect(screen.getByRole("group", { name: "Clock shows 8:06" })).toBeTruthy();
  });

  test("thinks with a bubble while the assistant is thinking", () => {
    render(<CallCentrePanel agent={snapshot({ state: "thinking" })} settings={settings()} />);

    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
    expect(screen.getByText("…")).toBeTruthy();
  });

  test("says the reply in a bubble while talking, then goes back to typing", () => {
    render(<CallCentrePanel agent={snapshot({ state: "talking", reply: "Most certainly, sir!" })} settings={settings()} />);

    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
    expect(screen.getByText("Most certainly, sir!")).toBeTruthy();

    advance(2100);
    expect(screen.queryByText("Most certainly, sir!")).toBeNull();
    expect(screen.getByRole("img", { name: "Assistant is typing" })).toBeTruthy();
  });

  test("a spoken answer keeps thinking for the voice delay before talking", () => {
    render(
      <CallCentrePanel
        agent={snapshot({ state: "talking", reply: "One moment please.", spoken: true })}
        settings={settings({ voiceDelayMs: 1500 })}
      />,
    );

    expect(screen.getByRole("img", { name: "Assistant is thinking" })).toBeTruthy();
    advance(1600);
    expect(screen.getByRole("img", { name: "Assistant is talking" })).toBeTruthy();
  });

  test("waits for an answer after asking a question", () => {
    render(<CallCentrePanel agent={snapshot({ state: "talking", reply: "Which calendar, ma'am?" })} settings={settings()} />);

    advance(2100);

    expect(screen.getByRole("img", { name: "Assistant is waiting for an answer" })).toBeTruthy();
  });

  test("is confused, with a question mark and the apology, after an error", () => {
    render(<CallCentrePanel agent={snapshot({ state: "error", reply: "Sorry, something went wrong." })} settings={settings()} />);

    expect(screen.getByRole("img", { name: "Assistant is confused" })).toBeTruthy();
    expect(screen.getByText("?")).toBeTruthy();
    expect(screen.getByText("Sorry, something went wrong.")).toBeTruthy();
  });

  test("stays at his desk in quiet hours", () => {
    vi.setSystemTime(new Date(2026, 6, 15, 3, 0));

    render(<CallCentrePanel agent={null} settings={settings()} />);

    expect(screen.getByRole("img", { name: "Assistant is typing" })).toBeTruthy();
  });

  test("sends a typed message when typing is turned on", () => {
    const onSend = vi.fn().mockResolvedValue(undefined);
    render(<CallCentrePanel agent={null} settings={settings({ textInputEnabled: true })} onSend={onSend} />);

    fireEvent.click(screen.getByRole("button", { name: "Talk to assistant" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Message" }), { target: { value: "Is it raining?" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    expect(onSend).toHaveBeenCalledWith("Is it raining?");
  });

  test("says it couldn't reach the server when sending fails", async () => {
    const onSend = vi.fn().mockRejectedValue(new Error("offline"));
    render(<CallCentrePanel agent={null} settings={settings({ textInputEnabled: true })} onSend={onSend} />);

    fireEvent.click(screen.getByRole("button", { name: "Talk to assistant" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Message" }), { target: { value: "hello" } });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
    });

    expect(screen.getByText("I couldn't reach the server. Try again.")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Assistant is confused" })).toBeTruthy();
  });
});
