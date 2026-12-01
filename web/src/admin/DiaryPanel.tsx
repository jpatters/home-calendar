import { useEffect, useState } from "react";
import type { DiaryEntry } from "../types";
import { deleteDiaryEntry, listDiary, writeDiaryEntry } from "../api";

/** Names a diary date (YYYY-MM-DD) the way the viewer reads dates, as the day itself with no time zone shift. */
export function dayLabel(date: string): string {
  const [year, month, day] = date.split("-").map(Number);
  return new Date(year, month - 1, day).toLocaleDateString(undefined, {
    weekday: "long",
    year: "numeric",
    month: "long",
    day: "numeric",
  });
}

// Ziggy's diary. Like memories it lives outside the config, so each change goes
// to its own endpoint straight away rather than with Save.
export default function DiaryPanel() {
  const [entries, setEntries] = useState<DiaryEntry[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [writing, setWriting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    listDiary().then(
      (list) => {
        if (!cancelled) setEntries(list);
      },
      () => {
        if (!cancelled) setLoadFailed(true);
      },
    );
    return () => {
      cancelled = true;
    };
  }, []);

  const run = async (request: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await request();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const remove = (date: string) =>
    run(async () => {
      await deleteDiaryEntry(date);
      setEntries((list) => (list ?? []).filter((e) => e.date !== date));
    });

  // The server keeps at most 90 entries, so the list is reloaded.
  const write = () => {
    setWriting(true);
    return run(async () => {
      const added = await writeDiaryEntry();
      const fresh = await listDiary().catch(() => null);
      setEntries((list) => fresh ?? [added, ...(list ?? [])]);
    }).finally(() => setWriting(false));
  };

  return (
    <div className="panel">
      <div className="panel-header">
        <h2>Diary</h2>
      </div>
      <div className="hint">
        Each night, during quiet hours, Ziggy writes a few lines about his day, who he talked to and what about, and a
        line that goes on with a little story about Biscuit. He reads it back when someone asks what he did today or
        yesterday. It is kept for 90 days and is only shown here.
      </div>
      {loadFailed && <div className="error">Couldn't load Ziggy's diary.</div>}
      {entries && entries.length === 0 && <div className="hint">Ziggy hasn't written any diary entries yet.</div>}
      {entries && entries.length > 0 && (
        <ul className="hobby-list">
          {entries.map((e) => (
            <li key={e.date}>
              <div className="hobby-details">
                <h3>{dayLabel(e.date)}</h3>
                <div>{e.text}</div>
                <div className="hint">{e.biscuit}</div>
              </div>
              <button className="danger" disabled={busy} onClick={() => void remove(e.date)}>
                Delete
              </button>
            </li>
          ))}
        </ul>
      )}
      {entries && (
        <div className="hobby-invent">
          <button disabled={busy} onClick={() => void write()}>
            {writing ? "Writing…" : "Write today's entry now"}
          </button>
          {writing && <span className="hint">Ziggy is writing. This can take a few minutes.</span>}
        </div>
      )}
      {error && <div className="error">{error}</div>}
    </div>
  );
}
