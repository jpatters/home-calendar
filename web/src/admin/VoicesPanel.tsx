import { useEffect, useState } from "react";
import type { Calendar, Voice } from "../types";
import { deleteVoice, getConfig, listVoices, mergeVoice, renameVoice, setVoiceCalendars, voiceClipUrl } from "../api";

/** The server's limit on a name's length. */
const MAX_NAME_LENGTH = 40;

function label(v: Voice): string {
  return v.name || `Unnamed voice ${v.id}`;
}

function lastHeard(iso: string): string {
  return new Date(iso).toLocaleString([], {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

/** The voice's calendar ids with id added or removed; ids of calendars no longer configured are dropped. */
function toggled(v: Voice, configured: Calendar[], id: string, on: boolean): string[] {
  const own = v.calendars.filter((c) => c !== id && configured.some((k) => k.id === c));
  return on ? [...own, id] : own;
}

// The voices Ziggy has learned. Like memories they live outside the config, so
// each change goes to its own endpoint straight away rather than with Save.
export default function VoicesPanel() {
  const [voices, setVoices] = useState<Voice[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  // The configured calendars a person can have; none if the config can't be read.
  const [calendars, setCalendars] = useState<Calendar[]>([]);
  const [names, setNames] = useState<Record<string, string>>({});
  const [targets, setTargets] = useState<Record<string, string>>({});
  const [confirming, setConfirming] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    listVoices().then(
      (list) => {
        if (!cancelled) setVoices(list);
      },
      () => {
        if (!cancelled) setLoadFailed(true);
      },
    );
    getConfig().then(
      (c) => {
        if (!cancelled) setCalendars(c.calendars);
      },
      () => {},
    );
    return () => {
      cancelled = true;
    };
  }, []);

  // Renames and merges can fold one voice into another, and Ziggy may learn or
  // name voices while the page is open, so the list is reloaded after every
  // change, successful or not. Unsaved edits are kept for voices still listed,
  // and a refused edit stays so it can be fixed.
  const run = async (id: string, request: () => Promise<unknown>) => {
    setBusy(true);
    setError(null);
    setConfirming(null);
    let done = true;
    try {
      await request();
    } catch (err) {
      done = false;
      setError(err instanceof Error ? err.message : String(err));
    }
    const fresh = await listVoices().catch(() => null);
    if (fresh) {
      const keep = <T,>(d: Record<string, T>) =>
        Object.fromEntries(
          Object.entries(d).filter(([k]) => !(done && k === id) && fresh.some((v) => v.id === k)),
        );
      setVoices(fresh);
      setNames(keep);
      setTargets(keep);
    }
    setBusy(false);
  };

  return (
    <div className="panel">
      <div className="panel-header">
        <h2>Voices</h2>
      </div>
      <div className="hint">
        Ziggy learns voices as people talk to him. Name a voice so he knows who it is, and merge two voices that are
        the same person.
      </div>
      {loadFailed && <div className="error">Couldn't load Ziggy's voices.</div>}
      {voices && voices.length === 0 && <div className="hint">Ziggy hasn't heard anyone yet.</div>}
      {voices && voices.length > 0 && (
        <ul className="voice-list">
          {voices.map((v) => {
            const name = names[v.id] ?? v.name;
            const renamed = name.trim() !== v.name && name.trim() !== "";
            const target = targets[v.id] ?? "";
            return (
              <li key={v.id} aria-label={label(v)}>
                <div className="voice-heading">
                  <strong>{label(v)}</strong>
                  <span>{v.heard === 1 ? "Heard 1 time" : `Heard ${v.heard} times`}</span>
                  <span>Last heard {lastHeard(v.lastHeard)}</span>
                </div>
                {v.clips.length > 0 && (
                  <div className="voice-clips">
                    {v.clips.map((clip, i) => (
                      <audio
                        key={clip}
                        controls
                        preload="none"
                        src={voiceClipUrl(v.id, clip)}
                        aria-label={`Clip ${i + 1} of ${v.id}`}
                      />
                    ))}
                  </div>
                )}
                <div className="credential-row">
                  <input
                    type="text"
                    aria-label="Name"
                    placeholder="Who is this?"
                    maxLength={MAX_NAME_LENGTH}
                    value={name}
                    onChange={(e) => setNames((d) => ({ ...d, [v.id]: e.target.value }))}
                  />
                  <button disabled={busy || !renamed} onClick={() => void run(v.id, () => renameVoice(v.id, name))}>
                    Save
                  </button>
                </div>
                {v.name !== "" && calendars.length > 0 && (
                  <fieldset disabled={busy}>
                    <legend>Calendars that are {v.name}'s</legend>
                    {calendars.map((c) => (
                      <label key={c.id} className="toggle">
                        <input
                          type="checkbox"
                          checked={v.calendars.includes(c.id)}
                          onChange={(e) =>
                            void run(v.id, () => setVoiceCalendars(v.id, toggled(v, calendars, c.id, e.target.checked)))
                          }
                        />
                        {c.name}
                      </label>
                    ))}
                  </fieldset>
                )}
                {voices.length > 1 && (
                  <div className="credential-row">
                    <select
                      aria-label="Same person as…"
                      value={target}
                      onChange={(e) => setTargets((d) => ({ ...d, [v.id]: e.target.value }))}
                    >
                      <option value="">Same person as…</option>
                      {voices
                        .filter((o) => o.id !== v.id)
                        .map((o) => (
                          <option key={o.id} value={o.id}>
                            {label(o)}
                          </option>
                        ))}
                    </select>
                    <button disabled={busy || !target} onClick={() => void run(v.id, () => mergeVoice(v.id, target))}>
                      Merge
                    </button>
                  </div>
                )}
                <div className="credential-row">
                  {confirming === v.id ? (
                    <>
                      <button className="danger" disabled={busy} onClick={() => void run(v.id, () => deleteVoice(v.id))}>
                        Really delete?
                      </button>
                      <button disabled={busy} onClick={() => setConfirming(null)}>
                        Cancel
                      </button>
                    </>
                  ) : (
                    <button className="danger" disabled={busy} onClick={() => setConfirming(v.id)}>
                      Delete
                    </button>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {error && <div className="error">{error}</div>}
    </div>
  );
}
