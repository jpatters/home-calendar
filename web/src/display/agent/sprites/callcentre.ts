// Vikram's call centre, drawn as rectangles at the same size as Ziggy's room.
// It has two layers: the back (wall, other agents, his neighbours and his
// chair), drawn behind him, and the front (the desks, monitors, keyboards
// and his forearms), drawn over him.
import type { Rect } from "./room";
import { VIKRAM_PALETTE, composeVikram } from "./vikram";

export const OFFICE_W = 112;
export const OFFICE_H = 72;
/** Where Vikram's sprite goes: behind his desk, which starts at DESK_Y. */
export const VIKRAM_X = 46;
export const VIKRAM_Y = 36;
export const DESK_Y = 58;
/** The wall clock's box. */
export const CLOCK = { x: 51, y: 5, w: 11, h: 11 } as const;
/** The box around the other agents, for their label. */
export const COLLEAGUES = { x: 0, y: 20, w: OFFICE_W, h: 30 } as const;

const WALL = "#c3cfdc";
const CEILING = "#9fb0c4";
const LIGHT = "#fffbe6";
const CARPET = "#56607a";
const PARTITION = "#6f7f99";
const PARTITION_TOP = "#56647c";
const INK = "#2b2233";
const SCREEN = "#9ed2ff";
const SCREEN_DIM = "#5f8fc0";
const MONITOR = "#2c3340";
const MONITOR_BACK = "#4a5263";
const DESK_TOP = "#b98f5a";
const DESK_FRONT = "#8d6a40";

// Another agent behind a partition: head and shoulders with a headset.
const COLLEAGUE = [
  "..kkkkkk..",
  ".khhhhhhk.",
  "xkhsssshk.",
  "xkskssksk.",
  "xkssssssk.",
  ".kssssssk.",
  "..kkkkkk..",
  "...kssk...",
  ".kttttttk.",
  "kttttttttk",
];

interface Colleague {
  x: number;
  y: number;
  hair: string;
  skin: string;
  shirt: string;
}

// The back row, behind the far partitions.
const COLLEAGUES_AT: Colleague[] = [
  { x: 6, y: 22, hair: "#4a2c1d", skin: "#e0ac82", shirt: "#e07a5f" },
  { x: 32, y: 22, hair: "#1b1418", skin: "#7a4a2e", shirt: "#81b29a" },
  { x: 70, y: 22, hair: "#b5651d", skin: "#f1c9a5", shirt: "#f2cc8f" },
  { x: 96, y: 22, hair: "#8a8a8a", skin: "#c68863", shirt: "#9d8df1" },
];

function grid(rects: Rect[], rows: string[], x: number, y: number, palette: Record<string, string>) {
  rows.forEach((row, r) => {
    let c = 0;
    while (c < row.length) {
      const ch = row[c];
      let end = c + 1;
      while (end < row.length && row[end] === ch) end++;
      if (ch !== "." && palette[ch]) rects.push({ x: x + c, y: y + r, w: end - c, h: 1, fill: palette[ch] });
      c = end;
    }
  });
}

// A monitor seen from behind: its user sits beside it, facing us, so only
// its back shows, with the screen's glow along the edge nearest them.
function monitor(rects: Rect[], x: number, y: number, tick: number, seed: number, userOnRight = false) {
  rects.push({ x, y, w: 8, h: 6, fill: INK });
  rects.push({ x: x + 1, y: y + 1, w: 6, h: 4, fill: MONITOR_BACK });
  rects.push({ x: x + 3, y: y + 2, w: 2, h: 2, fill: MONITOR });
  rects.push({ x: userOnRight ? x + 8 : x - 1, y: y + 1, w: 1, h: 4, fill: (tick + seed) % 6 < 3 ? SCREEN : SCREEN_DIM, opacity: 0.8 });
}

function partitions(rects: Rect[], y: number, h: number, from: number, to: number) {
  rects.push({ x: from, y, w: to - from, h, fill: PARTITION });
  rects.push({ x: from, y, w: to - from, h: 1, fill: PARTITION_TOP });
  for (let x = from; x <= to - 2; x += 26) rects.push({ x, y, w: 2, h, fill: PARTITION_TOP });
}

// A whiteboard of the team's satisfaction scores, all going up.
function scoreboard(rects: Rect[]) {
  rects.push({ x: 7, y: 6, w: 30, h: 15, fill: INK });
  rects.push({ x: 8, y: 7, w: 28, h: 13, fill: "#fdfdfd" });
  const bars = [3, 5, 6, 8, 10];
  bars.forEach((h, i) => rects.push({ x: 11 + i * 5, y: 18 - h, w: 3, h, fill: i === bars.length - 1 ? "#2e8b57" : "#4f86c6" }));
  rects.push({ x: 10, y: 18, w: 25, h: 1, fill: INK });
}

function clock(rects: Rect[], now: Date) {
  const { x, y, w } = CLOCK;
  const rows = [3, 7, 9, 11, 11, 11, 11, 11, 9, 7, 3];
  rows.forEach((width, r) => rects.push({ x: x + (w - width) / 2, y: y + r, w: width, h: 1, fill: INK }));
  rows.forEach((width, r) => {
    if (r === 0 || r === rows.length - 1 || width < 3) return;
    rects.push({ x: x + (w - width) / 2 + 1, y: y + r, w: width - 2, h: 1, fill: "#fdfdfd" });
  });
  const cx = x + 5;
  const cy = y + 5;
  const hand = (turns: number, length: number, fill: string) => {
    const a = turns * 2 * Math.PI;
    for (let i = 1; i <= length; i++) {
      rects.push({ x: Math.round(cx + Math.sin(a) * i), y: Math.round(cy - Math.cos(a) * i), w: 1, h: 1, fill });
    }
  };
  const minutes = now.getMinutes();
  hand(((now.getHours() % 12) + minutes / 60) / 12, 2, INK);
  hand(minutes / 60, 4, "#c0392b");
  rects.push({ x: cx, y: cy, w: 1, h: 1, fill: INK });
}

function plant(rects: Rect[]) {
  rects.push({ x: 101, y: 30, w: 8, h: 8, fill: "#2e8b57" });
  rects.push({ x: 99, y: 33, w: 4, h: 4, fill: "#3fa66a" });
  rects.push({ x: 107, y: 28, w: 3, h: 5, fill: "#3fa66a" });
}

// The neighbours share Vikram's build, in their own colours; they sit at
// the same depth, so they are the same size.
const NEIGHBOURS = [
  { x: -7, palette: { h: "#5a3825", s: "#e0ac82", t: "#f4a259", r: "#2e5e8b", x: "#3a3f4a" } },
  { x: 103, palette: { h: "#e3c16f", s: "#f3d2b5", t: "#5b8e7d", r: "#7b55c7", x: "#3a3f4a" } },
];

/** Everything behind Vikram. */
export function officeBack({ tick, now }: { tick: number; now: Date }): Rect[] {
  const rects: Rect[] = [];
  rects.push({ x: 0, y: 0, w: OFFICE_W, h: 40, fill: WALL });
  rects.push({ x: 0, y: 0, w: OFFICE_W, h: 3, fill: CEILING });
  for (const x of [8, 47, 86]) rects.push({ x, y: 1, w: 18, h: 1, fill: LIGHT });
  rects.push({ x: 0, y: 40, w: OFFICE_W, h: OFFICE_H - 40, fill: CARPET });
  scoreboard(rects);
  clock(rects, now);
  plant(rects);

  // The far row: agents and their monitors above the partitions.
  COLLEAGUES_AT.forEach((c, i) => {
    const bob = (tick + i * 3) % 10 < 5 ? 0 : 1;
    grid(rects, COLLEAGUE, c.x, c.y + bob, { k: INK, h: c.hair, s: c.skin, x: "#3a3f4a", t: c.shirt });
    monitor(rects, c.x + 11, 25, tick, i);
  });
  partitions(rects, 31, 9, 0, OFFICE_W);

  // His neighbours in the cubicles either side, cut off by the edges.
  NEIGHBOURS.forEach((n, i) => {
    rects.push({ x: n.x - 4, y: 40, w: 24, h: 18, fill: "#33384a" });
    const sprite = composeVikram("type", tick + 3 + i * 5);
    grid(rects, sprite.grid, n.x, VIKRAM_Y, { ...sprite.palette, ...n.palette });
  });

  // Vikram's chair: its back rises behind his shoulders.
  rects.push({ x: 42, y: 40, w: 24, h: 18, fill: "#33384a" });
  rects.push({ x: 43, y: 39, w: 22, h: 1, fill: "#33384a" });
  rects.push({ x: 43, y: 41, w: 22, h: 1, fill: "#454b60" });
  return rects;
}

// A monitor on the near desks, seen from behind, lit along its user's side.
function nearMonitor(rects: Rect[], x: number, userOnRight: boolean) {
  rects.push({ x, y: 45, w: 13, h: 10, fill: INK });
  rects.push({ x: x + 1, y: 46, w: 11, h: 8, fill: MONITOR_BACK });
  rects.push({ x: x + 5, y: 48, w: 3, h: 3, fill: MONITOR });
  rects.push({ x: userOnRight ? x + 13 : x - 1, y: 46, w: 1, h: 8, fill: SCREEN, opacity: 0.8 });
  rects.push({ x: x + 6, y: 55, w: 2, h: DESK_Y - 55, fill: INK });
  rects.push({ x: x + 3, y: DESK_Y - 1, w: 7, h: 1, fill: INK });
}

// A cubicle wall between two desks, seen end on.
function divider(rects: Rect[], x: number) {
  rects.push({ x, y: 42, w: 3, h: OFFICE_H - 42, fill: PARTITION });
  rects.push({ x, y: 42, w: 3, h: 1, fill: PARTITION_TOP });
  rects.push({ x: x + 2, y: 43, w: 1, h: OFFICE_H - 43, fill: PARTITION_TOP });
}

/** His desk, monitor, keyboard, hands and mug, drawn over him. */
export function officeFront({ tick, typing }: { tick: number; typing: boolean }): Rect[] {
  const rects: Rect[] = [];
  // One long run of desks; his is the middle one, between two cubicle walls.
  rects.push({ x: 0, y: DESK_Y, w: OFFICE_W, h: 2, fill: DESK_TOP });
  rects.push({ x: 0, y: DESK_Y + 2, w: OFFICE_W, h: OFFICE_H - DESK_Y - 2, fill: DESK_FRONT });
  rects.push({ x: 0, y: DESK_Y + 2, w: OFFICE_W, h: 1, fill: INK });
  nearMonitor(rects, 66, false);
  nearMonitor(rects, 12, false);
  nearMonitor(rects, 87, true);
  divider(rects, 31);
  divider(rects, 80);
  // Keyboards: the neighbours' at the edges, his with his forearms reaching to it.
  rects.push({ x: 0, y: DESK_Y - 1, w: 9, h: 2, fill: "#d9dde3" });
  rects.push({ x: 103, y: DESK_Y - 1, w: 9, h: 2, fill: "#d9dde3" });
  rects.push({ x: 45, y: DESK_Y - 1, w: 18, h: 2, fill: "#d9dde3" });
  const lift = typing ? [tick % 2, (tick + 1) % 2] : [0, 0];
  for (const [i, x] of [44, 59].entries()) {
    rects.push({ x, y: DESK_Y - 3 - lift[i], w: 5, h: 2, fill: VIKRAM_PALETTE.t });
    rects.push({ x: x + (i === 0 ? 4 : -1), y: DESK_Y - 2 - lift[i], w: 2, h: 2, fill: VIKRAM_PALETTE.s });
  }
  // Mug.
  rects.push({ x: 36, y: DESK_Y - 4, w: 4, h: 4, fill: "#d83b3b" });
  rects.push({ x: 40, y: DESK_Y - 3, w: 1, h: 2, fill: "#d83b3b" });
  return rects;
}
