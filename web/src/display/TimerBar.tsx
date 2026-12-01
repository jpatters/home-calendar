import { useEffect, useState } from "react";
import type { Timer } from "../types";
import type { LiveTimers } from "../useLiveData";

interface Props {
  timers: LiveTimers;
  /** Called when an ended timer is tapped. */
  onDismiss: (id: string) => void;
}

// How many characters of a label or message fit in the footer.
const MAX_NAME = 18;

// How long the server shows a timer after it ended (timers.ShowEndedFor),
// and the extra time the display waits before it hides one on its own.
const SHOW_ENDED_MS = 5 * 60_000;
const HIDE_MARGIN_MS = 5_000;

// A timer is done once it has ended or its due time has passed by the
// server's clock, so a lost "ended" frame still shows it as done.
function isDone(t: Timer, serverNow: number): boolean {
  return Boolean(t.ended) || Date.parse(t.due) <= serverNow;
}

// A done timer is hidden once the server's show period (plus a margin) is
// over since it ended, or was due when it never got an "ended" frame, so a
// lost "removed" frame doesn't leave it on the display.
function isOver(t: Timer, serverNow: number): boolean {
  if (!isDone(t, serverNow)) return false;
  const endedAt = Date.parse(t.ended ?? t.due);
  return serverNow >= endedAt + SHOW_ENDED_MS + HIDE_MARGIN_MS;
}

function timerName(t: Timer): string {
  const name = t.label || t.message || "Timer";
  return name.length > MAX_NAME ? `${name.slice(0, MAX_NAME - 1).trimEnd()}…` : name;
}

// m:ss, or h:mm:ss from an hour, of the time left, rounded up to the second.
function formatLeft(ms: number): string {
  const secs = Math.max(0, Math.ceil(ms / 1000));
  const h = Math.floor(secs / 3600);
  const m = Math.floor((secs % 3600) / 60);
  const s = String(secs % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

// The timers in the display's footer: a countdown for each running one, worked
// out from its due time by the server's clock on every one-second tick, and a
// pulsing "Done" for each done one that a tap dismisses. A tap on a running
// timer does nothing, so it can't be cancelled by accident. The same tick
// shows a timer as done when its due time passes and hides it when its show
// period is over, so a frame the server dropped can't leave it wrong.
export default function TimerBar({ timers, onDismiss }: Props) {
  const [, setTick] = useState(0);
  // Ended timers tapped here, hidden until the server's frame drops them.
  const [dismissed, setDismissed] = useState<string[]>([]);
  const any = timers.list.length > 0;

  useEffect(() => {
    if (!any) return;
    const id = setInterval(() => setTick((n) => n + 1), 1000);
    return () => clearInterval(id);
  }, [any]);

  const serverNow = Date.now() + timers.serverOffsetMs;
  const shown = timers.list.filter((t) => !dismissed.includes(t.id) && !isOver(t, serverNow));
  if (shown.length === 0) return null;

  return (
    <ul className="timer-bar" aria-label="Timers">
      {shown.map((t) => {
        const name = timerName(t);
        if (isDone(t, serverNow)) {
          return (
            <li key={t.id}>
              <button
                type="button"
                className="timer-chip done"
                aria-label={`${name} is done. Tap to dismiss.`}
                onClick={() => {
                  setDismissed((d) => [...d, t.id]);
                  onDismiss(t.id);
                }}
              >
                <span className="timer-name">{name}</span>
                <span className="timer-time">Done</span>
              </button>
            </li>
          );
        }
        const left = formatLeft(Date.parse(t.due) - serverNow);
        return (
          <li key={t.id} className="timer-chip" aria-label={`${name}, ${left} left`}>
            <span className="timer-name">{name}</span>
            <span className="timer-time">{left}</span>
          </li>
        );
      })}
    </ul>
  );
}
