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
- `Add(label, message, due, now)` keeps the message on one line and makes the label a short name for "Your <label> timer is done." (`cleanLabel`, so every caller gets the rule): white space (line breaks included) collapses to single spaces; trailing `. , : ; … ! ?` and spaces are dropped; then a trailing word "timer" or "timers" (any case) is dropped, so "pasta timer", "pasta timer." and "Pasta Timers" become "pasta" / "Pasta" and "timer" alone becomes no label. What is left may hold only letters of any language (with their combining accents, `unicode.IsLetter` / `IsMark`), digits (`unicode.IsDigit`), spaces, apostrophes (`'` and `’`) and hyphens (`-`), and at most `MaxLabelLen` (24) characters. Accepted: "pasta", "pasta!" → "pasta", "pasta<line break>sauce" → "pasta sauce", "crème brûlée", "Grandma's pie", "half-time", "oven 2", "お茶". Refused: "pasta, then the sauce", "pasta. drain it", "pasta (al dente)", "pasta & sauce", "pasta 🍝", anything over 24 characters. Refusals are a `*InvalidError` sentence:

| Rule | Sentence |
|---|---|
| label that isn't a short name, as above | "A timer's label has to be a short name like "pasta": at most 24 letters, digits, spaces, apostrophes and hyphens. Put anything longer in the message." |
| message over `MaxMessageLen` (150) | "A reminder's message can be at most 150 characters." |
| due less than `MinAhead` (5 s) after now | "A timer has to end at least 5 seconds from now." |
| due more than `MaxAhead` (24 h) after now | "Timers and reminders can only be up to 24 hours ahead. Anything later belongs in the calendar or on a Reminders list." |
| `MaxRunning` (10) timers already running (ended ones don't count) | "There are already 10 timers running, which is the most there can be. Cancel one first." |

- `Cancel(id)` removes a running or ended timer and returns it; `Dismiss(id)` removes only an ended one (`ErrRunning` for a running one); both are `ErrNotFound` for an unknown id.
- `Tick(now)` brings everything up to now in ONE save and returns what changed: a running timer whose due time has come gets `Ended = now` and is returned in `ended`, unless it is more than `MaxLate` (15 min) late, when it is removed and returned in `removed`; an ended timer is removed `ShowEndedFor` (5 min) after it ended. Nothing to change means no save. When the save fails, nothing changes and nothing is returned as ended.
- `Announcement(t)`: with a message "Reminder: <message>.", where trailing `. , : ; … ! ?` and white space are dropped from the message before the one full stop is added ("call Mom,", "call Mom!" and "call Mom..." all give "Reminder: call Mom."); else (no message, or one that is only those marks) with a label "Your <label> timer is done.", else "Your timer is done." Labels saved before the label rule existed are said as they are.

### Things to Know

- **Exactly once**: a timer is reported ended by `Tick` only from the save that marks it ended, and the server queues the announcement only after that, so a crash or restart can lose an announcement but never repeat it ("at most once" is preferred to "twice"). After a restart an ended timer is shown until its five minutes are up and is never announced again.
- The 15-minute rule applies in every `Tick`, not only the first after startup; while the server runs, `Tick` is called every second, so in practice it only matters for timers whose end passed while the server was down (or a machine that slept).
- Times are kept in UTC; the zone matters only where they are shown (@/internal/agent/tools, @/internal/agent, the display).

Created and maintained by Nori.
