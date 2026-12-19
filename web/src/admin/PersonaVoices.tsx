import { useEffect, useState } from "react";
import type { AgentPersona, VoicePipeline } from "../types";
import { getPipelines } from "../api";

interface Props {
  /** The connected Home Assistant's address; the pipelines reload when it changes. */
  homeURL: string;
  pipeline: string;
  voices: Record<AgentPersona, string>;
  onChange: (pipeline: string, voices: Record<AgentPersona, string>) => void;
}

const PERSONAS: { id: AgentPersona; label: string }[] = [
  { id: "ziggy", label: "Ziggy's voice ID" },
  { id: "callcentre", label: "Vikram's voice ID" },
];

// The Home Assistant voice pipeline whose voice follows the personality, and
// the ElevenLabs voice each personality speaks in. A failed load (Home
// Assistant restarting, say) can be retried.
export default function PersonaVoices({ homeURL, pipeline, voices, onChange }: Props) {
  const [pipelines, setPipelines] = useState<VoicePipeline[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setPipelines(null);
    setError(null);
    getPipelines().then(
      (p) => {
        if (!cancelled) setPipelines(p);
      },
      (err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [homeURL, attempt]);

  // Ziggy's voice is the pipeline's own until someone sets another, so
  // switching back to him brings it back.
  const choose = (id: string) => {
    const chosen = pipelines?.find((p) => p.id === id);
    onChange(id, chosen && voices.ziggy === "" ? { ...voices, ziggy: chosen.voice } : voices);
  };

  const gone = pipelines && pipeline !== "" && !pipelines.some((p) => p.id === pipeline);

  return (
    <fieldset>
      <legend>Personality voices</legend>
      <div className="hint">
        When you save a different personality, or change its voice ID or the pipeline, Home Assistant's voice pipeline
        switches to that personality's voice, for every voice device that uses it. Its token must be an
        administrator's.
      </div>
      {!pipelines && !error && <div className="hint">Loading voice pipelines…</div>}
      {error && (
        <div className="credential-row">
          <span className="error">{error}</span>
          <button onClick={() => setAttempt((n) => n + 1)}>Try again</button>
        </div>
      )}
      <div className="form-grid">
        {pipelines && (
          <label>
            <span>Voice pipeline</span>
            <select value={pipeline} onChange={(e) => choose(e.target.value)}>
              <option value="">None: set the voice in Home Assistant</option>
              {pipelines.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
              {gone && <option value={pipeline}>{pipeline} (no longer offered)</option>}
            </select>
          </label>
        )}
        {PERSONAS.map(({ id, label }) => (
          <label key={id}>
            <span>{label}</span>
            <input
              type="text"
              autoComplete="off"
              value={voices[id]}
              onChange={(e) => onChange(pipeline, { ...voices, [id]: e.target.value })}
            />
          </label>
        ))}
      </div>
      <div className="hint">ElevenLabs voice IDs; leave one empty to keep the pipeline's voice for that personality.</div>
    </fieldset>
  );
}
