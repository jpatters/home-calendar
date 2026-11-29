import { useEffect, useState } from "react";
import type { InventedHobby } from "../types";
import { deleteHobby, inventHobby, listHobbies } from "../api";
import PixelSprite from "../display/agent/PixelSprite";
import { sceneFor } from "../display/agent/scene";
import { CHAR_W, composeCharacter } from "../display/agent/sprites/character";

// What Ziggy would wear by day right now (his season or holiday outfit).
function todaysOutfit() {
  return sceneFor({ now: new Date(), weather: null, agentState: "idle", quietStart: "00:00", quietEnd: "00:00" }).outfit;
}

function Preview({ hobby }: { hobby: InventedHobby }) {
  const sprite = composeCharacter(todaysOutfit(), "idle", hobby, 0);
  return (
    <svg
      role="img"
      aria-label={`Ziggy ${hobby.doing}`}
      viewBox={`0 0 ${CHAR_W} ${sprite.grid.length}`}
      className="hobby-preview"
    >
      <PixelSprite grid={sprite.grid} palette={sprite.palette} />
    </svg>
  );
}

// The hobbies Ziggy invented. Like memories they live outside the config, so
// each change goes to its own endpoint straight away rather than with Save.
export default function HobbiesPanel() {
  const [hobbies, setHobbies] = useState<InventedHobby[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [inventing, setInventing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    listHobbies().then(
      (list) => {
        if (!cancelled) setHobbies(list);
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

  const remove = (id: string) =>
    run(async () => {
      await deleteHobby(id);
      setHobbies((list) => (list ?? []).filter((h) => h.id !== id));
    });

  // Adding one may drop the oldest, so the list is reloaded from the server.
  const invent = () => {
    setInventing(true);
    return run(async () => {
      const added = await inventHobby();
      const fresh = await listHobbies().catch(() => null);
      setHobbies((list) => fresh ?? [...(list ?? []), added]);
    }).finally(() => setInventing(false));
  };

  const newestFirst = hobbies ? [...hobbies].reverse() : null;

  return (
    <div className="panel">
      <div className="panel-header">
        <h2>Hobbies</h2>
      </div>
      <div className="hint">
        Besides his drawn hobbies, Ziggy invents six of his own and draws them himself, replacing any you delete. Then
        he invents a new one about once a week overnight, which retires the oldest.
      </div>
      {loadFailed && <div className="error">Couldn't load Ziggy's hobbies.</div>}
      {newestFirst && newestFirst.length === 0 && <div className="hint">Ziggy hasn't invented any hobbies yet.</div>}
      {newestFirst && newestFirst.length > 0 && (
        <ul className="hobby-list">
          {newestFirst.map((h) => (
            <li key={h.id}>
              <Preview hobby={h} />
              <div className="hobby-details">
                <h3>{h.name}</h3>
                <div>Ziggy is {h.doing}</div>
                <div className="hint">Added {new Date(h.created).toLocaleDateString()}</div>
              </div>
              <button className="danger" disabled={busy} onClick={() => void remove(h.id)}>
                Delete
              </button>
            </li>
          ))}
        </ul>
      )}
      {hobbies && (
        <div className="hobby-invent">
          <button disabled={busy} onClick={() => void invent()}>
            {inventing ? "Inventing…" : "Invent one now"}
          </button>
          {inventing && <span className="hint">Ziggy is thinking one up. This can take a few minutes.</span>}
        </div>
      )}
      {error && <div className="error">{error}</div>}
    </div>
  );
}
