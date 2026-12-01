import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, renderHook } from "@testing-library/react";
import { useLiveData } from "./useLiveData";
import type { InventedHobby, ScreenCard, Timer } from "./types";

class FakeWebSocket {
  static last: FakeWebSocket | null = null;
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(public url: string) {
    FakeWebSocket.last = this;
  }
  close() {}
  receive(frame: object) {
    act(() => this.onmessage?.({ data: JSON.stringify(frame) }));
  }
}

beforeEach(() => {
  vi.stubGlobal("WebSocket", FakeWebSocket);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  FakeWebSocket.last = null;
});

const card: ScreenCard = {
  title: "White cake",
  markdown: "- flour",
  source: "https://example.com/cake",
  at: "2026-11-29T15:00:00Z",
};

function snapshot(extra: object = {}) {
  return { type: "snapshot", config: null, events: [], weather: null, ...extra };
}

describe("useLiveData screen card", () => {
  test("starts with no card", () => {
    const { result } = renderHook(() => useLiveData());
    expect(result.current.screen).toBeNull();
  });

  test("takes the card from a snapshot frame", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ screen: card }));
    expect(result.current.screen).toEqual(card);
  });

  test("a snapshot frame without a card clears it", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ screen: card }));
    FakeWebSocket.last!.receive(snapshot());
    expect(result.current.screen).toBeNull();
  });

  test("a screen frame shows a card and an empty screen frame closes it", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot());
    FakeWebSocket.last!.receive({ type: "screen", screen: card });
    expect(result.current.screen).toEqual(card);
    FakeWebSocket.last!.receive({ type: "screen" });
    expect(result.current.screen).toBeNull();
  });

  test("a reconnect whose snapshot has no card clears it", () => {
    vi.useFakeTimers();
    try {
      const { result } = renderHook(() => useLiveData());
      const first = FakeWebSocket.last!;
      first.receive(snapshot({ screen: card }));
      act(() => first.onclose?.());
      act(() => vi.advanceTimersByTime(1000));
      const second = FakeWebSocket.last!;
      expect(second).not.toBe(first);
      second.receive(snapshot());
      expect(result.current.screen).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  test("other frames leave the card alone", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ screen: card }));
    FakeWebSocket.last!.receive({ type: "agent", agent: null });
    expect(result.current.screen).toEqual(card);
  });
});

const hobby: InventedHobby = {
  id: "i1",
  name: "Juggling",
  doing: "juggling three beanbags",
  posture: "stand",
  spot: "middle",
  palette: { "1": "#d83b3b" },
  frames: [Array(10).fill("111111111111"), Array(10).fill("111111111111")],
  created: "2026-11-29T03:00:00Z",
};

describe("useLiveData invented hobbies", () => {
  test("starts with none", () => {
    const { result } = renderHook(() => useLiveData());
    expect(result.current.hobbies).toEqual([]);
  });

  test("takes the hobbies from a snapshot frame", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ hobbies: [hobby] }));
    expect(result.current.hobbies).toEqual([hobby]);
  });

  test("a hobbies frame replaces them", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ hobbies: [hobby] }));
    const second = { ...hobby, id: "i2", name: "Knitting" };
    FakeWebSocket.last!.receive({ type: "hobbies", hobbies: [hobby, second] });
    expect(result.current.hobbies).toEqual([hobby, second]);
    FakeWebSocket.last!.receive({ type: "hobbies", hobbies: [] });
    expect(result.current.hobbies).toEqual([]);
  });
});

const pasta: Timer = {
  id: "t1",
  label: "pasta",
  due: "2026-12-01T17:08:00Z",
  created: "2026-12-01T17:00:00Z",
};

describe("useLiveData timers", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  test("starts with none", () => {
    const { result } = renderHook(() => useLiveData());
    expect(result.current.timers).toEqual({ list: [], serverOffsetMs: 0 });
  });

  test("takes the timers from a snapshot frame, with how far the server's clock is ahead of this one", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-01T16:59:30Z"));
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ timers: { now: "2026-12-01T17:00:00Z", timers: [pasta] } }));
    expect(result.current.timers).toEqual({ list: [pasta], serverOffsetMs: 30_000 });
  });

  test("a timers frame replaces them, and a snapshot without timers clears them", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-01T17:01:00Z"));
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ timers: { now: "2026-12-01T17:00:00Z", timers: [pasta] } }));
    const ended = { ...pasta, ended: "2026-12-01T17:08:00Z" };
    FakeWebSocket.last!.receive({ type: "timers", timers: { now: "2026-12-01T17:08:00Z", timers: [ended] } });
    expect(result.current.timers).toEqual({ list: [ended], serverOffsetMs: 7 * 60_000 });
    FakeWebSocket.last!.receive({ type: "agent", agent: null });
    expect(result.current.timers.list).toEqual([ended]);
    FakeWebSocket.last!.receive(snapshot());
    expect(result.current.timers).toEqual({ list: [], serverOffsetMs: 0 });
  });
});

describe("useLiveData room", () => {
  test("starts lit", () => {
    const { result } = renderHook(() => useLiveData());
    expect(result.current.room).toEqual({ dark: false });
  });

  test("takes the room from a snapshot frame", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ room: { dark: true } }));
    expect(result.current.room).toEqual({ dark: true });
  });

  test("a snapshot frame without a room is lit", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ room: { dark: true } }));
    FakeWebSocket.last!.receive(snapshot());
    expect(result.current.room).toEqual({ dark: false });
  });

  test("a room frame darkens and lights the room, and other frames leave it alone", () => {
    const { result } = renderHook(() => useLiveData());
    FakeWebSocket.last!.receive(snapshot({ room: { dark: false } }));
    FakeWebSocket.last!.receive({ type: "room", room: { dark: true } });
    expect(result.current.room).toEqual({ dark: true });
    FakeWebSocket.last!.receive({ type: "agent", agent: null });
    expect(result.current.room).toEqual({ dark: true });
    FakeWebSocket.last!.receive({ type: "room", room: { dark: false } });
    expect(result.current.room).toEqual({ dark: false });
  });
});
