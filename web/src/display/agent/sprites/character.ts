// Ziggy's sprite data. Every grid is 16 wide x 28 tall, one char per pixel,
// "." transparent. Rows 0-3 are headroom for hats; the head starts at row 4.
// Outfits recolor the shirt (t), pants (p) and shoes (b) and add overlays.
import type { InventedHobby } from "../../../types";
import type { Hobby, OutfitId } from "../scene";
import type { JerseyColours } from "./jerseys";

export const CHAR_W = 16;
export const CHAR_H = 28;
/** Rows of the grid when Ziggy sits cross-legged on the floor. */
export const SIT_H = 25;
/** Rows of the grid that show above the blanket when Ziggy is in bed. */
export const SLEEP_VISIBLE_ROWS = 12;

const BASE_PALETTE: Record<string, string> = {
  k: "#2b2233",
  s: "#f4c9a3",
  h: "#6b3e26",
  c: "#f29b9b",
  m: "#a33b48",
  w: "#ffffff",
  r: "#d83b3b",
  g: "#2e8b57",
  G: "#1f5e3d",
  y: "#f2c14e",
  o: "#e8772e",
  q: "#f5a3c0",
  v: "#7b55c7",
  // props
  B: "#4f86c6",
  x: "#9aa0ab",
  n: "#8e5c3a",
};

const BODY = [
  "................",
  "................",
  "................",
  "................",
  "....kkkkkkkk....",
  "...khhhhhhhhk...",
  "..khhhhhhhhhhk..",
  "..khsssssssshk..",
  "..kssssssssssk..",
  "..kssksssskssk..",
  "..kssksssskssk..",
  "..kcssssssssck..",
  "..ksssskkssssk..",
  "...kssssssssk...",
  "....kkkkkkkk....",
  "......kssk......",
  "...kkttttttkk...",
  "..kttttttttttk..",
  ".kttkttttttkttk.",
  ".kttkttttttkttk.",
  ".ksskttttttkssk.",
  "..kkkttttttkkk..",
  "....kppppppk....",
  "....kppkkppk....",
  "....kppkkppk....",
  "....kppkkppk....",
  "...kbbbkkbbbk...",
  "...kkkkkkkkkk...",
];

// Cross-legged on the floor: the body down to the waist, then folded legs.
const SIT = [
  ...BODY.slice(0, 22),
  "..kppppppppppk..",
  ".kppbbppppbbppk.",
  ".kkkkkkkkkkkkkk.",
];

// Both arms in the air.
const CHEER = [
  ...BODY.slice(0, 10),
  "s.kssksssskssk.s",
  "t.kcssssssssck.t",
  "t.ksssskkssssk.t",
  "tk.kssssssssk.kt",
  ".tk.kkkkkkkk.kt.",
  "..tk..kssk..kt..",
  "...kttttttttk...",
  "..kttttttttttk..",
  "..kttttttttttk..",
  "..kttttttttttk..",
  "..kttttttttttk..",
  ...BODY.slice(21),
];

type Layer = Record<number, string>;

/** A prop Ziggy drew himself for a hobby he invented. */
export type InventedProp = Pick<InventedHobby, "posture" | "palette" | "frames">;
/** What Ziggy is doing with his hands: a hobby, an invented one's prop, or cheering Biscuit on. */
export type Hold = Hobby | "cheer" | InventedProp;

// Props held in front of him, per hobby, in a few animation frames. `Z` is a
// game screen and `R` paint on the brush; both change colour as he plays.
const PROPS: Record<Hobby, Layer[]> = {
  read: [
    { 19: "..kwwwwkkwwwwk..", 20: ".skwxxwkkwxxwks.", 21: ".kBwwwwkkwwwwBk.", 22: ".kBBBBBBBBBBBBk." },
    { 19: "..kwwwwkkwwwwk..", 20: ".skwxxwkkwwwwks.", 21: ".kBwwwwkkwxxwBk.", 22: ".kBBBBBBBBBBBBk." },
  ],
  game: [{ 19: "...skkkkkkkks...", 20: "...skZZZZZZks...", 21: "...kxyxxxxrxk..." }],
  paint: [
    { 16: "R...............", 17: ".n..............", 18: "..n.............", 19: "..sn............" },
    { 17: "R...............", 18: ".n..............", 19: "..n.............", 20: "..sn............" },
  ],
  music: [
    {
      14: ".............nn.",
      15: "............n...",
      16: "...........n....",
      17: "..........n.....",
      18: "...kook..n......",
      19: "..koooookn......",
      20: ".koookooooks....",
      21: ".kooooooook.....",
      22: "..koooook.......",
      23: "...kkkkk........",
    },
    {
      14: ".............nn.",
      15: "............n...",
      16: "...........n....",
      17: "..........n.....",
      18: "...kook..n......",
      19: "..koooookn.s....",
      20: ".koookooook.....",
      21: ".kooooooook.....",
      22: "..koooook.......",
      23: "...kkkkk........",
    },
  ],
};

const GAME_SCREEN = ["#7fe07f", "#6fb6ff", "#ffd84a", "#ff8a65"];
const PAINT = ["#d83b3b", "#4f86c6", "#2e8b57", "#f2c14e"];

export type Face = "idle" | "blink" | "talk" | "think" | "confused" | "sleep" | "back";

const FACES: Record<Face, Layer> = {
  idle: { 9: "..kssksssskssk..", 10: "..kssksssskssk..", 12: "..ksssskkssssk.." },
  blink: { 9: "..kssssssssssk..", 10: "..kssksssskssk..", 12: "..ksssskkssssk.." },
  talk: { 9: "..kssksssskssk..", 10: "..kssksssskssk..", 12: "..ksssmmmmsssk.." },
  think: { 9: "..kssksssskssk..", 10: "..kssssssssssk..", 12: "..ksssskkssssk.." },
  confused: { 9: "..kssksssskssk..", 10: "..kssksssskssk..", 12: "..kssskskssssk.." },
  sleep: { 9: "..kssssssssssk..", 10: "..kskksssskksk..", 12: "..ksssskkssssk.." },
  // Seen from behind: hair covers the head down to the neck.
  back: {
    7: "..khhhhhhhhhhk..",
    8: "..khhhhhhhhhhk..",
    9: "..khhhhhhhhhhk..",
    10: "..khhhhhhhhhhk..",
    11: "..kshhhhhhhhsk..",
    12: "..kshhhhhhhhsk..",
    13: "...kssssssssk...",
  },
};

const HATS = {
  toque: { 1: ".......ww.......", 2: "......rrrr......", 3: ".....rrrrrr.....", 4: "....rrrrrrrr....", 5: "...rrrrrrrrrr...", 6: "..wwwwwwwwwwww.." },
  santa: { 0: "...........ww...", 1: "........rrrrww..", 2: "......rrrrrr....", 3: ".....rrrrrrr....", 4: "....rrrrrrrr....", 5: "...rrrrrrrrrr...", 6: "..wwwwwwwwwwww.." },
  party: { 0: ".......yy.......", 1: ".......vv.......", 2: "......vyyv......", 3: "......vvvv......", 4: ".....vyyyyv.....", 5: ".....vvvvvv....." },
  tophat: { 0: "....GGGGGGGG....", 1: "....GGGGGGGG....", 2: "....GGGGGGGG....", 3: "....kkkyykkk....", 4: "....GGGGGGGG....", 5: "..GGGGGGGGGGGG.." },
  bunny: { 0: "....kk....kk....", 1: "...kwk....kwk...", 2: "...kqk....kqk...", 3: "...kqk....kqk...", 4: "...kwk....kwk..." },
  pilgrim: { 1: ".....kkkkkk.....", 2: ".....kkkkkk.....", 3: ".....kkkkkk.....", 4: ".....kyyyyk.....", 5: "...kkkkkkkkkk..." },
  stem: { 2: "........G.......", 3: ".......GG......." },
} satisfies Record<string, Layer>;

const MARKS = {
  scarf: { 15: ".....rrrrrr.....", 16: "...rrrrrrrrrr...", 17: "...rr..........." },
  heart: { 17: ".....rr.rr......", 18: ".....rrrrr......", 19: "......rrr.......", 20: ".......r........" },
  leaf: { 17: "........r.......", 18: "......rrrrr.....", 19: ".......rrr......", 20: "........r......." },
  jack: { 17: ".....kk..kk.....", 19: ".....k.kk.k.....", 20: "......kkkk......" },
  collar: { 16: "....wwwwwwww...." },
  summer: { 19: "..ss........ss..", 20: "..ss........ss..", 24: ".....ss..ss.....", 25: ".....ss..ss....." },
  buttons: { 17: ".......yy.......", 19: ".......yy......." },
  stripes: { 17: "...wwwwwwwwww...", 19: "..ww.wwwwww.ww..", 24: ".....ww..ww....." },
  // Collar, chest band and hem in the jersey's trim colour (`J`).
  trim: { 16: "......JJJJ......", 18: ".....JJJJJJ.....", 21: ".....JJJJJJ....." },
} satisfies Record<string, Layer>;

/** Marks on the front of the shirt, hidden when Ziggy faces away. */
const FRONT_MARKS = new Set<keyof typeof MARKS>(["heart", "leaf", "jack", "buttons"]);

interface Outfit {
  shirt: string;
  pants: string;
  shoes: string;
  hat?: keyof typeof HATS;
  marks?: (keyof typeof MARKS)[];
}

const OUTFITS: Record<OutfitId, Outfit> = {
  winter: { shirt: "#3b6fb6", pants: "#3a3f58", shoes: "#5a3b2a", hat: "toque", marks: ["scarf"] },
  spring: { shirt: "#f2c14e", pants: "#4f7cac", shoes: "#2e8b57", marks: ["buttons"] },
  summer: { shirt: "#ff8a65", pants: "#4f86c6", shoes: "#f2c14e", marks: ["summer"] },
  fall: { shirt: "#b5651d", pants: "#3a3f58", shoes: "#5a3b2a" },
  newyear: { shirt: "#5b3fa8", pants: "#2b2233", shoes: "#2b2233", hat: "party" },
  valentines: { shirt: "#f5a3c0", pants: "#3a3f58", shoes: "#5a3b2a", marks: ["heart"] },
  stpatricks: { shirt: "#2e8b57", pants: "#3a3f58", shoes: "#2b2233", hat: "tophat" },
  easter: { shirt: "#c9e7a7", pants: "#b9a3e3", shoes: "#f5a3c0", hat: "bunny" },
  canada: { shirt: "#ffffff", pants: "#d83b3b", shoes: "#2b2233", marks: ["leaf"] },
  thanksgiving: { shirt: "#7a4a2a", pants: "#2b2233", shoes: "#2b2233", hat: "pilgrim", marks: ["collar"] },
  halloween: { shirt: "#e8772e", pants: "#2b2233", shoes: "#2b2233", hat: "stem", marks: ["jack"] },
  christmas: { shirt: "#d83b3b", pants: "#2e8b57", shoes: "#2b2233", hat: "santa" },
  // Barefoot: the shoes take the skin colour.
  pajamas: { shirt: "#8fb3e0", pants: "#8fb3e0", shoes: "#f4c9a3", marks: ["stripes"] },
  // The shirt and trim colours are the team's, given to `composeCharacter`.
  jersey: { shirt: "#6b7280", pants: "#3a3f58", shoes: "#2b2233", marks: ["trim"] },
};

export interface CharacterSprite {
  grid: string[];
  palette: Record<string, string>;
}

function overlay(rows: string[], layer: Layer): void {
  for (const [i, row] of Object.entries(layer)) {
    const idx = Number(i);
    rows[idx] = rows[idx]
      .split("")
      .map((ch, x) => (row[x] && row[x] !== "." ? row[x] : ch))
      .join("");
  }
}

/** Frames each step of a hobby's animation lasts, at the panel's 200 ms frame. */
const PROP_FRAMES: Record<Hobby, number> = { read: 15, game: 2, paint: 3, music: 1 };
const INVENTED_PROP_FRAMES = 3;
/** Where an invented prop's 12x10 drawing sits on the body grid: in front of his hands, or on his lap sitting. */
const INVENTED_PROP_COL = 2;
const INVENTED_PROP_ROW = 14;

function inventedLayer(frame: string[]): Layer {
  const pad = ".".repeat(INVENTED_PROP_COL);
  return Object.fromEntries(frame.map((row, i) => [INVENTED_PROP_ROW + i, pad + row]));
}

/**
 * Ziggy in an outfit with a face; holding something (`hold`), his body and
 * props follow it, animated by `frame`. A jersey takes its colours from
 * `jersey`.
 */
export function composeCharacter(
  outfitId: OutfitId,
  face: Face,
  hold?: Hold,
  frame = 0,
  jersey?: JerseyColours,
): CharacterSprite {
  const outfit = OUTFITS[outfitId];
  const invented = typeof hold === "object" ? hold : undefined;
  const sits = hold === "read" || hold === "game" || invented?.posture === "sit";
  const grid = (sits ? SIT : hold === "cheer" ? CHEER : BODY).slice();
  overlay(grid, FACES[face]);
  // Sitting folds the legs away, so only the upper body's marks show.
  const lastRow = grid.length === SIT_H ? 21 : grid.length - 1;
  for (const mark of outfit.marks ?? []) {
    if (face === "back" && FRONT_MARKS.has(mark)) continue;
    overlay(grid, Object.fromEntries(Object.entries(MARKS[mark]).filter(([row]) => Number(row) <= lastRow)));
  }
  if (invented) {
    overlay(grid, inventedLayer(invented.frames[Math.floor(frame / INVENTED_PROP_FRAMES) % invented.frames.length]));
  } else if (typeof hold === "string" && hold !== "cheer") {
    const frames = PROPS[hold];
    overlay(grid, frames[Math.floor(frame / PROP_FRAMES[hold]) % frames.length]);
  }
  if (outfit.hat) overlay(grid, HATS[outfit.hat]);
  const step = Math.floor(frame / 5);
  return {
    grid,
    palette: {
      ...BASE_PALETTE,
      t: outfitId === "jersey" && jersey ? jersey.body : outfit.shirt,
      J: jersey?.trim ?? "#e5e7eb",
      p: outfit.pants,
      b: outfit.shoes,
      Z: GAME_SCREEN[step % GAME_SCREEN.length],
      R: PAINT[Math.floor(step / 6) % PAINT.length],
      ...invented?.palette,
    },
  };
}
