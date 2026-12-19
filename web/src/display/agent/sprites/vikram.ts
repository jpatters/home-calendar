// Vikram's sprite data: 16 wide x 28 tall, one char per pixel, "." transparent,
// the same scale as Ziggy. He sits at his desk, so the desk hides his lowest
// rows. He wears a headset (x) with a microphone (M), a collared shirt (t, w)
// and an ID card (I) on a lanyard (r).

export const VIKRAM_W = 16;
export const VIKRAM_H = 28;

export type VikramPose = "type" | "think" | "talk" | "listen" | "confused";

export const VIKRAM_PALETTE: Record<string, string> = {
  k: "#2b2233",
  s: "#9c6644",
  h: "#1b1418",
  x: "#6b7280",
  M: "#15171c",
  t: "#7fa7d9",
  w: "#ffffff",
  r: "#c0392b",
  I: "#f4f4f4",
  m: "#6e2b2b",
};

const HEAD = [
  "................",
  "................",
  "................",
  "....xxxxxxxx....",
  "...xkkkkkkkkx...",
  "..xkhhhhhhhhkx..",
  "..khhhhhhhhhhk..",
  "..khhhsssssshk..",
  "xxkssssssssssk..",
  "xxkssksssskssk..",
  "xxkssksssskssk..",
  "xxkssssssssssk..",
  ".xksssskkssssk..",
  "..xxxMsssssk....",
  "....kkkkkkkk....",
  "......kssk......",
];

const TORSO = [
  "...kkwkttkwkk...",
  "..ktttrttrtttk..",
  ".kttttrttrttttk.",
  ".ktttttrrtttttk.",
  ".ktttttIItttttk.",
  ".ktttttIItttttk.",
];

// Hands on the keyboard, in two frames so he types.
const TYPING = [
  [".kttkttttttkttk.", ".ksskttttttkttk.", ".kttkttttttkssk.", "..kkkttttttkkk..", "...kttttttttk...", "...kttttttttk..."],
  [".kttkttttttkttk.", ".kttkttttttkssk.", ".ksskttttttkttk.", "..kkkttttttkkk..", "...kttttttttk...", "...kttttttttk..."],
];

// Hands resting on the desk.
const STILL = [".kttkttttttkttk.", ".kttkttttttkttk.", ".ksskttttttkssk.", "..kkkttttttkkk..", "...kttttttttk...", "...kttttttttk..."];

// One hand up at his earpiece, listening.
const LISTENING = [".kttkttttttkttk.", ".kttkttttttkttk.", ".kttkttttttkssk.", "..kkkttttttkkk..", "...kttttttttk...", "...kttttttttk..."];

type Face = "idle" | "blink" | "talk" | "think" | "confused";

// Rows 9 to 13 of the head, per face.
const FACES: Record<Face, Record<number, string>> = {
  idle: {},
  blink: { 9: "xxkssssssssssk..", 10: "xxksskksskkssk.." },
  talk: { 12: ".xksssmmmmsssk..", 13: "..xxxMsmmssk...." },
  think: { 9: "xxkskssssksssk..", 10: "xxkssssssssssk..", 12: ".xksssssskkssk.." },
  confused: { 9: "xxksksssskssk...", 12: ".xksskskssssk..." },
};

function faceFor(pose: VikramPose, frame: number): Face {
  if (pose === "talk") return frame % 2 === 0 ? "talk" : "idle";
  if (pose === "think" || pose === "confused") return pose;
  return frame % 18 >= 16 ? "blink" : "idle";
}

function armsFor(pose: VikramPose, frame: number): string[] {
  if (pose === "type") return TYPING[Math.floor(frame / 2) % 2];
  if (pose === "think") return TYPING[frame % 2];
  if (pose === "listen") return LISTENING;
  return STILL;
}

export function composeVikram(pose: VikramPose, frame: number): { grid: string[]; palette: Record<string, string> } {
  const face = FACES[faceFor(pose, frame)];
  const head = HEAD.map((row, i) => face[i] ?? row);
  if (pose === "listen") head[11] = "xskssssssssssk..";
  return { grid: [...head, ...TORSO, ...armsFor(pose, frame)], palette: VIKRAM_PALETTE };
}
