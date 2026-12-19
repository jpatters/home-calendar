import { useEffect, useState } from "react";
import type { Agent, AgentSnapshot, AgentState } from "../../types";

const MS_PER_CHAR = 60;
const MIN_TALK_MS = 2000;
const MAX_TALK_MS = 12000;
/** How long the assistant waits for a follow-up after asking a question. */
const FOLLOW_UP_MS = 10000;
const SEND_FAILED_REPLY = "I couldn't reach the server. Try again.";

export type Speech = Pick<AgentSnapshot, "state" | "reply" | "at" | "spoken">;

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

export interface SpeechState {
  /** What is being said: the latest snapshot, or a local failure to send. */
  speech: Speech | null;
  /** The state to draw: a reply that is over is idle, and one not yet heard is thinking. */
  agentState: AgentState;
  /** A question was just asked and the voice device is listening for the answer. */
  awaitingReply: boolean;
  /** Sends typed text; a failure to reach the server is shown as a local error. */
  send: (text: string) => void;
}

/**
 * The assistant's speech as the display shows it, with the timers that
 * re-render when a reply starts, ends and stops waiting for an answer.
 */
export function useSpeech(
  agent: AgentSnapshot | null,
  settings: Pick<Agent, "voiceDelayMs">,
  onSend?: (text: string) => Promise<void>,
): SpeechState {
  const [, setTick] = useState(0);
  const [sendFailure, setSendFailure] = useState<Speech | null>(null);

  const now = Date.now();
  const speech: Speech | null =
    sendFailure && (!agent || Date.parse(sendFailure.at) >= Date.parse(agent.at)) ? sendFailure : agent;
  const talkFrom = speechStartsAt(speech, settings.voiceDelayMs);
  const talkUntil = speechEndsAt(speech, settings.voiceDelayMs);
  // The assistant waits for an answer only after asking a question, as the
  // voice device does when it keeps listening.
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

  useEffect(() => {
    const timers = [talkFrom, talkUntil, awaitUntil]
      .map((at) => at - Date.now())
      .filter((remaining) => remaining > 0)
      .map((remaining) => setTimeout(() => setTick((t) => t + 1), remaining));
    return () => timers.forEach(clearTimeout);
  }, [talkFrom, talkUntil, awaitUntil]);

  const send = (text: string) => {
    onSend?.(text).catch(() => {
      setSendFailure({ state: "error", reply: SEND_FAILED_REPLY, at: new Date().toISOString() });
    });
  };

  return { speech, agentState, awaitingReply: now >= talkUntil && now < awaitUntil, send };
}
