// Ziggy's room, drawn as a list of pixel rectangles in a ROOM_W x ROOM_H grid.
// The window shows the sky and weather, and a tree outside that sways with the
// wind; precipitation and the tree animate with `tick`.
import type { Biscuit, Conditions, Sky, Wind } from "../scene";

export const ROOM_W = 112;
export const ROOM_H = 72;
export const FLOOR_Y = 54;
/** Where Ziggy's feet rest: the character's top row when standing. */
export const STAND_Y = FLOOR_Y + 6 - 28;
/** Horizontal range Ziggy wanders across (left edge of the sprite). */
export const WANDER_MIN_X = 44;
export const WANDER_MAX_X = 56;
/** Where Ziggy stands beside the bed before getting in. */
export const BEDSIDE_X = 58;
/** Where Ziggy stands to look out the window. */
export const LOOKOUT_X = 17;
/** Where Ziggy sits, stands or plays for each thing he does when nobody needs him. */
export const HOBBY_X = { read: 40, game: 56, paint: 15, music: 28, cheer: BEDSIDE_X } as const;
/** Where Ziggy does a hobby he invented, by the spot it asks for. */
export const INVENTED_X = { rug: 48, window: 15, middle: 30 } as const;
/** Where Biscuit's cage stands on the shelf, outline included. */
export const CAGE = { x: 79, y: 12, w: 24, h: 16 } as const;
/**
 * Where Ziggy's lamp stands, outline included: a table lamp on a small bracket
 * shelf on the wall between the calendar and Biscuit's shelf, above where
 * Ziggy stands.
 */
export const LAMP = { x: 66, y: 13, w: 9, h: 14 } as const;
/** Top-left of Ziggy's head on the pillow when asleep. */
export const SLEEP_X = 82;
export const SLEEP_Y = 31;

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
  fill: string;
  opacity?: number;
}

export interface RoomInput {
  sky: Sky;
  conditions: Conditions;
  /** How hard the wind blows; the tree outside the window sways with it. */
  wind: Wind;
  /** The tree outside the window has leaves; without them its branches are bare. */
  leaves: boolean;
  biscuit: Biscuit;
  tick: number;
  blanket: string;
  /** While Ziggy paints, his easel stands by the window; how much of the picture is done, 0-1. */
  easel?: number;
  /** The room is dark: everything but the window's sky and weather is dimmed with a cool night tint. */
  dark?: boolean;
  /** Ziggy's lamp is on: its shade is lit and a warm glow spreads around it, and a dark room is dimmed less. */
  lamp?: boolean;
}

// The picture on the easel, painted column by column: sky, sun, a green hill.
const PICTURE = [
  "ssssssssss",
  "ssssssyyss",
  "ssssssyyss",
  "ssssssssss",
  "ssssgggsss",
  "sggggggggs",
  "gggggggggg",
  "gggggggggg",
];
const PICTURE_COLORS: Record<string, string> = { s: "#7cc8f5", y: "#ffd84a", g: "#5cae5c" };

const INK = "#2b2233";
const FRAME = "#f7f3ee";
const SKY: Record<Sky, [string, string]> = {
  day: ["#7cc8f5", "#c4ebff"],
  dusk: ["#6b5ba8", "#f6a96b"],
  night: ["#141a45", "#2c3577"],
};
const WIN = { x: 10, y: 9, w: 30, h: 26 };
const OVERCAST_GREY = "#8d939e";
/** Conditions that hide the sun, moon and stars behind cloud. */
const COVERED = new Set<Conditions>(["overcast", "rain", "snow", "fog", "thunder"]);

// The tree outside the window, one string per pixel row from the top of its
// crown to its foot: T trunk or branch, L leaf, l a lighter leaf. Its crown's
// left edge is at TREE_X and its foot is on the sill.
const TREE_X = 29;
const TREE_COLORS: Record<string, string> = { T: "#6b4528", L: "#4a9d52", l: "#6cc16f" };
const TRUNK_ROWS = Array<string>(7).fill("...TT...");
const LEAFY_TREE = ["..LLLL..", ".LlLLLL.", "LLLLLlLL", "LLlLLLLL", ".LLLLLL.", ...TRUNK_ROWS];
const BARE_TREE = ["T..TT..T", ".T.TT.T.", "..TTTT..", "...TT...", "...TT...", ...TRUNK_ROWS];
/** How far the top of the tree swings to each side, in pixels, and how many ticks one swing takes. */
const TREE_SWAY: Record<Wind, { amplitude: number; period: number }> = {
  calm: { amplitude: 0, period: 1 },
  breeze: { amplitude: 1, period: 40 },
  windy: { amplitude: 2, period: 20 },
  strong: { amplitude: 3, period: 8 },
};

function seeded(seed: number): () => number {
  let s = seed;
  return () => (s = (s * 16807) % 2147483647) / 2147483647;
}
const starRand = seeded(7);
const STARS = Array.from({ length: 14 }, () => [
  Math.floor(starRand() * WIN.w),
  Math.floor(starRand() * WIN.h * 0.7),
]);
const dropRand = seeded(42);
const DROPS = Array.from({ length: 22 }, () => [dropRand() * WIN.w, dropRand() * WIN.h, 0.6 + dropRand() * 0.6]);

function mix(a: string, b: string, t: number): string {
  const pa = parseInt(a.slice(1), 16);
  const pb = parseInt(b.slice(1), 16);
  const ch = (s: number) => Math.round(((pa >> s) & 255) * (1 - t) + ((pb >> s) & 255) * t);
  return `#${((ch(16) << 16) | (ch(8) << 8) | ch(0)).toString(16).padStart(6, "0")}`;
}

/** The deep blue that colours move toward when the room's lights are off. */
const DARK_TINT = "#0a1230";
/** How far the room's colours move toward the tint with the lights off, 0-1. */
const ROOM_DIM = 0.75;
/** The same for Ziggy, who stays easier to see than the room. */
const ZIGGY_DIM = 0.35;
/** The same for the room and for Ziggy with his lamp on, which gives a bit of light. */
const ROOM_DIM_LAMP = 0.5;
const ZIGGY_DIM_LAMP = 0.15;

/** The lamp's shade, unlit and lit: three rows and a darker rim. */
const SHADE_OFF = ["#a89c78", "#8a7a52"];
const SHADE_ON = ["#ffe9a8", "#ffd36b"];
/** The lamp's shade rows from the top, as a left offset and a width within `LAMP`. */
const SHADE_ROWS = [
  [3, 3],
  [2, 5],
  [1, 7],
  [0, 9],
];
/** The glow around a lit lamp: warm discs stacked from wide and faint to small and strong, around the shade. */
const GLOW_COLOR = "#ffc25a";
const GLOW_LAYERS = [
  { radius: 22, opacity: 0.05 },
  { radius: 16, opacity: 0.07 },
  { radius: 11, opacity: 0.1 },
  { radius: 6, opacity: 0.14 },
];

/** Ziggy's colours with the room's lights off, or with them off and his lamp on. */
export function dimPalette(palette: Record<string, string>, lamp = false): Record<string, string> {
  const dim = lamp ? ZIGGY_DIM_LAMP : ZIGGY_DIM;
  return Object.fromEntries(Object.entries(palette).map(([key, colour]) => [key, mix(colour, DARK_TINT, dim)]));
}

export function roomRects({ sky, conditions, wind, leaves, biscuit, tick, blanket, easel, dark, lamp }: RoomInput): Rect[] {
  const out: Rect[] = [];
  const roomDim = lamp ? ROOM_DIM_LAMP : ROOM_DIM;
  const px = (x: number, y: number, w: number, h: number, fill: string, opacity?: number) =>
    out.push({ x, y, w, h, fill: dark ? mix(fill, DARK_TINT, roomDim) : fill, opacity });
  // The window's sky and weather are light from outside, so lights off don't dim them.
  const wpx = (x: number, y: number, w: number, h: number, fill: string, opacity?: number) =>
    out.push({ x, y, w, h, fill, opacity });
  const outline = (x: number, y: number, w: number, h: number) => {
    px(x - 1, y - 1, w + 2, 1, INK);
    px(x - 1, y + h, w + 2, 1, INK);
    px(x - 1, y, 1, h, INK);
    px(x + w, y, 1, h, INK);
  };

  // wall
  px(0, 0, ROOM_W, FLOOR_Y, "#cfe0cf");
  for (let i = 0; i < ROOM_W; i += 8) px(i, 0, 1, FLOOR_Y, "#c1d6c1");

  // window: sky
  const { x, y, w, h } = WIN;
  const covered = COVERED.has(conditions);
  const [top, bottom] = SKY[sky].map((c) => (covered ? mix(c, OVERCAST_GREY, 0.6) : c));
  for (let i = 0; i < h; i++) wpx(x, y + i, w, 1, mix(top, bottom, i / (h - 1)));
  const cloud = (cx: number, cy: number, fill: string) => {
    wpx(x + cx, y + cy + 2, 11, 3, fill);
    wpx(x + cx + 2, y + cy, 6, 2, fill);
  };
  if (!covered && sky === "night") {
    for (const [sx, sy] of STARS) wpx(x + sx, y + sy, 1, 1, (tick + sx) % 23 === 0 ? "#9aa4ff" : "#ffffff");
    wpx(x + 21, y + 4, 4, 4, "#f5f0d0");
    wpx(x + 23, y + 4, 2, 2, SKY.night[0]);
    if (conditions === "partly") cloud(17, 6, "#5a628f");
  } else if (!covered && sky === "day") {
    wpx(x + 4, y + 4, 5, 5, "#ffd84a");
    wpx(x + 3, y + 5, 7, 3, "#ffd84a");
    wpx(x + 5, y + 3, 3, 7, "#ffd84a");
    wpx(x + 15, y + 8, 9, 3, "#ffffff");
    wpx(x + 17, y + 6, 5, 2, "#ffffff");
    if (conditions === "partly") {
      cloud(4, 7, "#ffffff");
      cloud(17, 14, "#eef2f7");
    }
  } else if (!covered && sky === "dusk") {
    wpx(x + 8, y + h - 7, 8, 3, "#ffcf6e");
    wpx(x + 9, y + h - 9, 6, 2, "#ffcf6e");
    if (conditions === "partly") cloud(16, 5, "#c79bb0");
  }

  // window: weather
  if (conditions === "overcast" || conditions === "rain" || conditions === "snow" || conditions === "thunder") {
    const fill = conditions === "thunder" ? "#5f6273" : sky === "night" ? "#4b5065" : "#b7bcc8";
    wpx(x, y, w, 4, fill);
    wpx(x + 3, y + 4, 10, 2, fill);
    wpx(x + 16, y + 4, 11, 2, fill);
    if (conditions === "overcast") {
      cloud(1, 10, fill);
      cloud(16, 15, fill);
    }
  }

  // window: the tree outside, in front of the sky and clouds and behind the
  // precipitation. Each row is shifted in proportion to its height, so the foot
  // stays put while the top swings.
  const tree = leaves ? LEAFY_TREE : BARE_TREE;
  const { amplitude, period } = TREE_SWAY[wind];
  const swing = amplitude * Math.sin((2 * Math.PI * tick) / period);
  tree.forEach((row, r) => {
    const lean = Math.round((swing * (tree.length - 1 - r)) / (tree.length - 1));
    for (const run of row.matchAll(/(.)\1*/g)) {
      if (run[1] !== ".") wpx(TREE_X + lean + run.index, y + h - tree.length + r, run[0].length, 1, TREE_COLORS[run[1]]);
    }
  });

  if (conditions === "rain" || conditions === "thunder") {
    for (const [dx0, dy0, speed] of DROPS) {
      const dy = (dy0 + tick * 2.2 * speed) % (h - 5);
      const dx = (dx0 + tick * 0.6) % w;
      wpx(x + Math.floor(dx), y + 5 + Math.floor(dy), 1, 2, "#dbe9ff");
    }
  }
  if (conditions === "snow") {
    for (const [dx0, dy0, speed] of DROPS) {
      const dy = (dy0 + tick * 0.5 * speed) % (h - 5);
      const dx = (dx0 + Math.sin((tick + dy0) / 6) * 1.5 + w) % w;
      wpx(x + Math.floor(dx), y + 5 + Math.floor(dy), 1, 1, "#ffffff");
    }
    wpx(x, y + h - 2, w, 2, "#ffffff");
  }
  if (conditions === "fog") {
    for (let i = 0; i < 4; i++) wpx(x, y + 5 + i * 6 + (((tick >> 3) + i) % 2), w, 3, "#e8ebf0", 0.55);
  }
  if (conditions === "thunder" && tick % 40 < 2) wpx(x, y, w, h, "#ffffff");

  // window: frame and sill
  px(x - 2, y - 2, w + 4, 2, FRAME);
  px(x - 2, y + h, w + 4, 2, FRAME);
  px(x - 2, y, 2, h, FRAME);
  px(x + w, y, 2, h, FRAME);
  px(x + w / 2 - 1, y, 2, h, FRAME);
  px(x, y + h / 2 - 1, w, 2, FRAME);
  px(x - 4, y + h + 2, w + 8, 2, "#c9b8a3");
  outline(x - 2, y - 2, w + 4, h + 4);

  // wall calendar
  const cx = 50;
  const cy = 12;
  px(cx, cy, 14, 12, "#ffffff");
  px(cx, cy, 14, 3, "#d83b3b");
  outline(cx, cy, 14, 12);
  for (let r = 0; r < 3; r++) for (let c = 0; c < 4; c++) px(cx + 2 + c * 3, cy + 5 + r * 2, 2, 1, "#b7bcc8");
  px(cx + 5, cy + 7, 2, 1, "#d83b3b");
  px(cx + 6, cy - 2, 2, 2, INK);

  // lamp on a bracket shelf: the shade is lit when the lamp is on, so the dark does not dim it
  const [shadeFill, rimFill] = lamp ? SHADE_ON : SHADE_OFF;
  const shade = lamp ? wpx : px;
  SHADE_ROWS.forEach(([dx, width], r) =>
    shade(LAMP.x + dx, LAMP.y + r, width, 1, r === SHADE_ROWS.length - 1 ? rimFill : shadeFill),
  );
  px(LAMP.x + 4, LAMP.y + 4, 1, 5, "#5c3820");
  px(LAMP.x + 3, LAMP.y + 9, 3, 1, "#5c3820");
  px(LAMP.x + 2, LAMP.y + 10, 5, 1, "#5c3820");
  px(LAMP.x, LAMP.y + 11, LAMP.w, 1, "#7a4a2a");
  px(LAMP.x, LAMP.y + 12, LAMP.w, 1, "#5c3820");
  px(LAMP.x + 1, LAMP.y + 13, 1, 1, "#5c3820");
  px(LAMP.x + 7, LAMP.y + 13, 1, 1, "#5c3820");

  // floor and rug
  px(0, FLOOR_Y, ROOM_W, ROOM_H - FLOOR_Y, "#a8714a");
  for (let i = 0; i < 4; i++) px(0, FLOOR_Y + 4 + i * 5, ROOM_W, 1, "#8e5c3a");
  for (let i = 0; i < 6; i++) px((i * 23 + (i % 2) * 9) % ROOM_W, FLOOR_Y + 5 + (i % 3) * 5, 1, 4, "#8e5c3a");
  px(0, FLOOR_Y - 2, ROOM_W, 2, "#7a4a2a");
  px(38, FLOOR_Y + 8, 36, 6, "#d98b8b");
  px(40, FLOOR_Y + 9, 32, 4, "#e9a6a6");

  // bed
  const bx = 74;
  const by = 40;
  px(bx + 32, by - 8, 4, 22, "#7a4a2a");
  outline(bx + 32, by - 8, 4, 22);
  px(bx, by + 4, 32, 6, FRAME);
  px(bx, by + 10, 32, 4, "#7a4a2a");
  px(bx + 1, by + 14, 2, 3, "#5c3820");
  px(bx + 29, by + 14, 2, 3, "#5c3820");
  px(bx + 22, by, 10, 5, "#ffffff");
  outline(bx + 22, by, 10, 5);
  px(bx, by + 3, 22, 7, blanket);
  for (let i = 0; i < 22; i += 4) px(bx + i, by + 5, 2, 2, "#ffffff");
  outline(bx, by + 3, 32, 11);

  // shelf above the bed with Biscuit's cage: a wheel on the left, a nest of
  // bedding on the right
  const sx = 77;
  const sy = 27;
  px(sx, sy, 28, 2, "#7a4a2a");
  outline(sx, sy, 28, 2);
  px(sx + 3, sy + 2, 2, 2, "#5c3820");
  px(sx + 23, sy + 2, 2, 2, "#5c3820");
  const gx = sx + 3;
  const gy = sy - 14;
  const gw = 22;
  px(gx, gy + 12, gw, 2, "#4f86c6");
  outline(gx, gy + 12, gw, 2);
  px(gx + 1, gy + 11, gw - 2, 1, "#e8d39a");
  for (let i = 0; i < gw; i += 2) px(gx + i, gy + 1, 1, 11, "#b7bcc8");
  px(gx, gy, gw, 1, "#9aa0ab");
  px(gx + 2, gy - 1, gw - 4, 1, "#9aa0ab");
  px(gx + 14, gy + 8, 7, 3, "#e8d39a");
  px(gx + 15, gy + 7, 5, 1, "#e8d39a");
  px(gx + 16, gy + 9, 1, 1, "#c9b277");
  px(gx + 19, gy + 8, 1, 1, "#c9b277");
  // wheel: an 8x8 ring on a stand, spokes turning while she runs
  const wx = gx + 2;
  const wy = gy + 2;
  const RING = ["..####..", ".#....#.", "#......#", "#......#", "#......#", "#......#", ".#....#.", "..####.."];
  RING.forEach((row, r) => [...row].forEach((ch, c) => ch === "#" && px(wx + c, wy + r, 1, 1, "#d8473f")));
  px(wx + 3, wy + 8, 2, 1, "#9aa0ab");
  const spin = biscuit === "wheel" ? tick % 2 : 0;
  if (spin === 0) {
    px(wx + 1, wy + 3, 6, 1, "#9aa0ab");
    px(wx + 3, wy + 1, 1, 6, "#9aa0ab");
  } else {
    for (let i = 1; i < 7; i++) px(wx + i, wy + i, 1, 1, "#9aa0ab");
    for (let i = 1; i < 7; i++) px(wx + 7 - i, wy + i, 1, 1, "#9aa0ab");
  }
  // food bowl on the floor between the wheel and the nest, water bottle hung
  // on the bars at the right
  px(gx + 9, gy + 9, 3, 2, "#d9824a");
  px(gx + 9, gy + 9, 3, 1, "#8a5a2b");
  px(gx + 19, gy + 1, 2, 1, "#4f86c6");
  px(gx + 19, gy + 2, 2, 4, "#8fd3f4");
  px(gx + 18, gy + 4, 1, 2, "#9aa0ab");
  // Biscuit: ginger and white
  if (biscuit === "wheel") {
    const hop = tick % 2;
    px(wx + 2, wy + 4 - hop, 4, 2, "#e0a055");
    px(wx + 5, wy + 4 - hop, 1, 1, "#fff3e0");
    px(wx + 5, wy + 3 - hop, 1, 1, "#e0a055");
    px(wx + 5, wy + 4 - hop, 1, 1, INK);
    px(wx + 2 + hop, wy + 6 - hop, 1, 1, "#f5a3c0");
    px(wx + 5 - hop, wy + 6 - hop, 1, 1, "#f5a3c0");
  } else if (biscuit === "nap") {
    px(gx + 15, gy + 6, 5, 2, "#e0a055");
    px(gx + 16, gy + 5, 3, 1, "#e0a055");
    px(gx + 18, gy + 7, 2, 1, "#fff3e0");
    px(gx + 18, gy + 6, 1, 1, INK);
    px(gx + 16, gy + 5, 1, 1, "#f5a3c0");
  } else if (biscuit === "eat") {
    // head down at the bowl, bobbing as she nibbles
    const f = tick % 2;
    px(gx + 13, gy + 8, 4, 3, "#e0a055");
    px(gx + 11, gy + 8 + f, 2, 2, "#e0a055");
    px(gx + 12, gy + 8 + f, 1, 1, INK);
    px(gx + 11, gy + 9 + f, 1, 1, "#f5a3c0");
    px(gx + 13, gy + 7, 1, 1, "#f5a3c0");
    px(gx + 14, gy + 10, 2, 1, "#fff3e0");
  } else if (biscuit === "drink") {
    // upright at the bottle's spout, a drip falling every other frame
    px(gx + 15, gy + 7, 4, 3, "#e0a055");
    px(gx + 16, gy + 5, 2, 2, "#e0a055");
    px(gx + 17, gy + 5, 1, 1, INK);
    px(gx + 16, gy + 4, 1, 1, "#f5a3c0");
    px(gx + 16, gy + 8, 2, 2, "#fff3e0");
    if (tick % 2) px(gx + 18, gy + 7, 1, 1, "#8fd3f4");
  } else if (biscuit === "groom") {
    // sitting up, a paw rubbing her face
    px(gx + 14, gy + 6, 4, 4, "#e0a055");
    px(gx + 15, gy + 8, 2, 2, "#fff3e0");
    px(gx + 14, gy + 4, 3, 2, "#e0a055");
    px(gx + 15, gy + 4, 1, 1, INK);
    px(gx + 14, gy + 3, 1, 1, "#f5a3c0");
    px(gx + 17, gy + 4 + (tick % 2), 1, 2, "#fff3e0");
  } else if (biscuit === "peek") {
    // standing tall at the bars facing the room, her eyes looking about
    const look = tick % 2;
    px(gx + 13, gy + 6, 5, 5, "#e0a055");
    px(gx + 14, gy + 8, 3, 3, "#fff3e0");
    px(gx + 13, gy + 3, 5, 3, "#e0a055");
    px(gx + 13, gy + 2, 1, 1, "#f5a3c0");
    px(gx + 17, gy + 2, 1, 1, "#f5a3c0");
    px(gx + 14 - look, gy + 4, 1, 1, INK);
    px(gx + 16 - look, gy + 4, 1, 1, INK);
    px(gx + 15, gy + 5, 1, 1, "#f5a3c0");
    px(gx + 12, gy + 6, 1, 1, "#fff3e0");
    px(gx + 18, gy + 6, 1, 1, "#fff3e0");
  } else {
    // head first into the bedding, tail end up, bedding flying
    const f = tick % 2;
    px(gx + 13, gy + 8, 4, 3, "#e0a055");
    px(gx + 13, gy + 7, 2, 1, "#e0a055");
    px(gx + 17, gy + 9, 2, 2, "#e0a055");
    px(gx + 18, gy + 9, 1, 1, INK);
    px(gx + 12, gy + 10, 1, 1, "#f5a3c0");
    px(gx + 18 + f, gy + 7 - f, 1, 1, "#a8884a");
    px(gx + 20 - f, gy + 8 - f, 1, 1, "#a8884a");
  }

  // easel by the window, in front of the wall
  if (easel !== undefined) {
    const ex = 3;
    const ey = 30;
    px(ex + 1, ey + 10, 1, FLOOR_Y + 2 - (ey + 10), "#7a4a2a");
    px(ex + 10, ey + 10, 1, FLOOR_Y + 2 - (ey + 10), "#7a4a2a");
    px(ex + 1, ey + 17, 10, 1, "#7a4a2a");
    px(ex, ey + 10, 12, 1, "#5c3820");
    px(ex, ey, 12, 10, "#ffffff");
    outline(ex, ey, 12, 10);
    const done = Math.ceil(Math.min(1, Math.max(0, easel)) * PICTURE[0].length);
    PICTURE.forEach((row, r) =>
      [...row].forEach((ch, c) => c < done && px(ex + 1 + c, ey + 1 + r, 1, 1, PICTURE_COLORS[ch])),
    );
  }

  // the lamp's glow, over everything else in the room but the window, which it does not reach
  if (lamp) {
    const cx = LAMP.x + 4;
    const cy = LAMP.y + 4;
    for (const { radius, opacity } of GLOW_LAYERS) {
      for (let dy = -radius; dy <= radius; dy++) {
        const y = cy + dy;
        if (y < 0 || y >= ROOM_H) continue;
        const half = Math.floor(Math.sqrt(radius * radius - dy * dy));
        const left = Math.max(0, cx - half);
        const right = Math.min(ROOM_W, cx + half + 1);
        out.push({ x: left, y, w: right - left, h: 1, fill: GLOW_COLOR, opacity });
      }
    }
  }

  return out;
}
