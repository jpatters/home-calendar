import { useEffect, useState } from "react";
import type { Satellite } from "../types";
import { getSatellites } from "../api";

interface Props {
  /** The connected Home Assistant's address; the devices reload when it changes. */
  homeURL: string;
  value: string;
  onChange: (entityId: string) => void;
}

// The Home Assistant voice device that says when a timer or reminder ends, or
// none. A failed load (Home Assistant restarting, say) can be retried.
export default function AnnounceDevice({ homeURL, value, onChange }: Props) {
  const [devices, setDevices] = useState<Satellite[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setDevices(null);
    setError(null);
    getSatellites().then(
      (d) => {
        if (!cancelled) setDevices(d);
      },
      (err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [homeURL, attempt]);

  // A chosen device Home Assistant no longer has stays chosen until changed,
  // rather than seem to be none while the server still uses it.
  const gone = devices && value !== "" && !devices.some((d) => d.entityId === value);

  return (
    <fieldset>
      <legend>Voice device that announces timers</legend>
      <div className="hint">
        When a timer or reminder ends, Ziggy says so out loud on this device. Without one, timers only show on the
        display.
      </div>
      {!devices && !error && <div className="hint">Loading voice devices…</div>}
      {error && (
        <div className="credential-row">
          <span className="error">{error}</span>
          <button onClick={() => setAttempt((n) => n + 1)}>Try again</button>
        </div>
      )}
      {devices && (
        <div className="form-grid">
          <label>
            <span>Voice device</span>
            <select value={value} onChange={(e) => onChange(e.target.value)}>
              <option value="">None: timers only show on the display</option>
              {devices.map((d) => (
                <option key={d.entityId} value={d.entityId}>
                  {d.name}
                </option>
              ))}
              {gone && <option value={value}>{value} (no longer offered)</option>}
            </select>
          </label>
        </div>
      )}
    </fieldset>
  );
}
