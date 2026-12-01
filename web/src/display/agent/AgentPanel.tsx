import { useEffect, useState, type KeyboardEvent } from "react";
import type { Agent, AgentSnapshot, AgentState, InventedHobby, WeatherSnapshot } from "../../types";
import PixelSprite from "./PixelSprite";
import { roomLightFor, sceneFor, type Activity, type Biscuit, type Pose, type TeamGame } from "./scene";
import { jerseyColours } from "./sprites/jerseys";
import { CHAR_H, CHAR_W, SLEEP_VISIBLE_ROWS, composeCharacter, type Face, type Hold } from "./sprites/character";
import {
  ROOM_H,
  ROOM_W,
  BEDSIDE_X,
  CAGE,
  HOBBY_X,
  INVENTED_X,
  LAMP,
  LOOKOUT_X,
  SLEEP_X,
  SLEEP_Y,
  STAND_Y,
  WANDER_MAX_X,
  WANDER_MIN_X,
  dimPalette,
  roomRects,
} from "./sprites/room";

interface Props {
  agent: AgentSnapshot | null;
  weather: WeatherSnapshot | null;
  /** Where the weather is for; the weather station's solar reading needs it to judge the sky. */
  location?: { latitude: number; longitude: number };
  /** The hobbies Ziggy invented, oldest first; they join his schedule. */
  invented?: InventedHobby[];
  /** The latest games of the followed teams; a win yesterday puts Ziggy in that team's jersey. */
  teamGames?: TeamGame[];
  /** The kitchen lights are off; the room is also dark, with the lamp off, while Ziggy sleeps in bed. */
  roomDark?: boolean;
  settings: Pick<Agent, "textInputEnabled" | "quietStart" | "quietEnd" | "voiceDelayMs">;
  onSend?: (text: string) => Promise<void>;
}

const MS_PER_CHAR = 60;
const MIN_TALK_MS = 2000;
const MAX_TALK_MS = 12000;
const SCENE_REFRESH_MS = 60 * 1000;
const FRAME_MS = 200;
const WANDER_MS = 4000;
/** How long a walk across the room takes; matches `.agent-character`'s transition. */
const WALK_MS = 3000;
/** How long Ziggy waits for a follow-up after asking a question. */
const FOLLOW_UP_MS = 10000;
/** How long Ziggy stands at the bedside after getting up, before walking off. */
const RISE_MS = 50;
/** How far in front of where he stands Ziggy sits, so he's on the rug. */
const SIT_DROP = 5;
const SEND_FAILED_REPLY = "I couldn't reach the server. Try again.";

type Speech = Pick<AgentSnapshot, "state" | "reply" | "at" | "spoken">;

const BISCUIT_LABEL: Record<Biscuit, string> = {
  nap: "napping in her nest",
  wheel: "running on her wheel",
  eat: "eating",
  drink: "drinking",
  groom: "washing her face",
  peek: "looking out at the room",
  dig: "digging in her bedding",
};

const POSE_LABEL:Record<Exclude<Pose, "invented">, string> = {
  idle: "idle",
  think: "thinking",
  lookout: "looking out the window",
  talk: "talking",
  listen: "waiting for an answer",
  sleep: "sleeping",
  confused: "confused",
  read: "reading",
  game: "playing a video game",
  paint: "painting",
  music: "playing the guitar",
  cheer: "cheering Biscuit on",
};

function holdFor(pose: Pose, hobby: InventedHobby | undefined): Hold | undefined {
  if (pose === "invented") return hobby;
  return pose === "read" || pose === "game" || pose === "paint" || pose === "music" || pose === "cheer"
    ? pose
    : undefined;
}

function spotFor(activity: Activity, hobby: InventedHobby | undefined): number {
  return hobby ? INVENTED_X[hobby.spot] : HOBBY_X[activity as keyof typeof HOBBY_X];
}

// Talking and apologizing after an error both "speak" the reply: the bubble
// stays up long enough to read it, then the assistant goes back to idle.
function speaks(state: AgentState | undefined): boolean {
  return state === "talking" || state === "error";
}

// A spoken reply starts once the voice device has had time to start playing
// it; a typed one starts straight away.
function speechStartsAt(agent: Speech | null, voiceDelayMs: number): number {
  if (!agent || !speaks(agent.state)) return 0;
  return Date.parse(agent.at) + (agent.spoken ? voiceDelayMs : 0);
}

function speechEndsAt(agent: Speech | null, voiceDelayMs: number): number {
  if (!agent || !speaks(agent.state)) return 0;
  const duration = Math.min(MAX_TALK_MS, Math.max(MIN_TALK_MS, agent.reply.length * MS_PER_CHAR));
  return speechStartsAt(agent, voiceDelayMs) + duration;
}

function faceFor(pose: Pose, frame: number): Face {
  switch (pose) {
    case "talk":
      return frame % 2 === 0 ? "talk" : "idle";
    case "think":
      return "think";
    case "lookout":
      return "back";
    case "confused":
      return "confused";
    case "sleep":
      return "sleep";
    case "cheer":
      return "talk";
    default:
      return frame % 18 >= 16 ? "blink" : "idle";
  }
}

/** How much of the current quarter hour has gone, 0-1. */
function quarterDone(d: Date): number {
  return ((d.getMinutes() % 15) * 60 + d.getSeconds()) / (15 * 60);
}

function pct(n: number, of: number): string {
  return `${(n / of) * 100}%`;
}

const NONE_INVENTED: InventedHobby[] = [];

export default function AgentPanel({
  agent,
  weather,
  location,
  invented = NONE_INVENTED,
  teamGames,
  roomDark = false,
  settings,
  onSend,
}: Props) {
  const [, setTick] = useState(0);
  const [frame, setFrame] = useState(0);
  const [wander, setWander] = useState(0.5);
  const [inputOpen, setInputOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const [sendFailure, setSendFailure] = useState<Speech | null>(null);
  const [atWindow, setAtWindow] = useState(false);

  const now = Date.now();
  const speech: Speech | null =
    sendFailure && (!agent || Date.parse(sendFailure.at) >= Date.parse(agent.at)) ? sendFailure : agent;
  const talkFrom = speechStartsAt(speech, settings.voiceDelayMs);
  const talkUntil = speechEndsAt(speech, settings.voiceDelayMs);
  // Ziggy waits for an answer only after asking a question, as the voice
  // device does when it keeps listening.
  const awaitsReply = speech?.state === "talking" && speech.reply.trim().endsWith("?");
  const awaitUntil = awaitsReply ? talkUntil + FOLLOW_UP_MS : 0;
  const reported = speech?.state ?? "idle";
  const agentState: AgentState = !speaks(reported)
    ? reported
    : now >= talkUntil
      ? "idle"
      : now < talkFrom
        ? "thinking"
        : reported;

  const scene = sceneFor({
    now: new Date(now),
    weather,
    agentState,
    tool: agent?.tool,
    awaitingReply: now >= talkUntil && now < awaitUntil,
    quietStart: settings.quietStart,
    quietEnd: settings.quietEnd,
    invented: invented.map((h) => h.id),
    teamGames,
    location,
  });
  const hobby = invented.find((h) => h.id === scene.activity);

  // After looking out the window Ziggy stays there to give the answer, and
  // leaves once the turn is over.
  if (scene.pose === "lookout" && !atWindow) setAtWindow(true);
  if (atWindow && (scene.pose === "idle" || scene.pose === "sleep" || holdFor(scene.pose, hobby))) setAtWindow(false);

  // Going to sleep, Ziggy walks to the bedside first and gets into bed once
  // he's there; getting up, he appears at the bedside and walks from there.
  // A display opened during quiet hours finds him already in bed.
  const [bed, setBed] = useState<"up" | "walking" | "inBed" | "rising">(() =>
    scene.pose === "sleep" ? "inBed" : "up",
  );
  if (scene.pose === "sleep" && (bed === "up" || bed === "rising")) setBed("walking");
  if (scene.pose !== "sleep" && bed === "walking") setBed("up");
  if (scene.pose !== "sleep" && bed === "inBed") setBed("rising");

  useEffect(() => {
    if (bed !== "walking" && bed !== "rising") return;
    const id = setTimeout(() => setBed(bed === "walking" ? "inBed" : "up"), bed === "walking" ? WALK_MS : RISE_MS);
    return () => clearTimeout(id);
  }, [bed]);

  useEffect(() => {
    const id = setInterval(() => setTick((t) => t + 1), SCENE_REFRESH_MS);
    return () => clearInterval(id);
  }, []);

  useEffect(() => {
    const timers = [talkFrom, talkUntil, awaitUntil]
      .map((at) => at - Date.now())
      .filter((remaining) => remaining > 0)
      .map((remaining) => setTimeout(() => setTick((t) => t + 1), remaining));
    return () => timers.forEach(clearTimeout);
  }, [talkFrom, talkUntil, awaitUntil]);

  useEffect(() => {
    const id = setInterval(() => setFrame((f) => f + 1), FRAME_MS);
    return () => clearInterval(id);
  }, []);

  useEffect(() => {
    if (scene.pose !== "idle") return;
    const id = setInterval(() => setWander(Math.random()), WANDER_MS);
    return () => clearInterval(id);
  }, [scene.pose]);

  // Where Ziggy is while awake: at the window after looking out, at his
  // activity's spot (where he also answers when a turn interrupts it), else
  // wandering. Moving somewhere new is a walk, and he only takes up a hobby
  // once he's there.
  const awakeX =
    bed !== "up"
      ? BEDSIDE_X
      : atWindow || scene.pose === "lookout"
        ? LOOKOUT_X
        : scene.activity !== null && scene.activity !== "wander"
          ? spotFor(scene.activity, hobby)
          : Math.round(WANDER_MIN_X + wander * (WANDER_MAX_X - WANDER_MIN_X));
  const [place, setPlace] = useState({ x: awakeX, arrived: true });
  if (place.x !== awakeX) setPlace({ x: awakeX, arrived: false });
  useEffect(() => {
    if (place.arrived) return;
    const id = setTimeout(() => setPlace((p) => ({ ...p, arrived: true })), WALK_MS);
    return () => clearTimeout(id);
  }, [place]);
  const hold = place.arrived ? holdFor(scene.pose, hobby) : undefined;
  const pose: Pose = holdFor(scene.pose, hobby) && !hold ? "idle" : scene.pose;

  const send = () => {
    const text = draft.trim();
    if (!text) return;
    setInputOpen(false);
    setDraft("");
    onSend?.(text).catch(() => {
      setSendFailure({ state: "error", reply: SEND_FAILED_REPLY, at: new Date().toISOString() });
    });
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") send();
  };

  const goingToBed = scene.pose === "sleep" && bed !== "inBed";
  const sleeping = scene.pose === "sleep" && !goingToBed;
  const light = roomLightFor(scene, sleeping, roomDark);
  const sprite = composeCharacter(
    scene.outfit,
    faceFor(goingToBed ? "idle" : pose, frame),
    hold,
    frame,
    scene.jersey && jerseyColours(scene.jersey.sport, scene.jersey.abbr),
  );
  const grid = sleeping ? sprite.grid.slice(0, SLEEP_VISIBLE_ROWS) : sprite.grid;
  const charX = sleeping ? SLEEP_X : awakeX;
  const charH = sleeping ? SLEEP_VISIBLE_ROWS : grid.length;
  // Sitting, he's down on the rug; cheering, he hops.
  const charY = sleeping
    ? SLEEP_Y
    : STAND_Y + (CHAR_H - charH) + (charH < CHAR_H ? SIT_DROP : 0) - (hold === "cheer" && frame % 4 < 2 ? 1 : 0);
  const rects = roomRects({
    sky: scene.sky,
    conditions: scene.conditions,
    wind: scene.wind,
    leaves: scene.leaves,
    biscuit: scene.biscuit,
    tick: frame,
    blanket: scene.outfit === "christmas" ? "#2e8b57" : "#5b7fd6",
    easel: scene.activity === "paint" ? quarterDone(new Date(now)) : undefined,
    dark: light.dark,
    lamp: light.lamp,
  });

  const bubble =
    scene.pose === "think" ? "…" : scene.pose === "talk" || scene.pose === "confused" ? speech?.reply : null;

  const character = (
    <svg
      role="img"
      aria-label={`Assistant is ${goingToBed ? "going to bed" : pose === "invented" ? hobby?.doing : POSE_LABEL[pose]}`}
      viewBox={`0 0 ${CHAR_W} ${charH}`}
      className="agent-character-sprite"
    >
      <PixelSprite grid={grid} palette={light.dark ? dimPalette(sprite.palette, light.lamp) : sprite.palette} />
    </svg>
  );

  return (
    <section className="widget agent-panel" aria-label="Assistant">
      <div className="agent-room" role="group" aria-label={light.dark ? "Room is dark" : "Room is lit"}>
        <svg viewBox={`0 0 ${ROOM_W} ${ROOM_H}`} className="agent-room-sprite" aria-hidden="true">
          <g shapeRendering="crispEdges">
            {rects.map((r, i) => (
              <rect key={i} x={r.x} y={r.y} width={r.w} height={r.h} fill={r.fill} opacity={r.opacity} />
            ))}
          </g>
        </svg>
        <div
          role="group"
          aria-label={`Biscuit is ${BISCUIT_LABEL[scene.biscuit]}`}
          style={{
            position: "absolute",
            left: pct(CAGE.x, ROOM_W),
            top: pct(CAGE.y, ROOM_H),
            width: pct(CAGE.w, ROOM_W),
            height: pct(CAGE.h, ROOM_H),
          }}
        />
        <div
          role="group"
          aria-label={`Lamp is ${light.lamp ? "on" : "off"}`}
          style={{
            position: "absolute",
            left: pct(LAMP.x, ROOM_W),
            top: pct(LAMP.y, ROOM_H),
            width: pct(LAMP.w, ROOM_W),
            height: pct(LAMP.h, ROOM_H),
          }}
        />
        {bubble && <div className="agent-bubble">{bubble}</div>}
        <div
          className={`agent-character${scene.pose === "lookout" ? " to-window" : ""}${
            sleeping || bed === "rising" ? " no-walk" : ""
          }`}
          style={{
            left: pct(charX, ROOM_W),
            top: pct(charY, ROOM_H),
            width: pct(CHAR_W, ROOM_W),
            height: pct(charH, ROOM_H),
          }}
        >
          {scene.pose === "confused" && <div className="agent-mark" aria-hidden="true">?</div>}
          {sleeping && <div className="agent-zzz" aria-hidden="true">z z z</div>}
          {settings.textInputEnabled ? (
            <button type="button" className="agent-talk-btn" aria-label="Talk to assistant" onClick={() => setInputOpen(true)}>
              {character}
            </button>
          ) : (
            character
          )}
        </div>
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
