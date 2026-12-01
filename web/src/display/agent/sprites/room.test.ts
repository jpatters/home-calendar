import { describe, expect, test } from "vitest";
import { SLEEP_VISIBLE_ROWS, CHAR_H, CHAR_W } from "./character";
import {
  BEDSIDE_X,
  CAGE,
  HOBBY_X,
  INVENTED_X,
  LAMP,
  LOOKOUT_X,
  ROOM_H,
  ROOM_W,
  SLEEP_X,
  SLEEP_Y,
  STAND_Y,
  WANDER_MAX_X,
  WANDER_MIN_X,
  dimPalette,
  roomRects,
  type Rect,
  type RoomInput,
} from "./room";

const base: RoomInput = {
  sky: "day",
  conditions: "none",
  wind: "calm",
  leaves: true,
  biscuit: "nap",
  tick: 3,
  blanket: "#5b7fd6",
};

function lit(overrides: Partial<RoomInput> = {}): Rect[] {
  return roomRects({ ...base, ...overrides });
}

function dark(overrides: Partial<RoomInput> = {}): Rect[] {
  return roomRects({ ...base, ...overrides, dark: true });
}

const channels = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

/** WCAG relative luminance, 0 (black) to 1 (white). */
function luminance(hex: string): number {
  const [r, g, b] = channels(hex).map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

const contrast = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

const FRAME = "#f7f3ee";

// The window pane: the sky and weather drawn inside the frame.
const PANE = { x: 10, y: 9, w: 30, h: 26 };
// A raindrop at the bottom may reach past the pane, under the sill, so a shape
// counts as in the pane when it starts there.
const inPane = (r: Rect) => r.x >= PANE.x && r.x + r.w <= PANE.x + PANE.w && r.y >= PANE.y && r.y < PANE.y + PANE.h;
const skyRows = (rects: Rect[]) => rects.filter((r) => r.x === PANE.x && r.w === PANE.w && r.h === 1);

describe("roomRects with the lights off", () => {
  test("draws the same shapes in the same places", () => {
    const geometry = (rects: Rect[]) => rects.map(({ x, y, w, h }) => ({ x, y, w, h }));
    expect(geometry(dark())).toEqual(geometry(lit()));
  });

  test.each(["day", "dusk", "night"] as const)("the %s sky in the window keeps its colours", (sky) => {
    expect(skyRows(dark({ sky }))).toEqual(skyRows(lit({ sky })));
    expect(skyRows(lit({ sky }))).toHaveLength(26);
  });

  test.each(["rain", "snow", "fog", "thunder", "overcast", "partly"] as const)(
    "the %s weather in the window keeps its colours",
    (conditions) => {
      const litRects = lit({ conditions });
      const darkRects = dark({ conditions });
      const inWindow = Array.from(litRects, (_, i) => i).filter((i) => inPane(litRects[i]) && litRects[i].fill !== FRAME);
      expect(inWindow.length).toBeGreaterThan(26);
      for (const i of inWindow) expect(darkRects[i]).toEqual(litRects[i]);
    },
  );

  test("everything outside the window pane is darker", () => {
    const litRects = lit({ conditions: "rain" });
    const darkRects = dark({ conditions: "rain" });
    litRects.forEach((r, i) => {
      if (inPane(r) && r.fill !== FRAME) return;
      expect(luminance(darkRects[i].fill), `rect ${i} (${r.fill})`).toBeLessThan(luminance(r.fill));
    });
  });

  test("the window frame is dimmed with the wall, so the pane is the brightest thing", () => {
    expect(lit().some((r) => r.fill === FRAME)).toBe(true);
    expect(dark().some((r) => r.fill === FRAME)).toBe(false);
  });

  test.each(["day", "dusk"] as const)("the %s sky is brighter than the dark wall", (sky) => {
    const wall = dark({ sky })[0].fill;
    const topOfSky = skyRows(dark({ sky }))[0].fill;
    expect(luminance(topOfSky)).toBeGreaterThan(luminance(wall));
  });

  test("the wall, floor and Biscuit lose most of their light and take a cool tint", () => {
    const litRects = lit();
    const darkRects = dark();
    const wall = darkRects[0].fill;
    expect(luminance(wall)).toBeLessThan(luminance(litRects[0].fill) / 3);
    const [r, , b] = channels(wall);
    expect(b).toBeGreaterThan(r);
    const floor = darkRects.find((rect, i) => rect.y === 54 && litRects[i].fill === "#a8714a")!;
    expect(luminance(floor.fill)).toBeLessThan(luminance("#a8714a") / 3);
    expect(darkRects.some((rect) => rect.fill === "#e0a055")).toBe(false);
  });

  test("shapes stay readable: outlines against the wall and the floor against the wall", () => {
    const darkRects = dark();
    const litRects = lit();
    const wall = darkRects[0].fill;
    const ink = darkRects[litRects.findIndex((r) => r.fill === "#2b2233")].fill;
    const floor = darkRects.find((_, i) => litRects[i].fill === "#a8714a")!.fill;
    expect(contrast(wall, ink)).toBeGreaterThan(1.5);
    expect(contrast(wall, floor)).toBeGreaterThan(1.1);
  });

  test("a lit room is drawn as before", () => {
    expect(roomRects({ ...base, dark: false })).toEqual(lit());
  });
});

describe("roomRects Biscuit", () => {
  const states = ["nap", "wheel", "eat", "drink", "groom", "peek", "dig"] as const;
  const drawn = (biscuit: (typeof states)[number], tick = 3) => JSON.stringify(lit({ biscuit, tick }));

  test("each state is drawn differently", () => {
    expect(new Set(states.map((s) => drawn(s))).size).toBe(states.length);
  });

  test.each(states)("%s is dimmed with the lights off, in the same places", (biscuit) => {
    const l = lit({ biscuit });
    const d = dark({ biscuit });
    expect(d).toHaveLength(l.length);
    expect(d.filter((r, i) => r.fill !== l[i].fill).length).toBeGreaterThan(0);
    d.forEach((r, i) => {
      if (inPane(r)) return;
      expect(luminance(r.fill)).toBeLessThanOrEqual(luminance(l[i].fill));
    });
  });

  test.each(["eat", "drink", "groom", "dig", "peek", "wheel"] as const)("%s has two frames", (biscuit) => {
    expect(drawn(biscuit, 0)).not.toBe(drawn(biscuit, 1));
  });

  test("she stays inside her cage", () => {
    const cage = CAGE;
    const nap = lit({ biscuit: "nap" }).map((r) => JSON.stringify(r));
    for (const biscuit of states) {
      for (const r of lit({ biscuit }).filter((r) => !nap.includes(JSON.stringify(r)))) {
        expect(r.x).toBeGreaterThanOrEqual(cage.x);
        expect(r.x + r.w).toBeLessThanOrEqual(cage.x + cage.w);
        expect(r.y).toBeGreaterThanOrEqual(cage.y);
        expect(r.y + r.h).toBeLessThanOrEqual(cage.y + cage.h);
      }
    }
  });

  test("the cage box is the box around the drawn cage", () => {
    const inShelfArea = lit({ biscuit: "nap" }).filter(
      (r) => r.x >= 78 && r.x + r.w <= 104 && r.y >= 8 && r.y + r.h <= 28 && r.fill !== "#7a4a2a",
    );
    const left = Math.min(...inShelfArea.map((r) => r.x));
    const top = Math.min(...inShelfArea.map((r) => r.y));
    const right = Math.max(...inShelfArea.map((r) => r.x + r.w));
    const bottom = Math.max(...inShelfArea.map((r) => r.y + r.h));
    expect(CAGE).toEqual({ x: left, y: top, w: right - left, h: bottom - top });
  });
});

describe("roomRects tree outside the window", () => {
  const TRUNK = "#6b4528";
  const LEAVES = ["#4a9d52", "#6cc16f"];
  const SUN = "#ffd84a";
  const MOON = "#f5f0d0";
  const winds = ["calm", "breeze", "windy", "strong"] as const;
  const ticks = Array.from({ length: 80 }, (_, i) => i);

  const tree = (overrides: Partial<RoomInput> = {}) =>
    lit(overrides).filter((r) => r.fill === TRUNK || LEAVES.includes(r.fill));
  const leaves = (overrides: Partial<RoomInput> = {}) => tree(overrides).filter((r) => LEAVES.includes(r.fill));
  const area = (rects: Rect[]) => rects.reduce((sum, r) => sum + r.w * r.h, 0);
  const overlaps = (a: Rect, b: Rect) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

  /** Where the top of the tree is, left to right; the top is what the wind moves furthest. */
  function topOfTree(overrides: Partial<RoomInput>): number {
    const rects = tree(overrides);
    const top = Math.min(...rects.map((r) => r.y));
    const row = rects.filter((r) => r.y === top);
    return row.reduce((sum, r) => sum + r.x + r.w / 2, 0) / row.length;
  }
  const positions = (wind: RoomInput["wind"]) => ticks.map((tick) => topOfTree({ wind, tick }));
  const range = (xs: number[]) => Math.max(...xs) - Math.min(...xs);
  const moves = (xs: number[]) => xs.filter((x, i) => i > 0 && x !== xs[i - 1]).length;

  test("a tree stands in the window, with and without leaves", () => {
    expect(tree({ leaves: true }).length).toBeGreaterThan(0);
    expect(tree({ leaves: false }).length).toBeGreaterThan(0);
  });

  test("it has leaves in the warm months and is bare in winter", () => {
    expect(leaves({ leaves: true }).length).toBeGreaterThan(0);
    expect(leaves({ leaves: false })).toEqual([]);
    expect(area(tree({ leaves: false }))).toBeLessThan(area(tree({ leaves: true })));
  });

  test("its crown is wider than its trunk, which stands under the middle of the crown", () => {
    const width = (rects: Rect[]) => Math.max(...rects.map((r) => r.x + r.w)) - Math.min(...rects.map((r) => r.x));
    const middle = (rects: Rect[]) => (Math.max(...rects.map((r) => r.x + r.w)) + Math.min(...rects.map((r) => r.x))) / 2;
    const trunk = tree().filter((r) => r.fill === TRUNK);
    expect(width(trunk)).toBeLessThanOrEqual(3);
    expect(width(leaves())).toBeGreaterThanOrEqual(7);
    expect(middle(trunk)).toBe(middle(leaves()));
  });

  test.each(winds)("in %s wind it stays inside the pane, at its right side", (wind) => {
    for (const tick of ticks) {
      for (const r of tree({ wind, tick })) {
        expect(inPane(r), JSON.stringify(r)).toBe(true);
        expect(r.x).toBeGreaterThanOrEqual(PANE.x + PANE.w / 2);
      }
    }
  });

  test.each(winds)("in %s wind it covers little of the window and never the sun or the moon", (wind) => {
    for (const leaves of [true, false]) {
      for (const tick of ticks) {
        expect(area(tree({ wind, tick, leaves }))).toBeLessThan(PANE.w * PANE.h * 0.1);
        const day = lit({ wind, tick, leaves, sky: "day" });
        const night = lit({ wind, tick, leaves, sky: "night" });
        const treeRects = (rects: Rect[]) => rects.filter((r) => r.fill === TRUNK || LEAVES.includes(r.fill));
        for (const [rects, fill] of [[day, SUN], [night, MOON]] as const) {
          const bodies = rects.filter((r) => r.fill === fill);
          expect(bodies.length).toBeGreaterThan(0);
          for (const body of bodies) for (const t of treeRects(rects)) expect(overlaps(body, t)).toBe(false);
        }
      }
    }
  });

  test.each(["rain", "snow", "fog", "thunder", "overcast", "partly"] as const)(
    "it stands in the window with %s",
    (conditions) => {
      expect(tree({ conditions }).length).toBeGreaterThan(0);
    },
  );

  test.each([
    ["rain", "#dbe9ff"],
    ["thunder", "#dbe9ff"],
    ["fog", "#e8ebf0"],
  ] as const)("%s is drawn in front of the tree", (conditions, fill) => {
    const rects = lit({ conditions });
    const lastTreeRect = rects.map((r) => r.fill === TRUNK || LEAVES.includes(r.fill)).lastIndexOf(true);
    const inFront = rects.filter((r, i) => r.fill === fill && inPane(r) && i > lastTreeRect);
    expect(inFront.length).toBe(rects.filter((r) => r.fill === fill && inPane(r)).length);
    expect(inFront.length).toBeGreaterThan(0);
  });

  test("in calm air it does not move", () => {
    expect(new Set(ticks.map((tick) => JSON.stringify(tree({ wind: "calm", tick })))).size).toBe(1);
  });

  test.each(["breeze", "windy", "strong"] as const)("in %s wind it is drawn at different positions over time", (wind) => {
    expect(new Set(ticks.map((tick) => JSON.stringify(tree({ wind, tick })))).size).toBeGreaterThan(2);
  });

  test("it sways to both sides of where it stands in calm air", () => {
    const still = topOfTree({ wind: "calm" });
    for (const wind of ["breeze", "windy", "strong"] as const) {
      expect(Math.min(...positions(wind))).toBeLessThan(still);
      expect(Math.max(...positions(wind))).toBeGreaterThan(still);
    }
  });

  test("the harder the wind, the wider the sway", () => {
    const widths = winds.map((wind) => range(positions(wind)));
    expect(widths[0]).toBe(0);
    expect(widths[1]).toBeGreaterThan(widths[0]);
    expect(widths[2]).toBeGreaterThan(widths[1]);
    expect(widths[3]).toBeGreaterThan(widths[2]);
  });

  test("the harder the wind, the faster the sway", () => {
    const [, breeze, windy, strong] = winds.map((wind) => moves(positions(wind)));
    expect(breeze).toBeGreaterThan(0);
    expect(windy).toBeGreaterThan(breeze);
    expect(strong).toBeGreaterThan(windy);
  });

  test("the foot of the tree stays put while the top sways", () => {
    const foot = (tick: number) => {
      const rects = tree({ wind: "strong", tick, leaves: false });
      const bottom = Math.max(...rects.map((r) => r.y + r.h));
      return rects.filter((r) => r.y + r.h === bottom).map((r) => r.x);
    };
    expect(new Set(ticks.map((tick) => JSON.stringify(foot(tick)))).size).toBe(1);
  });

  test.each(winds)("with the lights off it is lit by the window in %s wind", (wind) => {
    expect(dark({ wind }).filter((r) => r.fill === TRUNK || LEAVES.includes(r.fill))).toEqual(tree({ wind }));
  });
});

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}
const overlap = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
// The window with its frame, outline and sill.
const WINDOW: Box = { x: 6, y: 6, w: 38, h: 34 };

describe("roomRects lamp", () => {
  const off = () => dark();
  const on = () => dark({ lamp: true });
  const inside = (r: Rect, box: Box) => r.x >= box.x && r.x + r.w <= box.x + box.w && r.y >= box.y && r.y + r.h <= box.y + box.h;
  // The wall and its stripes are bigger than the lamp's box; the glow is translucent.
  const lampRects = (rects: Rect[]) => rects.filter((r) => inside(r, LAMP) && r.opacity === undefined);
  const WALL = ["#cfe0cf", "#c1d6c1"];

  /** The colour a viewer sees at a pixel: every rect covering it painted in order, as the display does. */
  function pixelAt(rects: Rect[], px: number, py: number): string {
    let rgb = [0, 0, 0];
    for (const r of rects) {
      if (px < r.x || px >= r.x + r.w || py < r.y || py >= r.y + r.h) continue;
      const a = r.opacity ?? 1;
      rgb = channels(r.fill).map((c, i) => c * a + rgb[i] * (1 - a));
    }
    return `#${rgb.map((c) => Math.round(c).toString(16).padStart(2, "0")).join("")}`;
  }

  // Bare wall near and far from the lamp, and bare floor.
  const NEAR_WALL = [70, 5] as const;
  const FAR_WALL = [3, 50] as const;
  const FLOOR = [3, 60] as const;

  test.each([
    ["lit", () => lit()],
    ["dark", off],
    ["dark with the lamp on", on],
  ])("the lamp stands in the room when it is %s, and fills its box", (_name, draw) => {
    const rects = lampRects(draw());
    expect(rects.length).toBeGreaterThan(4);
    const left = Math.min(...rects.map((r) => r.x));
    const top = Math.min(...rects.map((r) => r.y));
    const right = Math.max(...rects.map((r) => r.x + r.w));
    const bottom = Math.max(...rects.map((r) => r.y + r.h));
    expect({ x: left, y: top, w: right - left, h: bottom - top }).toEqual(LAMP);
  });

  test("the lamp has the same shape on or off", () => {
    const geometry = (rects: Rect[]) => rects.map(({ x, y, w, h }) => ({ x, y, w, h }));
    expect(geometry(lampRects(on()))).toEqual(geometry(lampRects(off())));
  });

  test("an unlit lamp is dimmed with the room, like the other furniture", () => {
    const brightest = (rects: Rect[]) => Math.max(...lampRects(rects).map((r) => luminance(r.fill)));
    expect(brightest(off())).toBeLessThan(brightest(lit()));
  });

  test("a lit lamp has a bright warm shade that the dark does not dim", () => {
    const brightest = (rects: Rect[]) =>
      lampRects(rects).reduce((a, r) => (luminance(r.fill) > luminance(a.fill) ? r : a));
    const shade = brightest(on());
    const [r, g, b] = channels(shade.fill);
    expect(r).toBeGreaterThan(b);
    expect(g).toBeGreaterThan(b);
    expect(luminance(shade.fill)).toBeGreaterThan(luminance(brightest(off()).fill) * 3);
    expect(luminance(shade.fill)).toBeGreaterThan(luminance(on()[0].fill) * 3);
  });

  test.each([
    ["the wall far from the lamp", FAR_WALL],
    ["the wall near the lamp", NEAR_WALL],
    ["the floor", FLOOR],
  ])("%s is lighter than in the dark room and darker than in the lit room", (_name, [x, y]) => {
    const dim = luminance(pixelAt(off(), x, y));
    const lamplit = luminance(pixelAt(on(), x, y));
    const bright = luminance(pixelAt(lit(), x, y));
    expect(lamplit).toBeGreaterThan(dim * 1.5);
    expect(lamplit).toBeLessThan(bright);
  });

  test("the glow is warm and strongest next to the lamp", () => {
    const near = pixelAt(on(), ...NEAR_WALL);
    const far = pixelAt(on(), ...FAR_WALL);
    expect(luminance(near)).toBeGreaterThan(luminance(far));
    const warmth = (hex: string) => channels(hex)[0] - channels(hex)[2];
    expect(warmth(near)).toBeGreaterThan(0);
    expect(warmth(near)).toBeGreaterThan(warmth(far));
    expect(warmth(pixelAt(off(), ...NEAR_WALL))).toBeLessThan(0);
  });

  test("the glow fades with the distance from the lamp", () => {
    // Bare wall, going right from above the lamp and between the wall's stripes.
    const along = [0, 5, 11, 17, 23].map((d) => luminance(pixelAt(on(), LAMP.x + 4 + d, LAMP.y - 8)));
    for (let i = 1; i < along.length; i++) expect(along[i]).toBeLessThanOrEqual(along[i - 1]);
    expect(along[0]).toBeGreaterThan(along[along.length - 1]);
  });

  test("turning the lamp on adds the glow on top of the same room, inside the room", () => {
    const l = off();
    const o = on();
    expect(o.length).toBeGreaterThan(l.length);
    const geometry = (rects: Rect[]) => rects.map(({ x, y, w, h }) => ({ x, y, w, h }));
    expect(geometry(o.slice(0, l.length))).toEqual(geometry(l));
    for (const glow of o.slice(l.length)) {
      expect(glow.opacity).toBeLessThan(0.5);
      expect(glow.x).toBeGreaterThanOrEqual(0);
      expect(glow.y).toBeGreaterThanOrEqual(0);
      expect(glow.x + glow.w).toBeLessThanOrEqual(ROOM_W);
      expect(glow.y + glow.h).toBeLessThanOrEqual(ROOM_H);
    }
  });

  test("the window keeps its look with the lamp on, and the glow does not reach it", () => {
    const litRects = lit({ conditions: "rain" });
    const lamplit = dark({ conditions: "rain", lamp: true });
    const inWindow = Array.from(litRects, (_, i) => i).filter((i) => inPane(litRects[i]) && litRects[i].fill !== FRAME);
    expect(inWindow.length).toBeGreaterThan(26);
    for (const i of inWindow) expect(lamplit[i]).toEqual(litRects[i]);
    const glow = lamplit.slice(dark({ conditions: "rain" }).length);
    expect(glow.length).toBeGreaterThan(0);
    for (const g of glow) expect(overlap(g, WINDOW)).toBe(false);
  });

  test("the room is dimmed less with the lamp on, and the window frame is still dimmed", () => {
    const wall = (rects: Rect[]) => luminance(rects[0].fill);
    expect(wall(on())).toBeLessThan(wall(lit()));
    expect(wall(on())).toBeGreaterThan(wall(off()) * 1.5);
    expect(on().some((r) => r.fill === FRAME)).toBe(false);
  });

  // Where Ziggy can be, from the panel's constants, as boxes of his sprite.
  const ziggy = (x: number, w = CHAR_W): Box => ({ x, y: STAND_Y - 1, w, h: CHAR_H + 1 });
  const FURNITURE: [string, Box][] = [
    ["the window", WINDOW],
    ["the calendar", { x: 49, y: 10, w: 16, h: 15 }],
    ["Biscuit's cage", CAGE],
    ["the shelf", { x: 76, y: 26, w: 30, h: 6 }],
    ["the bed", { x: 73, y: 31, w: 39, h: 27 }],
    ["the easel", { x: 3, y: 30, w: 12, h: 28 }],
    ["the rug", { x: 38, y: 62, w: 36, h: 6 }],
    ["Ziggy asleep", { x: SLEEP_X, y: SLEEP_Y, w: CHAR_W, h: SLEEP_VISIBLE_ROWS }],
    ["Ziggy wandering", ziggy(WANDER_MIN_X, WANDER_MAX_X - WANDER_MIN_X + CHAR_W)],
    ["Ziggy at the bedside", ziggy(BEDSIDE_X)],
    ["Ziggy at the window", ziggy(LOOKOUT_X)],
    ...Object.entries(HOBBY_X).map(([hobby, x]): [string, Box] => [`Ziggy ${hobby}`, ziggy(x)]),
    ...Object.entries(INVENTED_X).map(([spot, x]): [string, Box] => [`Ziggy at the ${spot} spot`, ziggy(x)]),
  ];

  test.each(FURNITURE)("the lamp does not overlap %s", (_name, box) => {
    expect(overlap(LAMP, box)).toBe(false);
  });

  test("only the wall is drawn where the lamp stands, and the lamp is drawn after it", () => {
    const all = lit();
    const first = all.findIndex((r) => inside(r, LAMP));
    const meeting = all.map((r, i) => [r, i] as const).filter(([r]) => overlap(r, LAMP) && !inside(r, LAMP));
    expect(meeting.length).toBeGreaterThan(0);
    for (const [r, i] of meeting) {
      expect(WALL).toContain(r.fill);
      expect(i).toBeLessThan(first);
    }
  });
});

describe("dimPalette", () => {
  const palette = { a: "#f4c9a3", b: "#3a5fcd", c: "#ffffff" };

  test("Ziggy is dimmed in the dark, less with the lamp on", () => {
    for (const key of Object.keys(palette) as (keyof typeof palette)[]) {
      const original = luminance(palette[key]);
      const dimmed = luminance(dimPalette(palette)[key]);
      const lamplit = luminance(dimPalette(palette, true)[key]);
      expect(dimmed).toBeLessThan(original);
      expect(lamplit).toBeGreaterThan(dimmed);
      expect(lamplit).toBeLessThan(original);
    }
  });

  test("with the lamp on Ziggy keeps more of his light than the wall does", () => {
    const skin = luminance(dimPalette(palette, true).a) / luminance(palette.a);
    const wall = luminance(roomRects({ ...base, dark: true, lamp: true })[0].fill) / luminance("#cfe0cf");
    expect(skin).toBeGreaterThan(wall * 1.3);
  });
});
