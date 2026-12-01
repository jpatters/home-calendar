# Noridoc: weather

Path: @/internal/weather

### Overview

- Supplies the weather widget's `WeatherSnapshot`: current conditions and a 7-day forecast from Open-Meteo, optionally overlaid with live readings from a local Ecowitt gateway, plus the geocoding search used by the admin Weather panel.
- One `Fetcher` holds the latest snapshot in memory. `Snapshot()` returns a copy (including the `Station` block), so callers never share memory with the fetcher.

### How it fits into the larger codebase

```
 internal/server  weather.New(onUpdate) -> Hub.Broadcast("weather" frame)
        |  Start(ctx, cfg.Weather, interval) / Stop() on every config save
        v
 Fetcher.loop          every interval: GET api.open-meteo.com/v1/forecast  --> openMeteoSnap
 Fetcher.loopEcowitt   every 60 s (only when Weather.EcowittURL is set):
                       GET <EcowittURL> (/get_livedata_info)               --> ecowittReading
        |
        v
 publish -> mergedLocked: openMeteoSnap + fresh ecowittReading -> snapshot -> onUpdate
```

- @/internal/server starts the fetcher when the weather widget is enabled and reads `Snapshot()` for `GET /api/weather`, the websocket snapshot frame and the agent (`get_weather`, the diary's facts).
- `Weather.EcowittURL` and `WeatherSnapshot.Station` are defined in @/internal/types; @/web/src/display shows the station in the weather modal.

### Core Implementation

- Open-Meteo: `fetch` requests current conditions and 7 daily rows in the configured timezone and builds the snapshot with `toSnapshot`. Temperatures are in the configured units (the `...C` field names are historical).
- Ecowitt: `fetchEcowitt` polls the gateway every `ecowittInterval` (60 s) with the fetcher's HTTP client. `readEcowitt` accepts a 200 response of at most `maxEcowittBodyBytes` (1 MB), parses it with `parseEcowittLiveData` and needs at least one outdoor or indoor sensor in it. Any other outcome is logged with an `ecowitt:` prefix and counts as "no reading".
- `parseEcowittLiveData` converts everything to metric (C, m/s, mm, hPa). `HasOutdoor` is only set when temperature, humidity or wind speed parses, `HasIndoor` when indoor temperature, humidity or pressure parses, and `HasRain` when the rain rate parses (so a rate of 0 is a reading and a missing or `--` rate is not). `HasSolar` is set only when the solar value is in W/m2 (so a night-time 0 is a reading); klux, fc or a missing unit leave `HasSolar` false and the value 0, and are never converted. Consumers must check `HasSolar` (`hasSolar` in JSON) before using `SolarWM2`.
- `mergeEcowitt` overlays outdoor temperature, humidity and wind speed onto `Current` (converted to the configured units) and attaches a `Station` block with the detail set. Weather code, apparent temperature, sunrise/sunset, the forecast and `Current.Precipitation` stay Open-Meteo's: its precipitation is millimetres over the last hour, which is not the gateway's rain rate, so the rate lives on `Station.RainRate`.
- Freshness: a reading is merged only while it is no older than `ecowittMaxAge` (5 minutes). Each good reading arms a one-shot timer (`time.AfterFunc`, replacing the previous one). When it fires, `expireEcowitt` discards that reading and calls `onUpdate` with the plain Open-Meteo snapshot (no `Station`), so displays do not wait for the next Open-Meteo poll. The timer does not depend on a poll returning, so a hung gateway request does not delay it. The first successful poll afterwards brings the overlay back. `Snapshot()` also checks the reading's age, so it never returns a `Station` older than `ecowittMaxAge`, even in the short gap before the timer runs.
- Ordering: every snapshot is made and handed to `onUpdate` inside `publish` (and `expireEcowitt`) while holding `emitMu`, so `onUpdate` sees snapshots in the order they were made, whichever goroutine made them (Open-Meteo poll, Ecowitt poll, expiry timer). Lock order is `emitMu` then `mu`; `mu` is never held across `onUpdate`. `onUpdate` may call `Snapshot()` but must not call `Stop`, `Start` or `RefreshNow`, because those wait for or take `emitMu`.
- `Stop` cancels both loops, stops the expiry timer and clears the snapshot and the cached reading. An expiry that is already running finishes first; none runs afterwards (its context is cancelled), so no update arrives after `Stop` returns.

### Things to Know

- A failed gateway poll changes nothing. The `Station` block goes `ecowittMaxAge` after the last good reading, whether polls fail or hang (the client timeout is 20 s).
- A failed Open-Meteo poll keeps the previous snapshot (and its overlay) and records the error.
- `ecowittInterval` and `ecowittMaxAge` are package variables so tests can shorten them.
- The gateway URL is used as given. It is not checked against private or public addresses.
- Only the rain rate decides `Station.HasRain`; the rain totals are zero when the gateway omits them. `HasRain` and `HasSolar` are the only presence flags besides `HasOutdoor` and `HasIndoor`.

Created and maintained by Nori.
