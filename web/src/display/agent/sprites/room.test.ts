import { describe, expect, test } from "vitest";
import { CAGE, roomRects, type Rect, type RoomInput } from "./room";

const base: RoomInput = { sky: "day", conditions: "none", biscuit: "nap", tick: 3, blanket: "#5b7fd6" };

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
