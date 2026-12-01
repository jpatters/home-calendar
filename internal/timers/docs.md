# Noridoc: timers

Path: @/internal/timers

### Overview

- Owns `timers.json`, the owner-only file of Ziggy's timers and short reminders beside `config.json` (in Docker, `/data/timers.json`), so timers survive a restart.
- One concept: a timer (`types.Timer` in @/internal/types) has an id, an optional label ("pasta"), an optional reminder message ("take out the chicken"), an absolute due time, when it was set, and, once it has ended, when it ended. A reminder is a timer with a message.
- Holds the rules (limits, ending once, removal) and the fixed sentence said when a timer ends (`Announcement`). Scheduling, broadcasting and announcing are in @/internal/server.

### How it fits into the larger codebase

```
 cmd/server openStores --timers.Open(PathFor(config.json))--> Store
        |
 internal/server  Options.Timers (required: New fails without it)
   |-- timerHolder  Set / Cancel / Dismiss / tick -> Store, then a "timers" frame
   |-- runTimers    every second: Store.Tick -> queue the ended ones
   |-- announce     Announcement(t) -> homeassistant.Client.Announce
   `-- tools.Deps.Timers (set_timer, list_timers, cancel_timer), agent.Options.Timers (situation)
```

- This package imports only @/internal/types, so @/internal/agent/tools and @/internal/server can both depend on it.

### Core Implementation

- Modelled on @/internal/diary: `Open` (missing file = no timers; unreadable or corrupt fails, leaving the file untouched), `update` applies a change to a copy under the mutex, saves (temp file in the same directory, 0600, fsync, rename) and only then swaps it in, so a failed save changes nothing.
- File: `{"nextId": 3, "timers": [{"id": "t3", "label": "pasta", "due": "...", "created": "...", "ended": "..."}]}`. Ids are `t<n>` from `nextId`, never reused. The list is kept in due order.
- `Add(label, message, due, now)` keeps label and message on one line, drops a trailing " timer" from the label (the announcement adds it) and a label that is just "timer", and refuses with a `*InvalidError` sentence:

| Rule | Sentence |
|---|---|
| label over `MaxLabelLen` (40) characters | "A timer's label can be at most 40 characters." |
| message over `MaxMessageLen` (150) | "A reminder's message can be at most 150 characters." |
| due less than `MinAhead` (5 s) after now | "A timer has to end at least 5 seconds from now." |
| due more than `MaxAhead` (24 h) after now | "Timers and reminders can only be up to 24 hours ahead. Anything later belongs in the calendar or on a Reminders list." |
| `MaxRunning` (10) timers already running (ended ones don't count) | "There are already 10 timers running, which is the most there can be. Cancel one first." |

- `Cancel(id)` removes a running or ended timer and returns it; `Dismiss(id)` removes only an ended one (`ErrRunning` for a running one); both are `ErrNotFound` for an unknown id.
- `Tick(now)` brings everything up to now in ONE save and returns what changed: a running timer whose due time has come gets `Ended = now` and is returned in `ended`, unless it is more than `MaxLate` (15 min) late, when it is removed and returned in `removed`; an ended timer is removed `ShowEndedFor` (5 min) after it ended. Nothing to change means no save. When the save fails, nothing changes and nothing is returned as ended.
- `Announcement(t)`: with a message "Reminder: <message>." (no extra full stop when it already ends in `.`, `!` or `?`), else with a label "Your <label> timer is done.", else "Your timer is done."

### Things to Know

- **Exactly once**: a timer is reported ended by `Tick` only from the save that marks it ended, and the server queues the announcement only after that, so a crash or restart can lose an announcement but never repeat it ("at most once" is preferred to "twice"). After a restart an ended timer is shown until its five minutes are up and is never announced again.
- The 15-minute rule applies in every `Tick`, not only the first after startup; while the server runs, `Tick` is called every second, so in practice it only matters for timers whose end passed while the server was down (or a machine that slept).
- Times are kept in UTC; the zone matters only where they are shown (@/internal/agent/tools, @/internal/agent, the display).

Created and maintained by Nori.
