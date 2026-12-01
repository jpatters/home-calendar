import { describe, expect, test } from "vitest";
import { clearSkyIrradiance, solarElevation } from "./sun";

// Within half a degree: the formula is a low-precision approximation, and the
// reference values below are textbook ones (90 - latitude +- declination).
const DEGREES = 0;

describe("solarElevation", () => {
  test("at solar noon on the equinox the sun is 90 degrees minus the latitude high", () => {
    // 2026-03-20 12:07 UTC is solar noon on the Greenwich meridian (equation of time about -7 minutes).
    expect(solarElevation(new Date(Date.UTC(2026, 2, 20, 12, 7)), 45, 0)).toBeCloseTo(45, DEGREES);
  });

  test("at solar noon on the June solstice it is 23.4 degrees higher", () => {
    expect(solarElevation(new Date(Date.UTC(2026, 5, 21, 12, 2)), 45, 0)).toBeCloseTo(68.4, DEGREES);
  });

  test("at solar noon on the December solstice it is 23.4 degrees lower", () => {
    expect(solarElevation(new Date(Date.UTC(2026, 11, 21, 11, 58)), 45, 0)).toBeCloseTo(21.6, DEGREES);
  });

  test("west longitudes reach solar noon later in UTC", () => {
    // 90 degrees west is six hours behind Greenwich.
    expect(solarElevation(new Date(Date.UTC(2026, 2, 20, 18, 7)), 45, -90)).toBeCloseTo(45, DEGREES);
    expect(solarElevation(new Date(Date.UTC(2026, 2, 20, 12, 7)), 45, -90)).toBeLessThan(5);
  });

  test("east longitudes reach solar noon earlier in UTC", () => {
    expect(solarElevation(new Date(Date.UTC(2026, 2, 20, 6, 7)), 45, 90)).toBeCloseTo(45, DEGREES);
  });

  test("at solar midnight the sun is as far below the horizon as it is high at noon", () => {
    expect(solarElevation(new Date(Date.UTC(2026, 2, 21, 0, 7)), 45, 0)).toBeCloseTo(-45, DEGREES);
  });

  test("in the southern hemisphere the sun is high in December", () => {
    expect(solarElevation(new Date(Date.UTC(2026, 11, 21, 11, 58)), -35, 0)).toBeCloseTo(78.4, DEGREES);
  });
});

describe("clearSkyIrradiance", () => {
  test("with the sun overhead it is about 1037 W/m2", () => {
    expect(clearSkyIrradiance(90)).toBeCloseTo(1037.2, 0);
  });

  test("with the sun 30 degrees up it is about 490 W/m2", () => {
    expect(clearSkyIrradiance(30)).toBeCloseTo(489.9, 0);
  });

  test("with the sun at or below the horizon it is zero", () => {
    expect(clearSkyIrradiance(0)).toBe(0);
    expect(clearSkyIrradiance(-20)).toBe(0);
  });
});
