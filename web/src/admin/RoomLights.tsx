import { useEffect, useState } from "react";
import type { RoomLight } from "../types";
import { getRoomLights } from "../api";

interface Props {
  /** The connected Home Assistant's address; the lights reload when it changes. */
  homeURL: string;
  value: string[];
  onChange: (ids: string[]) => void;
}

// The Home Assistant lights and switches, ticked for the ones that light
// Ziggy's room: it is dark on the display when they are all off. A failed load
// (Home Assistant restarting, say) can be retried.
export default function RoomLights({ homeURL, value, onChange }: Props) {
  const [lights, setLights] = useState<RoomLight[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setLights(null);
    setError(null);
    getRoomLights().then(
      (l) => {
        if (!cancelled) setLights(l);
      },
      (err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [homeURL, attempt]);

  const toggle = (id: string, on: boolean) =>
    onChange(on ? [...value, id] : value.filter((v) => v !== id));

  // A chosen light Home Assistant no longer offers (un-exposed or deleted)
  // still counts, so it stays on the list to be unticked.
  const gone = lights ? value.filter((id) => !lights.some((l) => l.entityId === id)) : [];

  return (
    <fieldset>
      <legend>Lights that light Ziggy's room</legend>
      <div className="hint">
        Ziggy's room on the display is dark when every light ticked here is off, and lit when one is on. Only lights
        and switches exposed to Assist in Home Assistant are listed.
      </div>
      {!lights && !error && <div className="hint">Loading lights…</div>}
      {error && (
        <div className="credential-row">
          <span className="error">{error}</span>
          <button onClick={() => setAttempt((n) => n + 1)}>Try again</button>
        </div>
      )}
      {lights?.length === 0 && gone.length === 0 && (
        <div className="hint">Home Assistant has no lights or switches exposed to Assist.</div>
      )}
      {lights?.map((l) => (
        <label key={l.entityId} className="toggle">
          <input type="checkbox" checked={value.includes(l.entityId)} onChange={(e) => toggle(l.entityId, e.target.checked)} />
          {l.area ? `${l.name} (${l.area})` : l.name}
        </label>
      ))}
      {gone.map((id) => (
        <label key={id} className="toggle">
          <input type="checkbox" checked onChange={(e) => toggle(id, e.target.checked)} />
          {id} (no longer offered)
        </label>
      ))}
    </fieldset>
  );
}
