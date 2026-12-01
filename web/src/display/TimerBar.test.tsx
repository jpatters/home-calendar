import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import Display from "./Display";
import { buildConfig, buildLive } from "./displayFixtures";
import type { Timer } from "../types";
import type { LiveData } from "../useLiveData";

vi.mock("./CalendarView", () => ({
  default: () => <div data-testid="calendar-view" />,
}));

const fetchMock = vi.fn();

beforeEach(() => {
  fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);
  vi.useFakeTimers();
  // The browser's clock runs 30 seconds behind the server's.
  vi.setSystemTime(new Date("2026-12-01T16:59:30Z"));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function timer(overrides: Partial<Timer>): Timer {
  return { id: "t1", due: "2026-12-01T17:08:00Z", created: "2026-12-01T17:00:00Z", ...overrides };
}

function liveWith(list: Timer[]): LiveData {
  return { ...buildLive(buildConfig()), timers: { list, serverOffsetMs: 30_000 } };
}

function footer() {
  return document.querySelector("footer.status-row") as HTMLElement;
}

function timerList() {
  return within(screen.getByRole("list", { name: "Timers" }));
}

describe("timers in the footer", () => {
  test("with no timers the footer is as it was", () => {
    render(<Display live={liveWith([])} />);

    expect(screen.queryByRole("list", { name: "Timers" })).toBeNull();
    expect(footer().children).toHaveLength(2);
  });

  test("count down from the due time by the server's clock, a second at a time", () => {
    render(<Display live={liveWith([timer({ label: "pasta" })])} />);

    const pasta = timerList().getByRole("listitem");
    expect(pasta.textContent).toContain("pasta");
    expect(pasta.textContent).toContain("8:00");

    act(() => vi.advanceTimersByTime(1000));
    expect(pasta.textContent).toContain("7:59");

    act(() => vi.advanceTimersByTime(7 * 60_000 + 58_000));
    expect(pasta.textContent).toContain("0:01");
  });

  test("sit between the connection indicator and the buttons", () => {
    render(<Display live={liveWith([timer({ label: "pasta" })])} />);

    const parts = Array.from(footer().children);
    expect(parts).toHaveLength(3);
    expect(parts[0].className).toBe("connection-indicator");
    expect(parts[1].getAttribute("aria-label")).toBe("Timers");
    expect(parts[2].className).toBe("status-actions");
  });

  test("a long timer shows hours, and a reminder shows its message, shortened", () => {
    render(
      <Display
        live={liveWith([
          timer({ id: "t2", message: "take out the chicken from the freezer", due: "2026-12-01T18:05:03Z" }),
          timer({ id: "t3", due: "2026-12-01T17:00:45Z" }),
        ])}
      />,
    );

    const [reminder, plain] = timerList().getAllByRole("listitem");
    expect(reminder.textContent).toContain("1:05:03");
    expect(reminder.textContent).toContain("take out the chic…");
    expect(reminder.textContent).not.toContain("freezer");
    expect(plain.textContent).toContain("Timer");
    expect(plain.textContent).toContain("0:45");
  });

  test("a timer whose end has passed by the server's clock shows as done even if the frame saying so was lost", () => {
    render(<Display live={liveWith([timer({ label: "pasta", due: "2026-12-01T17:00:02Z" })])} />);

    act(() => vi.advanceTimersByTime(1000));
    expect(timerList().getByRole("listitem").textContent).toContain("0:01");

    act(() => vi.advanceTimersByTime(1000));
    const done = timerList().getByRole("button", { name: "pasta is done. Tap to dismiss." });
    expect(done.textContent).toContain("Done");
  });

  test("an ended timer goes away once the server's five minutes are up even if the frame removing it was lost", () => {
    // It ended two minutes ago by the server's clock.
    render(<Display live={liveWith([timer({ label: "pasta", due: "2026-12-01T16:58:00Z", ended: "2026-12-01T16:58:00Z" })])} />);

    act(() => vi.advanceTimersByTime(3 * 60_000));
    expect(timerList().getByRole("button", { name: "pasta is done. Tap to dismiss." })).toBeTruthy();

    act(() => vi.advanceTimersByTime(10_000));
    expect(screen.queryByRole("list", { name: "Timers" })).toBeNull();
  });

  test("a timer whose end passed without an ended frame goes away five minutes after it was due", () => {
    render(
      <Display
        live={liveWith([
          timer({ label: "pasta", due: "2026-12-01T17:00:02Z" }),
          timer({ id: "t2", label: "eggs", due: "2026-12-01T17:20:00Z" }),
        ])}
      />,
    );

    act(() => vi.advanceTimersByTime(2000 + 5 * 60_000 - 1000));
    expect(timerList().getByRole("button", { name: "pasta is done. Tap to dismiss." })).toBeTruthy();

    act(() => vi.advanceTimersByTime(11_000));
    const left = timerList().getAllByRole("listitem");
    expect(left).toHaveLength(1);
    expect(left[0].textContent).toContain("eggs");
  });

  test("a tap on a running timer does nothing", () => {
    render(<Display live={liveWith([timer({ label: "pasta" })])} />);

    fireEvent.click(timerList().getByRole("listitem"));

    expect(timerList().queryByRole("button")).toBeNull();
    expect(timerList().getByRole("listitem").textContent).toContain("pasta");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  test("an ended timer shows as done and draws attention until it is tapped", async () => {
    const { rerender } = render(
      <Display
        live={liveWith([
          timer({ label: "pasta", ended: "2026-12-01T17:08:00Z" }),
          timer({ id: "t2", label: "eggs", due: "2026-12-01T17:10:00Z" }),
        ])}
      />,
    );

    const done = timerList().getByRole("button", { name: "pasta is done. Tap to dismiss." });
    expect(done.textContent).toContain("Done");
    expect(done.className).toContain("done");

    await act(async () => {
      fireEvent.click(done);
    });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(String(url)).toBe("/api/timers/t1");
    expect(init?.method).toBe("DELETE");
    expect(timerList().queryByRole("button")).toBeNull();
    expect(timerList().getAllByRole("listitem")).toHaveLength(1);

    // The server's frame without it follows.
    rerender(<Display live={liveWith([timer({ id: "t2", label: "eggs", due: "2026-12-01T17:10:00Z" })])} />);
    expect(timerList().getAllByRole("listitem")).toHaveLength(1);
  });

  test("an ended timer the server removes goes away", () => {
    const { rerender } = render(<Display live={liveWith([timer({ label: "pasta", ended: "2026-12-01T17:08:00Z" })])} />);

    rerender(<Display live={liveWith([])} />);

    expect(screen.queryByRole("list", { name: "Timers" })).toBeNull();
  });
});
