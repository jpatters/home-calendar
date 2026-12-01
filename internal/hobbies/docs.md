# Noridoc: hobbies

Path: @/internal/hobbies

### Overview

- Owns `hobbies.json`, the owner-only file of the hobbies Ziggy invented and drew himself, beside `config.json` (in Docker, `/data/hobbies.json`).
- Each `types.InventedHobby` (@/internal/types) is a name, a lower-case "Ziggy is ..." phrase (`Doing`), a posture (`stand`/`sit`), a spot in the room (`rug`/`window`/`middle`), a palette of 1-6 colours keyed `"1"`..`"6"`, and two 12x10 frames of the prop he holds. The display joins them to the four drawn hobbies in its schedule; the server fills a set of six as soon as it can, then invents one more overnight about once a week.

### How it fits into the larger codebase

```
 cmd/server openStores  --hobbies.Open(PathFor(config.json))--> Store
        |
 internal/server  Options.Hobbies (required)
   |-- hobbies.go   GET /api/hobbies, DELETE /api/hobbies/{id}, POST /api/hobbies/invent,
   |                schedule (MarkFailure / LastFailure), hobbies + snapshot frames
   `-- agent.Options.Hobbies = Store.List  -> situation line
 internal/agent invent.go  --hobbies.Validate / Drawn--> checks the model's drawing
```

- @/internal/agent's `InventHobby` validates the model's drawing with `Validate` before returning it, and lists `Drawn` as names to avoid; @/internal/server then `Add`s it.
- Inventing a hobby and writing the diary (@/internal/diary) are the two background model requests; @/internal/server runs only one at a time, so the schedule skips a check while the other is running and the invent endpoint answers 409.
- The display draws a frame over Ziggy's body at columns 2-13, rows 14-23 (see @/web/src/display/agent/docs.md).

### Core Implementation

- Modelled on @/internal/memories: `Open` (missing file = empty; unreadable or corrupt fails, leaving the file untouched), `update` applies a change to a copy under the mutex, saves (temp file in the same dir, 0600, fsync, rename) and only then swaps it in.
- The file holds `hobbies` (oldest first), `nextId` and `lastFailure`. `Add` validates, collapses whitespace in Name and Doing (Doing is read to the model inside a line of instructions), refuses a name equal, case-insensitively, to an existing one, gives it `i<nextId>` (monotonic, so an id is never reused even after a delete) and `Created` = `time.Now().UTC()`, and drops the oldest beyond `Max` (6). `Delete` returns `ErrNotFound` for an unknown id. `LastFailure` / `MarkFailure` record when the server's schedule last failed to invent one, so it backs off.
- `Validate`: name 1-30 and Doing 1-60 runes (measured collapsed), name not one of `Drawn` ("reading", "video games", "painting", "guitar"), posture and spot from their sets, 1-6 palette entries with keys `"1"`..`"6"` and `#rrggbb` colours, exactly 2 frames of exactly 10 rows of exactly 12 chars, each char `.`, `k` (the room's ink) or a palette key present in the palette, and at least 12 non-`.` pixels per frame.

### Things to Know

- Every validation error is a `*InvalidError` whose text is a full sentence ("Frame 1 must have exactly 10 rows."), so the server can show it to admin as is; use `errors.As` to tell it from a save failure.
- The store does not check the frames against the display's sprite at all; it only guarantees the shape the display relies on.

Created and maintained by Nori.
