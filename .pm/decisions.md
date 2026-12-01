# Decision log

## 2026-12-01: Ziggy abilities: scope and user decisions (2026-11-30)

- **Decision:** Build six features, one pull request per feature, in this order: (1) tide tool `get_tides`; (2) team jersey on the local day after a followed team's final win; (3) room lit or dark from the kitchen lights in Home Assistant; (4) answers that use the calendars of the person who speaks; (5) nightly diary, with more Biscuit behaviours and one serial-story line about Biscuit in each diary entry; (6) timers and timed reminders. Each later feature branch starts from the branch of the feature before it. Timers: one voice device; admin selects one `assist_satellite` entity and all timer announcements go to it. Diary: the day log can keep who spoke and what was asked until the nightly entry is written, then that day's log is deleted; entries live in a private file and admin can read and delete them. Biscuit stays "she". Recipe to shopping list already works and is out of scope.
- **Rationale:** The user selected these options in the session. One pull request per feature matches the repository history and lets the user check each feature on the real display and Home Assistant before the next one starts.
- **Decided by:** Jordan Patterson

## 2026-12-01: Ziggy abilities: design defaults chosen by the PM

- **Decision:** Presented to the user in the plan and not objected to. Jersey: a built-in table of two colours per NHL and MLB team keyed by abbreviation; if both followed teams won, the more recent game is used; outfit priority is pajamas (quiet hours), then a holiday on its own day, then the jersey, then holiday lead days and seasons. Kitchen lights: admin selects the light entity ids (no area-name matching); any selected light on = lit room; all off = dark room with the window and Ziggy still readable; Home Assistant not connected or nothing selected = lit as today; Ziggy is told that his room is dark and keeps his schedule. Person to calendar: each named voice gets a list of calendar ids, edited in the Voices admin page and stored in the private voices store, not in the public config; "my day" means those calendars plus calendars assigned to nobody. Timers: owned by the server, stored on disk with absolute due times, countdown in the display footer bar, announcement through `assist_satellite.announce` with a retry when the device is busy. New per-turn facts go in the situation message, never in the opening instructions, to keep the prompt cache.
- **Rationale:** Voice names are kept out of the unauthenticated config on purpose, so the person-to-calendar link follows the same rule. Entity ids are explicit and do not depend on area names or Assist exposure. The built-in Home Assistant timers are not confirmed to work with a custom conversation agent. The prompt-cache invariant is documented in internal/agent/docs.md.
- **Decided by:** PM (Claude)

## 2026-12-01: Local plist edit is stashed during delivery

- **Decision:** The owner's local edit to `cmd/reminders-bridge/com.home-calendar.reminders-bridge.plist` (his user name and real Reminders token) is never committed. Before each recorded gate run and push, the PM stashes that one file with `git stash`, and restores it with `git stash pop` directly after.
- **Rationale:** The gate result is recorded only for a clean working tree, and the file holds a secret. The user selected this option in the session on 2026-11-30.
- **Decided by:** Jordan Patterson

## 2026-12-01: Timers are built before the announce action is tested; older TZ test gets its own pull request

- **Decision:** 1. The timers feature is built with the full design (server-owned timers, countdown on the display, spoken announcement through the Home Assistant action `assist_satellite.announce` on one satellite selected in admin) although nobody tested that action on the owner's voice device. The owner accepts that the announcement part can need a change after his test. 2. Feature 5 was delivered as two pull requests: Biscuit's behaviours (#48) and the diary (#49). 3. The older test `TestWebSearchNamesTheZoneTimeLocalCameFrom`, which fails when the shell sets `TZ`, is corrected in a separate small pull request. It starts from the tide tool branch, not from `main`, because `main` has no `.pm/` policy files yet and the gates cannot run without them.
- **Rationale:** The owner selected "Not tested: build it as designed" and "Yes, separate small PR" in the session on 2026-12-01. The countdown on the display does not depend on the announce action.
- **Decided by:** Jordan Patterson

## 2026-12-01: Ecowitt station: freshness, flags, and what Ziggy's window follows

- **Decision:** PR #18 is updated by merging main into weather-ecowitt (no history rewrite). A station reading older than 5 minutes is dropped and the plain Open-Meteo snapshot is sent. The station block has hasRain and hasSolar so that 0 never means "no reading"; solar is used only in W/m². The gateway URL from admin is not validated against other local addresses (out of scope). For Ziggy's window: the station decides rain now, the daytime sky (from sun strength), and wind; wind is drawn as a tree outside the window that moves with the wind; measured precipitation at or below 0 °C is drawn as snow; Open-Meteo keeps snow that the gauge does not register, fog, thunder, night cloud, sunrise and sunset. The window work is a second pull request on top of #18.
- **Rationale:** The user chose "rain, sky and wind" with a tree for the wind, and "snow" for cold rain. The freshness rule and the flags exist so that the window never shows weather from a dead station or a missing sensor. The admin page already accepts other local URLs without validation.
- **Decided by:** Jordan Patterson (window rule, cold rain); PM (freshness, flags, scope)

## 2026-12-01: Ziggy's lamp and room light rules; scores subtext; spoken acknowledgement

- **Decision:** Lamp: asleep in bed = room dark, lamp off, whatever the kitchen lights are (also when none are configured). Woken during sleep = room dark with the lamp's glow, lamp on, whatever the kitchen lights are. Awake with kitchen lights off = dark with the glow, lamp on. Awake with lights on or none configured = lit, lamp off. The rule is in TypeScript only; Go only words it in the situation text. Scores widgets: the subtext of hockey and baseball shows at every panel size; the Next section still drops in very small panels. Spoken acknowledgement: the cause is the sentence splitter of the ElevenLabs engine in Home Assistant (sentence-stream 1.3.0), which holds a sentence until the next one starts; the server will send a blank line on the spoken stream when a tool is about to run after Ziggy spoke. No change to the Home Assistant configuration.
- **Rationale:** The owner gave the lamp rules, including that a woken Ziggy has a dark room with the lamp on also when the kitchen lights are on, and asked for baseball to be included. The splitter behaviour was confirmed by running the real library inside the owner's Home Assistant container: a blank line releases the held sentence at once.
- **Decided by:** Jordan Patterson (lamp rules, baseball); PM (text wording scope, blank-line correction)
