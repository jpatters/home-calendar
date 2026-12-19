import { useEffect, useState } from "react";
import type { Agent, AgentAuth, AgentEffort, AgentPersona } from "../types";
import { getAgentAuth } from "../api";
import AnnounceDevice from "./AnnounceDevice";
import PersonaVoices from "./PersonaVoices";
import AssistantConnection from "./AssistantConnection";
import ReminderLists from "./ReminderLists";
import RoomLights from "./RoomLights";

interface Props {
  value: Agent;
  onChange: (a: Agent) => void;
}

const EFFORTS: AgentEffort[] = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];

const PERSONAS: { value: AgentPersona; label: string }[] = [
  { value: "ziggy", label: "Ziggy (pixel housemate)" },
  { value: "callcentre", label: "Vikram (call centre)" },
];

export default function AssistantPanel({ value, onChange }: Props) {
  const [auth, setAuth] = useState<AgentAuth | null>(null);
  const [statusFailed, setStatusFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    getAgentAuth().then(
      (a) => {
        if (!cancelled) setAuth(a);
      },
      () => {
        if (!cancelled) setStatusFailed(true);
      },
    );
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <div className={`panel${value.enabled ? "" : " panel-disabled"}`}>
      <div className="panel-header">
        <h2>Assistant (Ziggy)</h2>
      </div>
      <div className="toggle-row">
        <label className="toggle">
          <input
            type="checkbox"
            checked={value.enabled}
            onChange={(e) => onChange({ ...value, enabled: e.target.checked })}
          />
          Enable Ziggy
        </label>
        <label className="toggle">
          <input
            type="checkbox"
            checked={value.textInputEnabled}
            onChange={(e) => onChange({ ...value, textInputEnabled: e.target.checked })}
          />
          Let people type to Ziggy on the display
        </label>
      </div>
      {statusFailed && <div className="hint">Status unavailable</div>}
      {auth && <AssistantConnection auth={auth} onAuth={setAuth} />}
      {auth?.reminders.set && (
        <ReminderLists
          macURL={auth.reminders.url}
          value={value.reminderLists}
          onChange={(reminderLists) => onChange({ ...value, reminderLists })}
        />
      )}
      {auth?.homeAssistant.set && (
        <RoomLights
          homeURL={auth.homeAssistant.url}
          value={value.roomLights}
          onChange={(roomLights) => onChange({ ...value, roomLights })}
        />
      )}
      {auth?.homeAssistant.set && (
        <PersonaVoices
          homeURL={auth.homeAssistant.url}
          pipeline={value.voicePipeline}
          voices={value.personaVoices}
          onChange={(voicePipeline, personaVoices) => onChange({ ...value, voicePipeline, personaVoices })}
        />
      )}
      {auth?.homeAssistant.set && (
        <AnnounceDevice
          homeURL={auth.homeAssistant.url}
          value={value.announceDevice}
          onChange={(announceDevice) => onChange({ ...value, announceDevice })}
        />
      )}
      <div className="form-grid">
        <label>
          <span>Model</span>
          <input
            type="text"
            autoComplete="off"
            value={value.model}
            onChange={(e) => onChange({ ...value, model: e.target.value })}
          />
        </label>
        <label>
          <span>Hobby model</span>
          <input
            type="text"
            autoComplete="off"
            placeholder="gpt-6.2-astra"
            value={value.hobbyModel}
            onChange={(e) => onChange({ ...value, hobbyModel: e.target.value })}
          />
          <span className="hint">Invents a new hobby for Ziggy about once a week, overnight.</span>
        </label>
        <label>
          <span>Personality</span>
          <select
            value={value.persona}
            onChange={(e) => onChange({ ...value, persona: e.target.value as AgentPersona })}
          >
            {PERSONAS.map((p) => (
              <option key={p.value} value={p.value}>{p.label}</option>
            ))}
          </select>
          <span className="hint">Its voice is set under Personality voices once Home Assistant is connected.</span>
        </label>
        <label>
          <span>Reasoning effort</span>
          <select
            value={value.effort}
            onChange={(e) => onChange({ ...value, effort: e.target.value as AgentEffort })}
          >
            {EFFORTS.map((effort) => (
              <option key={effort} value={effort}>{effort}</option>
            ))}
          </select>
        </label>
        <label>
          <span>Quiet hours start</span>
          <input
            type="time"
            value={value.quietStart}
            onChange={(e) => onChange({ ...value, quietStart: e.target.value })}
          />
        </label>
        <label>
          <span>Quiet hours end</span>
          <input
            type="time"
            value={value.quietEnd}
            onChange={(e) => onChange({ ...value, quietEnd: e.target.value })}
          />
        </label>
        <label>
          <span>Voice delay (seconds)</span>
          <input
            type="number"
            min={0}
            max={10}
            step={0.1}
            value={value.voiceDelayMs / 1000}
            onChange={(e) => onChange({ ...value, voiceDelayMs: Math.round(Number(e.target.value) * 1000) })}
          />
          <span className="hint">How long Ziggy waits to start talking when you asked aloud, so he moves with the speaker.</span>
        </label>
      </div>
    </div>
  );
}
