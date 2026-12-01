import { describe, expect, test } from "vitest";
import { JERSEYS, jerseyColours } from "./jerseys";
import { composeCharacter } from "./character";

const NHL =
  "ANA BOS BUF CGY CAR CHI COL CBJ DAL DET EDM FLA LAK MIN MTL NSH NJD NYI NYR OTT PHI PIT SEA SJS STL TBL TOR UTA VAN VGK WSH WPG".split(
    " ",
  );
const MLB =
  "AZ ATH ATL BAL BOS CHC CWS CIN CLE COL DET HOU KC LAA LAD MIA MIL MIN NYM NYY PHI PIT SD SF SEA STL TB TEX TOR WSH".split(
    " ",
  );

describe("jersey colours", () => {
  test("every NHL and MLB team has colours", () => {
    expect(NHL).toHaveLength(32);
    expect(MLB).toHaveLength(30);
    for (const abbr of NHL) expect(JERSEYS.hockey[abbr], `hockey ${abbr}`).toBeDefined();
    for (const abbr of MLB) expect(JERSEYS.baseball[abbr], `baseball ${abbr}`).toBeDefined();
  });

  test("the two leagues' TOR are different teams", () => {
    expect(jerseyColours("hockey", "TOR")).not.toEqual(jerseyColours("baseball", "TOR"));
  });

  test("a team that is not in the table gets one neutral jersey", () => {
    expect(jerseyColours("hockey", "XXX")).toEqual(jerseyColours("baseball", "YYY"));
  });

  test("no baseball jersey is white", () => {
    for (const [abbr, c] of Object.entries(JERSEYS.baseball)) expect(c.body.toLowerCase(), abbr).not.toBe("#f4f4f4");
  });

  test("no jersey is the Canada Day shirt or the outline colour", () => {
    for (const [sport, league] of Object.entries(JERSEYS))
      for (const [abbr, c] of Object.entries(league)) {
        expect(c.body.toLowerCase(), `${sport} ${abbr}`).not.toBe("#ffffff");
        expect(c.body.toLowerCase(), `${sport} ${abbr}`).not.toBe("#2b2233");
      }
  });

  test("every colour is a hex colour", () => {
    for (const league of Object.values(JERSEYS))
      for (const c of Object.values(league)) {
        expect(c.body).toMatch(/^#[0-9a-f]{6}$/i);
        expect(c.trim).toMatch(/^#[0-9a-f]{6}$/i);
      }
  });
});

describe("the jersey drawing", () => {
  const colours = { body: "#00205b", trim: "#fefefe" };

  test("the shirt is the body colour and the trim has its own", () => {
    const { palette } = composeCharacter("jersey", "idle", undefined, 0, colours);
    expect(palette.t).toBe("#00205b");
    expect(palette.J).toBe("#fefefe");
  });

  test("trim shows on the collar, the chest and the hem", () => {
    const { grid } = composeCharacter("jersey", "idle", undefined, 0, colours);
    expect(grid.flatMap((row, i) => (row.includes("J") ? [i] : []))).toEqual([16, 18, 21]);
  });

  test("a season outfit has no trim", () => {
    const { grid } = composeCharacter("summer", "idle");
    expect(grid.some((row) => row.includes("J"))).toBe(false);
  });

  test("the trim shows when he sits and when he cheers", () => {
    for (const hold of ["read", "cheer"] as const) {
      const { grid } = composeCharacter("jersey", "idle", hold, 0, colours);
      expect(grid.some((row) => row.includes("J")), hold).toBe(true);
    }
  });
});
