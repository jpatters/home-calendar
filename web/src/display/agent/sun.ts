const RAD = Math.PI / 180;

/** Julian day number of the Unix epoch. */
const JULIAN_DAY_AT_EPOCH = 2440587.5;
/** Julian day number of 2000-01-01 12:00 UTC (J2000.0). */
const JULIAN_DAY_AT_J2000 = 2451545;

function mod360(degrees: number): number {
  return ((degrees % 360) + 360) % 360;
}

/**
 * The sun's height above the horizon, in degrees, at a time and place
 * (latitude north and longitude east positive). The low-precision formulas of
 * the Astronomical Almanac, good to about 0.01 degrees for the years around
 * 2000-2050; atmospheric refraction is not included.
 */
export function solarElevation(when: Date, latitude: number, longitude: number): number {
  const n = when.getTime() / 86400000 + JULIAN_DAY_AT_EPOCH - JULIAN_DAY_AT_J2000;
  const meanLongitude = mod360(280.46 + 0.9856474 * n);
  const meanAnomaly = mod360(357.528 + 0.9856003 * n) * RAD;
  const eclipticLongitude = (meanLongitude + 1.915 * Math.sin(meanAnomaly) + 0.02 * Math.sin(2 * meanAnomaly)) * RAD;
  const obliquity = (23.439 - 0.0000004 * n) * RAD;
  const declination = Math.asin(Math.sin(obliquity) * Math.sin(eclipticLongitude));
  const rightAscension = Math.atan2(Math.cos(obliquity) * Math.sin(eclipticLongitude), Math.cos(eclipticLongitude));
  const greenwichSiderealTime = mod360(280.46061837 + 360.98564736629 * n);
  const hourAngle = (greenwichSiderealTime + longitude) * RAD - rightAscension;
  const lat = latitude * RAD;
  const sinElevation =
    Math.sin(lat) * Math.sin(declination) + Math.cos(lat) * Math.cos(declination) * Math.cos(hourAngle);
  return Math.asin(sinElevation) / RAD;
}

/**
 * The solar irradiance on a flat surface under a clear sky, in W/m2, with the
 * sun `elevation` degrees above the horizon (the Haurwitz clear-sky model);
 * zero with the sun at or below the horizon.
 */
export function clearSkyIrradiance(elevation: number): number {
  if (elevation <= 0) return 0;
  const sin = Math.sin(elevation * RAD);
  return 1098 * sin * Math.exp(-0.057 / sin);
}
