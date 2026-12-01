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
