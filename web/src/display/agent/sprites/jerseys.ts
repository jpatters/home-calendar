/** The two colours of a team jersey: the body, and the stripes on the collar, chest and hem. */
export interface JerseyColours {
  body: string;
  trim: string;
}

export type Sport = "hockey" | "baseball";

const WHITE = "#f4f4f4";
const DARK = "#2a2a2e";

// Approximate jersey colours: the NHL teams' home jerseys, and the MLB teams'
// coloured alternate jerseys (their home jerseys are all white, which would
// make the teams look alike). A team whose colour is black is dark grey, so
// it does not vanish into Ziggy's outline. The leagues share abbreviations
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
    AZ: { body: "#a71930", trim: "#e3d4ad" },
    ARI: { body: "#a71930", trim: "#e3d4ad" },
    ATH: { body: "#00674f", trim: "#efb21e" },
    OAK: { body: "#00674f", trim: "#efb21e" },
    ATL: { body: "#ce1141", trim: "#13274f" },
    BAL: { body: "#df4601", trim: DARK },
    BOS: { body: "#bd3039", trim: "#0c2340" },
    CHC: { body: "#0e3386", trim: "#cc3433" },
    CWS: { body: DARK, trim: "#c4ced4" },
    CIN: { body: "#c6011f", trim: WHITE },
    CLE: { body: "#0c2340", trim: "#e31937" },
    COL: { body: "#33006f", trim: "#c4ced4" },
    DET: { body: "#0c2340", trim: "#fa4616" },
    HOU: { body: "#eb6e1f", trim: "#002d62" },
    KC: { body: "#004687", trim: "#bd9b60" },
    LAA: { body: "#ba0021", trim: "#003263" },
    LAD: { body: "#005a9c", trim: WHITE },
    MIA: { body: "#00a3e0", trim: DARK },
    MIL: { body: "#12284b", trim: "#ffc52f" },
    MIN: { body: "#002b5c", trim: "#d31145" },
    NYM: { body: "#002d72", trim: "#ff5910" },
    NYY: { body: "#0c2340", trim: "#c4ced3" },
    PHI: { body: "#e81828", trim: "#002d72" },
    PIT: { body: DARK, trim: "#fdb827" },
    SD: { body: "#5a3a22", trim: "#ffc425" },
    SF: { body: "#fd5a1e", trim: DARK },
    SEA: { body: "#005c5c", trim: "#c4ced4" },
    STL: { body: "#c41e3a", trim: "#fedb00" },
    TB: { body: "#092c5c", trim: "#8fbce6" },
    TEX: { body: "#003278", trim: "#c0111f" },
    TOR: { body: "#2f6fd6", trim: WHITE },
    WSH: { body: "#ab0003", trim: "#14225a" },
  },
};

/** The jersey of an unlisted team. */
const NEUTRAL: JerseyColours = { body: "#6b7280", trim: "#e5e7eb" };

export function jerseyColours(sport: Sport, abbr: string): JerseyColours {
  return JERSEYS[sport][abbr] ?? NEUTRAL;
}
