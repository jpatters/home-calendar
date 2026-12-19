import { useEffect, useState, type KeyboardEvent } from "react";
import type { Agent, AgentSnapshot, AgentState } from "../../types";
import PixelSprite from "./PixelSprite";
import { useSpeech } from "./speech";
import { CLOCK, COLLEAGUES, OFFICE_H, OFFICE_W, VIKRAM_X, VIKRAM_Y, officeBack, officeFront } from "./sprites/callcentre";
import type { Rect } from "./sprites/room";
import { VIKRAM_H, VIKRAM_W, composeVikram, type VikramPose } from "./sprites/vikram";

interface Props {
  agent: AgentSnapshot | null;
  settings: Pick<Agent, "textInputEnabled" | "voiceDelayMs">;
  onSend?: (text: string) => Promise<void>;
}

const FRAME_MS = 200;

const POSE_LABEL: Record<VikramPose, string> = {
  type: "typing",
  think: "thinking",
  talk: "talking",
  listen: "waiting for an answer",
  confused: "confused",
};

function poseFor(state: AgentState, awaitingReply: boolean): VikramPose {
  if (state === "thinking") return "think";
  if (state === "talking") return "talk";
  if (state === "error") return "confused";
  return awaitingReply ? "listen" : "type";
}

function pct(n: number, of: number): string {
  return `${(n / of) * 100}%`;
}

function Rects({ rects }: { rects: Rect[] }) {
  return (
    <g shapeRendering="crispEdges">
      {rects.map((r, i) => (
        <rect key={i} x={r.x} y={r.y} width={r.w} height={r.h} fill={r.fill} opacity={r.opacity} />
      ))}
    </g>
  );
}

function box(b: { x: number; y: number; w: number; h: number }) {
  return {
    position: "absolute" as const,
    left: pct(b.x, OFFICE_W),
    top: pct(b.y, OFFICE_H),
    width: pct(b.w, OFFICE_W),
    height: pct(b.h, OFFICE_H),
  };
}

/** Vikram at his desk in a call centre, with other agents at theirs behind him. */
export default function CallCentrePanel({ agent, settings, onSend }: Props) {
  const [frame, setFrame] = useState(0);
  const [inputOpen, setInputOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const { speech, agentState, awaitingReply, send: say } = useSpeech(agent, settings, onSend);

  useEffect(() => {
    const id = setInterval(() => setFrame((f) => f + 1), FRAME_MS);
    return () => clearInterval(id);
  }, []);

  const now = new Date();
  const pose = poseFor(agentState, awaitingReply);
  const sprite = composeVikram(pose, frame);
  const bubble = pose === "think" ? "…" : pose === "talk" || pose === "confused" ? speech?.reply : null;

  const send = () => {
    const text = draft.trim();
    if (!text) return;
    setInputOpen(false);
    setDraft("");
    say(text);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") send();
  };

  const character = (
    <svg
      role="img"
      aria-label={`Assistant is ${POSE_LABEL[pose]}`}
      viewBox={`0 0 ${VIKRAM_W} ${VIKRAM_H}`}
      className="agent-character-sprite"
    >
      <PixelSprite grid={sprite.grid} palette={sprite.palette} />
    </svg>
  );

  return (
    <section className="widget agent-panel" aria-label="Assistant">
      <div className="agent-room" role="group" aria-label="Call centre">
        <svg viewBox={`0 0 ${OFFICE_W} ${OFFICE_H}`} className="agent-room-sprite" aria-hidden="true">
          <Rects rects={officeBack({ tick: frame, now })} />
        </svg>
        <div role="group" aria-label="Other agents at their desks" style={box(COLLEAGUES)} />
        <div role="group" aria-label={`Clock shows ${now.getHours()}:${String(now.getMinutes()).padStart(2, "0")}`} style={box(CLOCK)} />
        <div className="agent-character no-walk" style={box({ x: VIKRAM_X, y: VIKRAM_Y, w: VIKRAM_W, h: VIKRAM_H })}>
          {pose === "confused" && <div className="agent-mark agent-mark-above" aria-hidden="true">?</div>}
          {settings.textInputEnabled ? (
            <button type="button" className="agent-talk-btn" aria-label="Talk to assistant" onClick={() => setInputOpen(true)}>
              {character}
            </button>
          ) : (
            character
          )}
        </div>
        <svg
          viewBox={`0 0 ${OFFICE_W} ${OFFICE_H}`}
          className="agent-room-sprite agent-office-front"
          aria-hidden="true"
        >
          <Rects rects={officeFront({ tick: frame, typing: pose === "type" || pose === "think" })} />
        </svg>
        {bubble && <div className="agent-bubble">{bubble}</div>}
      </div>
      {settings.textInputEnabled && inputOpen && (
        <div className="agent-input">
          <input
            type="text"
            aria-label="Message"
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={onKeyDown}
          />
          <button type="button" onClick={send}>
            Send
          </button>
        </div>
      )}
    </section>
  );
}
