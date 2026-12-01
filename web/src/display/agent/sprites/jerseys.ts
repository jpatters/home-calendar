/** The two colours of a team jersey: the body, and the stripes on the collar, chest and hem. */
export interface JerseyColours {
  body: string;
  trim: string;
}

export type Sport = "hockey" | "baseball";

const WHITE = "#f4f4f4";
const DARK = "#2a2a2e";

// Each team's home jersey, approximately. The leagues share abbreviations
// (TOR is the Maple Leafs and the Blue Jays), so the table is keyed by sport
// first. Abbreviations are the ones the NHL web API and the MLB stats API
// return. ARI and OAK are the MLB's earlier abbreviations for the
// Diamondbacks and the Athletics.
export const JERSEYS: Record<Sport, Record<string, JerseyColours>> = {
  hockey: {
    ANA: { body: "#f47a38", trim: "#111111" },
    BOS: { body: DARK, trim: "#ffb81c" },
    BUF: { body: "#003087", trim: "#ffb81c" },
    CGY: { body: "#c8102e", trim: "#f1be48" },
    CAR: { body: "#cc0000", trim: "#111111" },
    CHI: { body: "#cf0a2c", trim: "#111111" },
    COL: { body: "#6f263d", trim: "#236192" },
    CBJ: { body: "#002654", trim: "#ce1126" },
    DAL: { body: "#006847", trim: "#8f8f8c" },
    DET: { body: "#ce1126", trim: WHITE },
    EDM: { body: "#041e42", trim: "#ff4c00" },
    FLA: { body: "#c8102e", trim: "#041e42" },
    LAK: { body: DARK, trim: "#a2aaad" },
    MIN: { body: "#154734", trim: "#a6192e" },
    MTL: { body: "#af1e2d", trim: "#192168" },
    NSH: { body: "#ffb81c", trim: "#041e42" },
    NJD: { body: "#ce1126", trim: "#111111" },
    NYI: { body: "#00539b", trim: "#f47d30" },
    NYR: { body: "#0038a8", trim: "#ce1126" },
    OTT: { body: "#c8102e", trim: "#111111" },
    PHI: { body: "#f74902", trim: "#111111" },
    PIT: { body: DARK, trim: "#fcb514" },
    SEA: { body: "#001628", trim: "#99d9d9" },
    SJS: { body: "#006d75", trim: "#ea7200" },
    STL: { body: "#002f87", trim: "#fcb514" },
    TBL: { body: "#002868", trim: WHITE },
    TOR: { body: "#00205b", trim: WHITE },
    UTA: { body: "#6cace4", trim: "#111111" },
    VAN: { body: "#00205b", trim: "#00843d" },
    VGK: { body: "#333f42", trim: "#b4975a" },
    WSH: { body: "#c8102e", trim: "#041e42" },
    WPG: { body: "#041e42", trim: "#ac162c" },
  },
  baseball: {
    AZ: { body: WHITE, trim: "#a71930" },
    ARI: { body: WHITE, trim: "#a71930" },
    ATH: { body: WHITE, trim: "#003831" },
    OAK: { body: WHITE, trim: "#003831" },
    ATL: { body: WHITE, trim: "#ce1141" },
    BAL: { body: WHITE, trim: "#df4601" },
    BOS: { body: WHITE, trim: "#bd3039" },
    CHC: { body: WHITE, trim: "#0e3386" },
    CWS: { body: WHITE, trim: "#27251f" },
    CIN: { body: WHITE, trim: "#c6011f" },
    CLE: { body: WHITE, trim: "#e31937" },
    COL: { body: WHITE, trim: "#33006f" },
    DET: { body: WHITE, trim: "#0c2340" },
    HOU: { body: WHITE, trim: "#eb6e1f" },
    KC: { body: WHITE, trim: "#004687" },
    LAA: { body: WHITE, trim: "#ba0021" },
    LAD: { body: WHITE, trim: "#005a9c" },
    MIA: { body: WHITE, trim: "#00a3e0" },
    MIL: { body: WHITE, trim: "#12284b" },
    MIN: { body: WHITE, trim: "#002b5c" },
    NYM: { body: WHITE, trim: "#002d72" },
    NYY: { body: WHITE, trim: "#0c2340" },
    PHI: { body: WHITE, trim: "#e81828" },
    PIT: { body: WHITE, trim: "#fdb827" },
    SD: { body: WHITE, trim: "#2f241d" },
    SF: { body: WHITE, trim: "#fd5a1e" },
    SEA: { body: WHITE, trim: "#005c5c" },
    STL: { body: WHITE, trim: "#c41e3a" },
    TB: { body: WHITE, trim: "#092c5c" },
    TEX: { body: WHITE, trim: "#003278" },
    TOR: { body: WHITE, trim: "#134a8e" },
    WSH: { body: WHITE, trim: "#ab0003" },
  },
};

/** The jersey of an unlisted team. */
const NEUTRAL: JerseyColours = { body: "#6b7280", trim: "#e5e7eb" };

export function jerseyColours(sport: Sport, abbr: string): JerseyColours {
  return JERSEYS[sport][abbr] ?? NEUTRAL;
}
