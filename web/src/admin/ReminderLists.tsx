import { useEffect, useState } from "react";
import type { ReminderList } from "../types";
import { getReminderLists } from "../api";

interface Props {
  /** The connected Mac's address; the lists reload when it changes. */
  macURL: string;
  value: string[];
  onChange: (ids: string[]) => void;
}

// The Mac's Reminders lists, ticked for the ones Ziggy may read and change.
export default function ReminderLists({ macURL, value, onChange }: Props) {
  const [lists, setLists] = useState<ReminderList[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLists(null);
    setError(null);
    getReminderLists().then(
      (l) => {
        if (!cancelled) setLists(l);
      },
      (err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [macURL]);

  const toggle = (id: string, on: boolean) =>
    onChange(on ? [...value, id] : value.filter((v) => v !== id));

  return (
    <fieldset>
      <legend>Lists Ziggy can use</legend>
      {error && <div className="error">{error}</div>}
      {lists?.length === 0 && <div className="hint">The Mac has no Reminders lists.</div>}
      {lists?.map((l) => (
        <label key={l.id} className="toggle">
          <input type="checkbox" checked={value.includes(l.id)} onChange={(e) => toggle(l.id, e.target.checked)} />
          {l.title}
        </label>
      ))}
    </fieldset>
  );
}
