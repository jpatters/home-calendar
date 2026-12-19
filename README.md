# home-calendar

A touchscreen calendar dashboard for a homelab wall/desk display. Aggregates one
or more Google Calendars (via their public iCal share URLs) and shows them in
day / week / month views alongside clock, weather, tide, sports, pool and hot
tub widgets, plus an optional voice assistant. Everything is
configured from a bundled admin page. No user accounts — intended for a trusted
private network.

![layout](docs/layout.txt) <!-- optional -->

## Stack

- **Backend**: Go, standard library `net/http`, `github.com/arran4/golang-ical`
  for iCal parsing, `github.com/coder/websocket` for live updates. Single
  static binary, frontend bundled via `//go:embed`.
- **Frontend**: React 18 + Vite + TypeScript, FullCalendar (day/week/month +
  touch), React Router.
- **Calendars**: Google Calendar "Secret address in iCal format" URLs.
- **Weather**: [Open-Meteo](https://open-meteo.com/) — no API key. Optionally
  overlay live readings from a local
  [Ecowitt](https://www.ecowitt.com/) gateway by pasting its
  `/get_livedata_info` URL into the admin Weather panel. When set, the widget
  refreshes current temperature, humidity, wind, and rain rate every 60
  seconds from your own station; the modal grows a "Live Station" page with
  full detail (pressure, gust + direction, indoor temp/humidity, solar in
  W/m², rain totals). Open-Meteo still drives the forecast and weather-code
  icons. A station reading older than 5 minutes is ignored, so a gateway that
  stops answering drops the widget back to Open-Meteo until it answers again.
- **Tides**: [CHS IWLS](https://api-iwls.dfo-mpo.gc.ca/swagger-ui/index.html),
  the Canadian Hydrographic Service tide-station service — no API key. Reports
  the harmonic high/low predictions published for a chosen station, so heights
  and times match Canadian tide tables. Heights are metres above chart datum.
  **Canadian stations only.**
- **Snow day predictor**: optional widget backed by
  [snowdaypredictor.com](https://www.snowdaypredictor.com/) — paste a location
  page URL.
- **Baseball**: optional widget showing the most recent completed MLB game's
  score and the date/time/opponent of the next upcoming game. When the team is
  currently playing, the widget shows a "LIVE" pill with the running score,
  inning, and outs in place of the latest-final section, and the server polls
  the schedule API every 30 seconds while the game is live (10-minute cadence
  otherwise). Powered by the free, no-auth MLB Stats API
  (`statsapi.mlb.com`). Pick a team via type-ahead search in admin. Regular
  season + playoffs only; spring training and exhibition games are filtered
  out.
- **Hockey**: optional widget showing the most recent completed NHL game's
  score (marked `Final/OT` or `Final/SO` when decided past regulation) and the
  date/time/opponent of the next game. While the team is playing, the widget
  shows a "LIVE" pill with the running score, period, and clock (or
  "Intermission"), and the server polls every 30 seconds instead of the usual
  10 minutes. Powered by the free, no-auth NHL web API (`api-web.nhle.com`):
  the team scoreboard for recent and upcoming games, plus the gamecenter
  landing for the clock during a live game. Pick a team via type-ahead search
  in admin; teams are keyed by their three-letter abbreviation. Regular season
  + playoffs only; preseason games and anything not on a confirmed schedule
  (postponed, cancelled, time TBD) are filtered out.
- **Pool**: optional widget showing the pool's current water temperature and
  whether the heat pump is actively heating or idle. Reads the `climate` entity
  from an [ESPHome](https://esphome.io/) device's built-in web server over the
  LAN — no cloud, no API key. Set the device URL in admin (a fixed IP is more
  reliable than an mDNS `.local` name from a container). Tap the widget to
  open a panel with up/down arrows that change the target half a degree
  Celsius per tap; a burst of taps is sent as a single write, and the arrows
  stop at the setpoint limits the thermostat reports (10–40 °C if it reports
  none).
- **Hot tub**: optional widget showing the hot tub's water temperature,
  setpoint, and whether the heater is on. Talks directly to a Gecko in.touch2
  WiFi module over the LAN using its UDP protocol on port 10022 (the same one
  the in.touch2 phone app and the geckolib Home Assistant integration use) — no
  cloud, no API key. Only the inYT spa pack with log structure v66 is
  supported; other packs are rejected with a clear error rather than decoded
  with the wrong byte offsets. Temperatures are shown in whole degrees
  Fahrenheit to match the tub's own panel. Tap the widget to open a panel with
  up/down arrows that change the target one degree per tap; a burst of taps is
  sent to the tub as a single write, and the arrows stop at the limits the spa
  pack reports (typically 59–106 °F). Set the module's IP in admin. This
  is unicast UDP to a fixed address, so it works from the default Docker bridge
  network without host networking.
- **Assistant (Ziggy)**: optional voice assistant that can answer questions
  about the calendar, live game scores, the weather and the tides, add/change/delete
  calendar events, and read or change the hot tub and pool temperatures. For
  questions that combine several lookups (say, the next practice this month)
  it can write a short JavaScript program that can only look things up, never
  change anything. Each program runs in a short-lived sandbox process (the
  server binary started again), limited to 5 seconds and 256 MB, so a runaway
  program can't affect the server; the lookups themselves still run in the
  server. It
  runs on the OpenAI Responses API, using your ChatGPT subscription via
  **Sign in with ChatGPT** or, as a fallback, an OpenAI API key — both set up
  in the admin **Assistant** tab, along with the model and reasoning effort
  (default `gpt-6.1-terra`, effort `low`). Voice in and
  out goes through Home Assistant (see
  [Assistant setup](#assistant-setup-ziggy)). On the display Ziggy is an 8-bit
  character living in a pixel-art room panel: it thinks, talks (with a speech
  bubble), sleeps during quiet hours, dresses for the season and for Canadian
  holidays (from two days before each holiday), wears the jersey of your
  hockey or baseball team the day after it wins (and tells you when you ask
  what he is wearing), and its window shows the time
  of day and the current weather. His hamster Biscuit lives in a cage on a
  shelf above his bed and keeps her own hours: mostly running on her wheel at
  night, mostly napping by day, with breaks to eat, drink, wash her face, dig
  and peek out, and Ziggy knows what she is doing when you ask. Each night
  Ziggy writes a short diary entry about his day (what he did, the weather,
  who he talked to and roughly what about) and a line that goes on with a
  small serial story about Biscuit; ask "what did you do yesterday?" and he
  answers from it (see [Diary](#diary)). His room is in the kitchen: choose the
  Home Assistant lights that light it and the room goes dark (the walls,
  floor and furniture dimmed with a cool night tint, the window as it was)
  while they are all off, and Ziggy knows it is dark. He has a lamp in his
  room: with the kitchen lights off it is on, giving the room and Ziggy a bit
  of light and a warm glow, so he stays easy to see. While he sleeps the room
  is dark and the lamp off, whatever the kitchen lights are; when someone
  wakes him at night he gets up, the lamp goes on, and it goes off again when
  he is back in bed.
  He sets timers and short reminders ("set a pasta timer for 8 minutes",
  "remind me in 20 minutes to take out the chicken", "remind me at 5 to call
  Grandma"), up to 24 hours ahead and ten at a time, says how long is left and
  cancels them. A countdown for each runs in the display's footer bar; when one
  ends it pulses there as done until someone taps it (or for five minutes),
  and the chosen Home Assistant voice device says so out loud ("Your pasta
  timer is done.", "Reminder: take out the chicken."). See
  [Timers](#timers). Now and then (about one turn in ten, never
  in quiet hours) Ziggy ends an answer with a dad joke from
  [icanhazdadjoke.com](https://icanhazdadjoke.com). Optionally, people can tap Ziggy to type a
  message instead of speaking. Ziggy can also search the web (OpenAI's hosted
  web search) for things that need current or outside information, saying a
  short "let me look that up" first, and put anything long or worth reading
  (a recipe, instructions, a list, a comparison, a schedule, pictures) on the
  display as a large scrollable card instead of reading it out: he says one
  short line about what's on screen. The card stays up until someone taps its
  X, asks Ziggy to take it down, or a new card replaces it; it is kept in
  memory only. Images on cards are fetched through the server (public web
  addresses on ports 80 and 443 only; PNG, JPEG, GIF, WebP or AVIF up to
  5 MB). Web search is offered with either credential: with an OpenAI API
  key each search is billed to that account (about $10 per 1,000 searches,
  plus the tokens the results add).
- **Config**: single JSON file on a bind-mounted volume. The assistant's
  credentials live in a separate, private `secrets.json` next to it.
- **Live updates**: one WebSocket (`/api/ws`), no polling.
- **Layout**: the display is a [dockview](https://dockview.dev/) layout —
  calendar on the left and widgets stacked in a column on the right by default.
  It is locked during normal use. Tap **Edit layout** in the footer bar to show
  tabs, then drag tabs to move, stack, or split widgets (on touch, long-press
  to start a drag) and drag the dividers to resize; **Done** saves the layout
  to the server config and every connected display picks it up. **Reset
  layout** returns to the default arrangement.
- **Refresh**: a small button in the footer bar reloads the whole page, for
  when a wall display needs a kick.

## Quick start (Docker)

```bash
docker compose up --build -d
```

Open:

- `http://<host>:8080/` — touchscreen display
- `http://<host>:8080/admin` — configuration page

The bundled `docker-compose.yml` publishes the container's port `8080` on host
port `9090`, so with it use `http://<host>:9090/` instead (and in the Home
Assistant URL below).

### Pulling the prebuilt image from GHCR

Every push to `main` and every `v*.*.*` tag publishes a container image to the
GitHub Container Registry via `.github/workflows/docker-publish.yml`. After the
first successful run you'll need to flip the package from private to public
**once** (this can't be automated with `GITHUB_TOKEN`):

1. Open `https://github.com/users/jpatters/packages/container/home-calendar/settings`
2. Scroll to **Danger Zone** → **Change visibility** → **Public**

From then on you can pull without auth:

```bash
docker pull ghcr.io/jpatters/home-calendar:latest  # tracks main
docker pull ghcr.io/jpatters/home-calendar:v1.2.3  # pinned release
```

Images are `linux/amd64` only. The same workflow also publishes
`ghcr.io/jpatters/home-calendar-voiceprint`, the optional speaker
identification service (built from `Dockerfile.voiceprint`; see
[Assistant setup](#assistant-setup-ziggy)); its package needs the same
one-time switch to public.

On first run the app seeds an empty config at `./data/config.json`. Go to
`/admin`, add your Google Calendar iCal URLs, search for your city in the
**Weather** section (pick sections from the sidebar, or the ☰ menu on a
phone), and save. Changes are broadcast to the display instantly over
the WebSocket.

### Getting a Google Calendar iCal URL

In Google Calendar, open the calendar's settings → "Integrate calendar" → copy
the **Secret address in iCal format**. Paste that into the admin page. This
works for personal accounts without any OAuth setup.

## Local development

Backend:

```bash
go run ./cmd/server
# CONFIG_PATH=./data/config.json LISTEN_ADDR=:8080 go run ./cmd/server
```

Frontend (proxies `/api` and `/api/ws` to `:8080`):

```bash
cd web
npm ci
npm run dev           # http://localhost:5173
```

A fresh checkout ships with a placeholder `index.html` under
`internal/server/dist/` so `go build` always works. The Docker build replaces it
with the real Vite output. To embed a freshly built frontend in a local `go
build`, run:

```bash
npm --prefix web ci
npm --prefix web run build
rm -rf internal/server/dist && cp -r web/dist internal/server/dist
go build ./cmd/server
```

`go build ./cmd/server` needs no cgo. `go test ./...` also builds the
voiceprint service's speaker model wrapper (`internal/voiceprint/sherpa`),
which uses cgo with sherpa-onnx's prebuilt libraries (macOS or glibc Linux
with a C compiler); its real-model tests skip unless `VOICEPRINT_MODEL`
points at the CAM++ model file.

## Configuration

Stored in `CONFIG_PATH` (default `/data/config.json` in Docker). Shape:

```json
{
  "calendars": [
    {
      "id": "uuid-generated-automatically",
      "name": "Family",
      "color": "#4285f4",
      "url": "https://calendar.google.com/calendar/ical/.../basic.ics"
    }
  ],
  "weather": {
    "enabled": true,
    "latitude": 43.65,
    "longitude": -79.38,
    "units": "metric",
    "timezone": "auto",
    "location": "Toronto, Ontario, Canada",
    "ecowittUrl": ""
  },
  "tide": {
    "enabled": true,
    "stationCode": "07120",
    "units": "metric",
    "location": "Victoria"
  },
  "snowDay": {
    "enabled": true,
    "url": "https://www.snowdaypredictor.com/prediction/canoe-cove-pe"
  },
  "baseball": {
    "enabled": true,
    "teamId": 147,
    "teamName": "New York Yankees",
    "teamAbbr": "NYY"
  },
  "hockey": {
    "enabled": true,
    "teamAbbr": "TOR",
    "teamName": "Toronto Maple Leafs"
  },
  "pool": {
    "enabled": true,
    "deviceUrl": "http://pool-thermostat.local"
  },
  "hotTub": {
    "enabled": false,
    "host": "192.168.1.50"
  },
  "agent": {
    "enabled": false,
    "model": "gpt-6.1-terra",
    "effort": "low",
    "textInputEnabled": false,
    "quietStart": "22:00",
    "quietEnd": "07:00",
    "personaVoices": { "ziggy": "", "callcentre": "uBy7Ka07RtFbWRbno0s3" },
    "voicePipeline": "",
    "announceDevice": "assist_satellite.kitchen_voice"
  },
  "display": {
    "defaultView": "week",
    "calendarRefreshSeconds": 300,
    "weatherRefreshSeconds": 900,
    "tideRefreshSeconds": 600,
    "baseballRefreshSeconds": 600,
    "hockeyRefreshSeconds": 600,
    "poolRefreshSeconds": 30,
    "hotTubRefreshSeconds": 30,
    "theme": "default",
    "mode": "light",
    "calendarEnabled": true,
    "clockEnabled": true
  },
  "layout": { "...": "dockview layout, managed by the display" }
}
```

`layout` is optional and written only by the display's **Edit layout** /
**Done** buttons (via `PUT /api/layout`). The server treats it as opaque, and
saving the config from admin never changes it. Omit it, or press **Reset
layout**, to get the default arrangement.

Each widget has an `enabled` flag. Weather, Tide, Snow Day, Baseball, Hockey,
Pool, Hot Tub, and the assistant each carry their own `enabled` field; the calendar and clock live under
`display.calendarEnabled` and `display.clockEnabled`. When a widget is disabled
the server stops its background fetcher (so no API calls are made) and the
display hides it. You can toggle widgets from the admin page — open the widget's
section from the sidebar and use the "Show …" checkbox at the top (the calendar
and clock toggles are in the **Display** section). Configs written before these flags
existed are treated as all-enabled when loaded, with two exceptions: the hot
tub widget and the assistant default to disabled, and configs from before they
existed keep them off until you turn them on in admin.

`agent` configures Ziggy. `model` and `effort` are passed to OpenAI (`effort`
is one of `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`); a blank
model or unknown effort falls back to the defaults. `quietStart`/`quietEnd`
(24-hour `HH:MM`, may wrap midnight) are when the character sleeps on screen;
it still answers if spoken to. `textInputEnabled` adds the tap-to-type box on
the display. `roomLights` is the list of Home Assistant entity ids (lights or
switches, e.g. `light.kitchen_ceiling`) whose state lights Ziggy's room: it is
dark on the display (with Ziggy's lamp on) while every one that reports a state
is off, and lit when one is on, when none is chosen, when Home Assistant isn't
connected or can't be reached, and when every one is `unavailable` or
`unknown`. While Ziggy sleeps the room is dark with the lamp off, and while he
is up in quiet hours it is dark with the lamp on, whatever these lights are.
`announceDevice` is
the Home Assistant entity id of the voice device (an `assist_satellite`, e.g.
`assist_satellite.kitchen_voice`) that says when a timer ends; empty means
timers only show on the display. A value that isn't exactly one such id
(lower-case letters, digits and underscores after `assist_satellite.`, no list)
is saved as empty. `personaVoices` is the ElevenLabs voice ID for each
personality (`ziggy`, `callcentre`; empty keeps the pipeline's voice), and
`voicePipeline` is the id of the Home Assistant Assist pipeline whose voice
follows the personality (empty for none). Credentials are **never** stored in the config — it is served to
every browser without authentication. They live in `secrets.json` next to
`config.json` — see [Assistant setup](#assistant-setup-ziggy).

The hot tub `host` is the in.touch2 module's LAN address as `ip` or `ip:port`;
the port defaults to `10022`.

The baseball widget additionally stays dormant while no team is selected
(`teamId: 0`); no polling happens until you pick a team from the admin
type-ahead search.

The tide widget behaves the same way while `stationCode` is empty. Pick a
station from the admin type-ahead, which searches CHS stations by name or code
and offers only those publishing both the high/low and continuous prediction
series. Coordinates are not used: the nearest station by distance is often the
wrong one across a headland or on the far side of a strait, so the station is
always chosen explicitly.

`theme` is the colour palette — one of `default`, `ocean`, `sunset`, `forest`.
`mode` is one of `light`, `dark`, or `auto`. `auto` flips between light and dark
based on the configured weather location's sunrise/sunset (so the display
follows your local sun). It requires weather to be enabled with a valid
location. Configs from earlier versions that used `"theme": "light"` or
`"theme": "dark"` are migrated automatically the first time the server reads
them — they become `"theme": "default"` with the corresponding `mode`.

Edit via `/admin` rather than by hand — the admin UI performs validation,
assigns IDs, and triggers an immediate refresh.

## API

| Method | Path                          | Purpose                                   |
|--------|-------------------------------|-------------------------------------------|
| GET    | `/api/config`                 | Return current config                     |
| PUT    | `/api/config`                 | Replace config; broadcasts `config` frame; then sets the Home Assistant voice pipeline's voice when the personality or its voice changed (502 `{"error"}` if that fails; the config is still saved) |
| PUT    | `/api/layout`                 | Save display layout (object, or `null` to reset); broadcasts `config` frame |
| GET    | `/api/calendar/events`        | Current merged events from cache          |
| POST   | `/api/calendar/refresh`       | Force an iCal refresh                     |
| GET    | `/api/weather`                | Current weather snapshot                  |
| POST   | `/api/weather/refresh`        | Force a weather refresh                   |
| GET    | `/api/weather/geocode?q=`     | Search Open-Meteo geocoding for a place   |
| GET    | `/api/snowday`                | Current snow day prediction snapshot      |
| POST   | `/api/snowday/refresh`        | Force a snow day refresh                  |
| GET    | `/api/tide`                   | Current tide snapshot                     |
| POST   | `/api/tide/refresh`           | Force a tide refresh                      |
| GET    | `/api/tide/stations?q=`       | Tide station type-ahead search (CHS)      |
| GET    | `/api/baseball`               | Current baseball snapshot                 |
| POST   | `/api/baseball/refresh`       | Force a baseball refresh                  |
| GET    | `/api/baseball/teams?q=`      | Team type-ahead search (MLB)              |
| GET    | `/api/hockey`                 | Current hockey snapshot                   |
| POST   | `/api/hockey/refresh`         | Force a hockey refresh                    |
| GET    | `/api/hockey/teams?q=`        | Team type-ahead search (NHL)              |
| GET    | `/api/pool`                   | Current pool temperature snapshot         |
| POST   | `/api/pool/refresh`           | Force a pool refresh                      |
| POST   | `/api/pool/target`            | Set the pool target (`{"targetC": 28.5}`) |
| GET    | `/api/hottub`                 | Current hot tub temperature snapshot      |
| POST   | `/api/hottub/refresh`         | Force a hot tub refresh                   |
| POST   | `/api/hottub/target`          | Set the hot tub target (`{"targetF": 103}`) |
| GET    | `/api/agent`                  | Assistant state, plus whether it has a credential and calendar write access |
| POST   | `/api/agent/converse`         | Talk to Ziggy (Home Assistant Webhook Conversation contract) |
| GET    | `/api/agent/auth`             | Which credential Ziggy uses and what is configured (never secret values) |
| POST   | `/api/agent/auth/chatgpt/start`    | Start Sign in with ChatGPT; returns `{"authorizeUrl"}` |
| POST   | `/api/agent/auth/chatgpt/complete` | Finish sign-in (`{"redirectUrl": "<pasted address>"}`) |
| DELETE | `/api/agent/auth/chatgpt`     | Sign out of ChatGPT (revokes the sign-in) |
| PUT/DELETE | `/api/agent/auth/api-key` | Save (`{"key": "..."}`) or clear the OpenAI API key |
| PUT/DELETE | `/api/agent/auth/google`  | Save (`{"json": "..."}`) or clear the Google service account key |
| PUT/DELETE | `/api/agent/auth/home-assistant` | Connect (`{"url": "...", "token": "..."}`, checked against Home Assistant first) or disconnect Home Assistant |
| PUT/DELETE | `/api/agent/auth/reminders` | Connect (`{"url": "...", "token": "..."}`, checked against the Mac's Reminders service first) or disconnect Apple Reminders |
| GET    | `/api/agent/home-assistant/lights` | The exposed lights and switches (`[{"entityId","name","area"}]`), for choosing which ones light Ziggy's room |
| GET    | `/api/agent/home-assistant/satellites` | Every Home Assistant voice device (`[{"entityId","name"}]`, exposed to Assist or not), for choosing the one that announces timers. 409 when Home Assistant isn't connected, 502 when it fails |
| GET    | `/api/agent/home-assistant/pipelines` | Home Assistant's Assist pipelines (`[{"id","name","voice"}]`), for choosing the one whose voice follows the personality. 409 when Home Assistant isn't connected, 502 when it fails |
| GET    | `/api/timers`                 | Ziggy's timers, running and ended, with the server's time (`{"now", "timers": [{"id","label","message","due","created","ended"}]}`) |
| DELETE | `/api/timers/{id}`            | Dismiss an ended timer (broadcast as a `timers` frame); 409 for a running one, 404 for an unknown id |
| GET    | `/api/agent/reminders/lists`  | The connected Mac's Reminders lists (`[{"id","title"}]`), for choosing which ones Ziggy can use |
| GET/POST   | `/api/agent/memories`     | List Ziggy's memories (`{"memories": [...]}`) or add one (`{"text": "..."}`) |
| PUT/DELETE | `/api/agent/memories/{id}` | Edit (`{"text": "..."}`) or delete a memory |
| GET    | `/api/diary`                  | Ziggy's diary entries, newest first (`{"entries": [{"date","text","biscuit","written"}]}`); never the conversation log |
| POST   | `/api/diary/write`            | Have Ziggy write the entry for the current diary date now (also outside quiet hours); waits for the model, answers with the entry. 409 when that date has one or a write or hobby invention is running, 503 when Ziggy isn't set up, 502 when the model fails |
| DELETE | `/api/diary/{date}`           | Delete the entry for a date (`YYYY-MM-DD`) |
| POST   | `/api/voices/heard`           | From voiceprint: one hearing (`{"embedding": [...], "seconds": 2.1, "wav": "<base64>"}`, at most 2 MiB) |
| GET    | `/api/voices`                 | The voices Ziggy has learned (`{"voices": [{"id","name","heard","firstHeard","lastHeard","clips","calendars"}]}`), most recently heard first |
| PUT/DELETE | `/api/voices/{id}`        | Name (`{"name": "..."}`; a name another voice has merges the two) and/or set the calendars that are a named voice's (`{"calendars": ["<calendar id>"]}`), or delete a voice |
| POST   | `/api/voices/{id}/merge`      | Merge a voice into another (`{"into": "<id>"}`) |
| GET    | `/api/voices/{id}/clips/{clip}` | One of a voice's recent clips, as `audio/wav` |
| DELETE | `/api/screen`                 | Close the card Ziggy put on the display (broadcast as a `screen` frame) |
| GET    | `/api/screen/image?url=`      | An image for a card, fetched from a public http(s) address on port 80 or 443 (PNG, JPEG, GIF, WebP or AVIF, at most 5 MB) |
| GET    | `/api/ws`                     | WebSocket: snapshot + live updates        |

The `POST …/refresh` endpoints return `409 Conflict` when the corresponding
widget is disabled.

`POST /api/hottub/target` takes a whole number of degrees Fahrenheit within the
`minTargetF`–`maxTargetF` range the snapshot reports. It returns the fresh
snapshot once the module acknowledges the write and broadcasts it as a `hottub`
frame; `400` for a fractional or out-of-range target, `409` when the widget is
disabled, and `502` when the module does not answer.

`POST /api/pool/target` works the same way in degrees Celsius: the target must
lie within the `minTargetC`–`maxTargetC` range the snapshot reports (`400`
otherwise), and the fresh reading is broadcast as a `pool` frame.

`POST /api/agent/converse` takes `{"conversation_id": "...", "query": "..."}`
and answers `200 {"output": "..."}` with the text to speak. With
`"stream": true` (Webhook Conversation's response streaming) it answers
newline-delimited JSON instead: a `{"type": "item", "content": "..."}` line
for each piece of the reply as Ziggy writes it, then `{"type": "end"}`, so
Home Assistant can start speaking a long reply before it is finished. When
Ziggy has said something and is about to run a tool or search the web, an item
with the content `"\n\n"` (a blank line) follows it. Home Assistant's
text-to-speech engine holds each sentence back until the next one starts, so
the blank line lets Ziggy's short acknowledgement ("Let me check the lights.")
be spoken while the work runs instead of together with the answer. If the
turn fails after some text was sent, the apology follows as one more item. When the request comes from a voice
device (it carries a `device_id`) and Ziggy's reply ends in a question (say,
"Which lights, the kitchen or the living room?"), the reply also carries
`"continue_conversation": true` (on the end line when streaming), so the
device keeps listening for the answer without the wake word. Other answers
and apologies end the conversation. It stops on its own when nobody speaks,
after about 15 seconds, but a nearby TV or conversation can be heard as a
follow-up. It answers `200`
even when the assistant is disabled, isn't connected, or fails — the `output`
then explains the problem — because Home Assistant speaks nothing on an error
status. Only a missing or blank `query` gets `400`. Follow-ups within five
minutes on the same `conversation_id` continue the conversation.

The `/api/agent/auth` endpoints answer with the same status object on success
and `{"error": "..."}` otherwise; changing a credential that an environment
variable sets returns `409`.

### WebSocket frames

```json
{ "type": "snapshot", "config": {...}, "events": [...], "weather": {...}, "snowday": {...}, "tide": {...}, "baseball": {...}, "hockey": {...}, "pool": {...}, "hottub": {...}, "agent": {...}, "timers": {...} }
{ "type": "calendar", "events": [...] }
{ "type": "weather",  "weather": {...} }
{ "type": "snowday",  "snowday": {...} }
{ "type": "tide",     "tide": {...} }
{ "type": "baseball", "baseball": {...} }
{ "type": "hockey",   "hockey": {...} }
{ "type": "pool",     "pool": {...} }
{ "type": "hottub",   "hottub": {...} }
{ "type": "agent",    "agent": {...} }
{ "type": "timers",   "timers": { "now": "2026-12-01T17:00:00Z", "timers": [{ "id": "t1", "label": "pasta", "due": "2026-12-01T17:08:00Z", "created": "2026-12-01T17:00:00Z" }] } }
{ "type": "config",   "config": {...} }
```

A `timers` frame always carries the whole list (an ended timer has `ended`)
and the server's time, so a display whose clock differs from the server's
still counts down correctly. If a display misses a frame, it still shows a
timer as done once its time has passed and hides it five minutes after that.

When a widget is disabled via config save, the server broadcasts its frame type
with a `null` payload so clients can drop any stale snapshot immediately.

On connect the client receives a `snapshot` with everything it needs to render.
Subsequent frames arrive whenever a background fetcher updates the cache or the
admin saves config. The client reconnects with exponential backoff.

## Environment variables

| Var                           | Default             | Description |
|-------------------------------|---------------------|-------------|
| `CONFIG_PATH`                 | `/data/config.json` | Config JSON path |
| `LISTEN_ADDR`                 | `:8080`             | Listen address |
| `OPENAI_API_KEY`              | (none)              | Optional. Overrides the API key saved in admin (it then can't be changed there). |
| `GOOGLE_SERVICE_ACCOUNT_JSON` | (none)              | Optional. Overrides the Google service account saved in admin, as the JSON itself or a path to the file. |
| `HOME_ASSISTANT_URL` / `HOME_ASSISTANT_TOKEN` | (none) | Optional. Override the Home Assistant connection saved in admin (both are used when the token is set). |
| `REMINDERS_URL` / `REMINDERS_TOKEN` | (none) | Optional. Override the Apple Reminders (Mac service) connection saved in admin (both are used when the token is set). |
| `TZ`                          | weather location's zone, else UTC | IANA time zone (e.g. `America/Halifax`). When unset or empty, the server uses the weather location's time zone from config (read at startup), so Ziggy reads and books times in local time. |

## Assistant setup (Ziggy)

Everything is configured in the admin **Assistant** tab. The **Connection**
area shows what Ziggy is using ("Using: ChatGPT subscription", "Using: API
key" or "Not connected").

1. **Time zone.** Ziggy books events and decides when it's night in the
   server's local time. Without `TZ`, the server uses the time zone of the
   location set in the admin **Weather** tab, picked up when the server starts
   (restart it after changing the location); with no weather location either,
   it runs in UTC. Set `TZ` (e.g. `TZ=America/Halifax` in `.env` beside
   `docker-compose.yml`) to choose the zone explicitly.
2. **Connect to OpenAI** — either one; a ChatGPT sign-in is used when both are
   set.
   - **Sign in with ChatGPT (uses your ChatGPT plan).** Click **Sign in with
     ChatGPT**; a sign-in tab opens at OpenAI. After you sign in and allow
     access, that tab ends on a page that can't load (an address starting
     `http://127.0.0.1:1455/auth/callback`). That's expected: copy the tab's
     whole address, paste it into the admin field and press **Finish
     sign-in**. This works from any device, including the wall tablet or a
     phone. **Sign out** revokes the sign-in; if OpenAI doesn't confirm, admin
     says so and you can disconnect Home Calendar in ChatGPT's settings.
   - **OpenAI API key (fallback).** Paste a key and press **Save**. It is
     write-only: admin only shows whether one is saved.
3. **Calendar changes (optional).** Without this Ziggy can read the calendars
   but not change them.
   1. In the Google Cloud console,
      [create a project](https://console.cloud.google.com/projectcreate) (any
      name, such as "Home calendar"), or pick an existing one.
   2. [Enable the Google Calendar API](https://console.cloud.google.com/apis/library/calendar-json.googleapis.com)
      for that project.
   3. Open [Service accounts](https://console.cloud.google.com/iam-admin/serviceaccounts),
      choose **Create service account**, name it (e.g. "ziggy") and press
      **Done** — it needs no roles or permissions.
   4. Open the new service account → **Keys** tab → **Add key → Create new
      key → JSON**. Your browser downloads a `.json` file; keep it private.
   5. Open the file in a text editor, copy everything, paste it into
      **Google Calendar** in admin and press **Save**. Admin then shows the
      service account's email address.
   6. In [Google Calendar settings](https://calendar.google.com/calendar/r/settings),
      open **each** calendar Ziggy should be able to change → **Share with
      specific people or groups → Add people and groups**, enter that email
      address and choose **Make changes to events**.

   The same steps are shown in admin under **How to get a service account
   key**. Calendars are matched by the names you gave them in admin, and the
   Google calendar is identified from its iCal URL, so only calendars added
   with a Google Calendar iCal address can be changed.
4. **Home devices (optional).** To let Ziggy check and control lights,
   switches, fans, blinds, thermostats, media players, scenes and scripts,
   connect Home Assistant under **Assistant → Home Assistant**:
   1. Optional but safer: add a Home Assistant user such as "Ziggy" that is
      **not an administrator** (**Settings → People → Users**) and log in as it.
   2. **Profile → Security → Long-lived access tokens → Create token**; copy
      it (it's shown once).
   3. Enter Home Assistant's address (e.g. `http://192.168.1.20:8123`) and the
      token, and press **Connect**; it's checked against Home Assistant first.
   4. Ziggy only sees devices exposed to Assist (**Settings → Voice
      assistants → Expose**), using their names, rooms and aliases, and only
      offers what each device supports. Locks, alarm panels, garage doors,
      gates and doors, covers that don't say what they are, switches named
      for a garage, gate or lock, and anything on the same device as those
      are look-only: he can say how they are, but won't change them. Set a
      blind's **Show as** if it's look-only by mistake. Exposed scenes and
      scripts can do anything, so keep any that unlock or open things
      unexposed, along with relays for doors.
   5. **Ziggy's room (optional).** The display's room can follow the real
      kitchen lights. Under **Assistant → Lights that light Ziggy's room**
      (shown once Home Assistant is connected) tick the lights or switches
      that are the kitchen's lights and press **Save**. Only lights and
      switches exposed to Assist are listed, so expose them first. The room
      is dark (and Ziggy's lamp on) while every ticked light that reports a
      state is off, and lit while one is on; with nothing ticked, Home
      Assistant unreachable, or every ticked light `unavailable`, it stays
      lit. Asleep in bed Ziggy's room is dark whatever the lights are. The server keeps one
      read-only connection to Home Assistant open for this and reconnects by
      itself after a restart.
   6. **Timers out loud (optional).** Under **Assistant → Voice device that
      announces timers** (shown once Home Assistant is connected) choose the
      voice device and press **Save**. Every voice device Home Assistant has
      is listed; it doesn't need to be exposed to Assist. The device must
      support Home Assistant's `assist_satellite.announce` action, which the
      server calls with the same token. To check, run that action on the
      device from **Developer tools → Actions** with a message. An
      announcement cuts off a conversation that is going on at that moment
      on the device. Without a device, timers still work and show on the
      display; Ziggy says they won't be announced.
   7. **A voice for each personality (optional).** Under **Assistant →
      Personality voices** (shown once Home Assistant is connected) choose the **Voice
      pipeline** and paste an ElevenLabs voice ID for Ziggy and for Vikram,
      then press **Save**. When a save changes the personality or its voice,
      the app changes that pipeline's voice in Home Assistant. This changes
      the voice of every voice device on the pipeline, and of timer
      announcements. Leave a voice ID empty to keep the pipeline's voice for
      that personality. Changing a pipeline needs an administrator's token,
      so this doesn't work with the non-administrator user from step 1. If
      Home Assistant refuses, the settings are still saved and admin shows
      why the voice didn't change.
   **Shared lists (optional).** To let Ziggy read the grocery list (or any
   Apple Reminders list), add to it and check things off, run
   `reminders-bridge` on a Mac that stays on and is signed in to the iCloud
   account that owns the list. Apple has no online API for Reminders, so the
   Mac does the work through EventKit, and iCloud syncs every change to
   everyone's iPhones. Setup is in
   [`cmd/reminders-bridge/README.md`](cmd/reminders-bridge/README.md). Then,
   under **Assistant → Apple Reminders**, enter the Mac's address
   (e.g. `http://192.168.1.30:8787`) and token, press **Connect**, tick the
   lists Ziggy can use under **Lists Ziggy can use**, and press **Save**. He
   can't see any list you didn't tick.
5. **Turn Ziggy on** in the admin **Assistant** tab, pick the model,
   reasoning effort and quiet hours, and press **Save**. **Voice delay** holds
   Ziggy's talking animation back on questions asked aloud, so it starts with
   the speaker's audio (about 1–2 seconds with ElevenLabs; tune it by eye). With response
   streaming on, the speaker starts long replies before Ziggy has finished
   writing them, so the delay may need retuning. **Personality** picks who
   answers: Ziggy, the pixel housemate, or Vikram, a cheerful call-centre
   agent. Both answer to "Hey Ziggy", and a change applies from the next
   question. Vikram does not live in the pixel room, so he does not talk
   about Ziggy's outfit, hobbies, Biscuit, lamp or diary. The display
   follows the setting: with Vikram, the assistant panel shows him at his
   desk in a call centre. (Connection changes
   apply immediately and don't need Save.)
6. **Home Assistant (voice).**
   - Install the **Webhook Conversation** integration via HACS (needs Home
     Assistant 2026.4 or newer): HACS → ⋮ → **Custom repositories**, add
     `https://github.com/jpatters/webhook-conversation` as an
     **Integration**, install it (1.13.0 or newer) and restart Home
     Assistant. This fork of `eulemitkeule/webhook-conversation` passes on
     Ziggy's request to keep the voice device listening. Ziggy only asks after
     a question, which is also when the original keeps listening.
   - **Settings → Devices & services → Add integration → Webhook
     Conversation**, then on its page **Add Entry → Conversation Agent** with
     **Webhook URL** `http://<host>:8080/api/agent/converse` (the host port
     you mapped in `docker-compose.yml`), **Output Field** `output`,
     **Timeout** 30, **Enable Response Streaming** on (Ziggy streams
     the reply as it is written, so long replies start speaking sooner), and **System Prompt**
     empty (Ziggy has its own).
   - Under **Settings → Voice assistants**, choose that agent as the
     conversation agent of an Assist pipeline.
   - The "Hey Ziggy" wake word is configured on the voice device / Home
     Assistant side; the app itself only hears audio through voiceprint
     (below), if you add it.
   - The voice is the pipeline's text-to-speech voice (e.g. ElevenLabs).
     The app sends only text. To give each **Personality** its own voice,
     set the voice IDs under **Assistant → Personality voices** (step 7 above);
     otherwise pick the voice for the pipeline in Home Assistant.

**Knowing who's speaking (optional).** The `home-calendar-voiceprint` image
sits between Home Assistant and the speech-to-text server (Wyoming, e.g.
wyoming-whisper on port 10300). It passes everything through untouched and,
on the side, tells Ziggy whose voice each spoken request sounds like, so he
can use people's names and keep what he remembers about the right person.
Transcripts never wait for the voice: if that part is slow or fails, Ziggy
just can't tell who's talking. Speech-to-text does go through voiceprint, so
it must be running for the pipeline to hear anything.

1. Run it on the same host, on the host network:
   ```bash
   docker run -d --name voiceprint --network host --restart unless-stopped \
     ghcr.io/jpatters/home-calendar-voiceprint:latest \
     --listen :10301 --upstream 127.0.0.1:10300 \
     --report http://127.0.0.1:8080/api/voices/heard
   ```
2. In Home Assistant, **Settings → Devices & services → Add integration →
   Wyoming Protocol**, host `127.0.0.1` (the Docker host's address, if Home
   Assistant runs elsewhere), port `10301`.
3. Under **Settings → Voice assistants**, pick that new entry as the
   pipeline's **Speech-to-text**.

There's no enrollment: Ziggy learns voices as people talk to him. After he's
heard a new voice a few times he asks, once, who it is and remembers the
answer. The admin **Personality voices** tab lists every voice with its recent clips to
listen to; name, rename, merge (when one person ended up as two voices) or
delete them there. Ziggy can name a voice he doesn't know but never renames
one, and never gives a voice a name another voice already has (merging is
admin-only); fix mistakes in admin. For each named voice you can also tick
which calendars are that person's; when they ask a spoken question about "my"
day, schedule, week or calendar, Ziggy then answers from their calendars and
from calendars nobody has ticked, and leaves out other people's. Very short
clips (under 1.5 seconds) that sound like nobody he knows never start a new
voice. A hearing only counts for a spoken request that arrives within 5 seconds
of it, and the server keeps one latest hearing for the whole house: if people
talk to two voice devices at the same moment, their speakers can be swapped.
Voices are stored in `voices.json` and a `voices/` folder of clips next to
`config.json`, readable only by the server's user and never sent to the
displays. This is personalisation, not security: a voice that sounds like
someone is treated as them, so never rely on it to protect anything.

**Memories.** Ziggy remembers lasting things about the household between
conversations: preferences, routines, names, birthdays and corrections. He
saves them on his own as he learns, or when asked ("remember that…"), and
forgets them when asked ("forget that…"). He doesn't keep one-off requests,
anything he can look up (like calendar events), or sensitive details such as
health, passwords, money or where the children are. The admin **Memories**
tab lists everything he remembers; edit, delete or add memories there, and the
change applies the next time someone talks to him. Memories are stored in
`memories.json` next to `config.json`, readable only by the server's user and
never sent to the displays; back it up with `config.json`.

**Diary.** <a id="diary"></a>Once each night, during the quiet hours set in
the **Assistant** tab, Ziggy writes a diary entry for the day that has just
ended: two to four short sentences about what he did, the weather, who he
talked to and roughly what about, plus one or two sentences that go on with a
small, gentle story about his hamster Biscuit. A day with no conversations
still gets an entry. When someone asks what he did today or yesterday, or how
Biscuit's story is going, he reads it back. Entries are written by the model
named in **Hobby model**, so they use your ChatGPT sign-in or API key and need
Ziggy to be switched on; the model is told not to write down anything
sensitive, but it is a language model, so read the entries in the admin
**Diary** tab, delete any you don't want, or press **Write today's entry now**
to have him write one at once. If a night's attempt fails he tries again at most once an hour
while it is still night; if the night ends without an entry, the next night's
covers the leftover conversations. At most 90 entries are kept.

To write them, the server keeps a short log of each completed conversation
(spoken or typed): when it was, the name of the speaker when the voice is a
named one, what was heard and what Ziggy answered, each cut to 300
characters, at most 200 of them. A conversation is deleted from the log in the
same save as the entry that covers it, and any that is more than three days old
is dropped. Failed turns are not logged. The log is sent to the model each
night, and the entries are read to anyone who asks Ziggy about his day, so
anyone who can talk to him can hear who he spoke with and roughly what about.
The diary is
stored in `diary.json` next to `config.json`, readable only by the server's
user and never sent to the displays; back it up with `config.json`.

**Timers.** <a id="timers"></a>Ziggy sets a timer for a number of seconds or
until a local time, with an optional short name ("pasta": at most 24 letters,
digits, spaces, apostrophes and hyphens) and, for a reminder, what to remind
you of. A timer must end between 5 seconds and 24 hours from now,
and at most ten run at once; for anything later he points you to the calendar
or a Reminders list. Each turn he is told the running timers and the time left,
so "how long is left?" is answered at once; when several could match, he asks
which. When a timer ends it stays on the display as done (pulsing) until
someone taps it or five minutes pass; tapping a running timer does nothing. If
a voice device is chosen (step 4.6 above) the server says, without asking the
model, "Reminder: <message>.", "Your <name> timer is done." or "Your timer is
done." on it, also in quiet hours. A busy device (one already announcing), an
error from Home Assistant or a failure to reach it is tried again three times
over about a minute, then given up and logged; an announcement that may have
been said (Home Assistant got it but the connection dropped or no answer came)
is never tried again. A timer that is tapped away or cancelled before its
announcement is made is not announced. Announcements are made one after another, so two timers that end
together are both said. Timers are saved in `timers.json` next to
`config.json` and survive a restart. A timer is marked as ended in that file
before it is announced, so it is never announced twice: if the server stops
in between, that announcement is lost. A timer whose end passed while the
server was down ends (and is announced) at startup when it is at most 15
minutes late; an older one is removed without a word.

Credentials are stored in `secrets.json` next to `config.json` (with Docker,
`/data/secrets.json`), readable only by the server's user. Back it up along
with `config.json` and keep it private. The environment variables
`OPENAI_API_KEY`, `GOOGLE_SERVICE_ACCOUNT_JSON`, `HOME_ASSISTANT_URL` /
`HOME_ASSISTANT_TOKEN` and `REMINDERS_URL` / `REMINDERS_TOKEN` still work as optional
overrides; when one is set, admin shows that field as set by the environment
and it can't be edited there.

Each request has 25 seconds to answer, so Home Assistant's 30-second timeout
is never hit; a slow or failed answer is spoken as a short apology, and Ziggy
says so if the ChatGPT plan's usage limit is reached or it needs signing in
again. Conversation history (for follow-up questions) is kept only in the
server's memory for five minutes after the last reply; requests ask OpenAI not
to store anything.

## Notes

- No authentication. Run behind your homelab's trust boundary.
- RRULE handling supports the common `FREQ=DAILY/WEEKLY/MONTHLY/YEARLY` +
  `INTERVAL` / `COUNT` / `UNTIL`. Uncommon RRULE forms fall back to the single
  occurrence.
- Events are expanded over a window from 3 months back to 12 months ahead.
