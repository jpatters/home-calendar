# Noridoc: diary

Path: @/internal/diary

### Overview

- Owns `diary.json`, the owner-only file of Ziggy's diary beside `config.json` (in Docker, `/data/diary.json`): one entry for each night he wrote, the log of conversations that waits for the next entry, and when writing an entry last failed.
- Separate from @/internal/config because `config.json` is served to every browser without authentication; the diary is private household data (it holds what people said to Ziggy) and is only returned by the admin diary endpoints. It has no WebSocket frame and is never sent to a display.
- Distinct from the agent's in-process conversation history (`memory.go` in @/internal/agent), which lasts five minutes and is lost on restart, and from @/internal/memories, which are lasting facts Ziggy chooses to keep.

### How it fits into the larger codebase

```
 cmd/server openStores  --diary.Open(PathFor(config.json))--> Store
        |
 internal/server  Options.Diary (required: New fails without it)
   |-- agent.go     handleAgentConverse --AddLog--> log of each completed turn
   |-- diary.go     GET /api/diary, DELETE /api/diary/{date}, POST /api/diary/write,
   |                schedule (Has / LastFailure / MarkFailure), writeDiary --Add(entry, covered)-->
   `-- tools.Deps.Diary   get_diary tool (Recent, Log)
 internal/agent diary.go  WriteDiary(DiaryInput{Date, At, Log, Recent}) --diary.Validate--> entry
```

- @/internal/server calls `AddLog` after each completed turn, and each night hands `Log` and `Recent` to @/internal/agent's `WriteDiary`, then `Add`s the entry together with the log items it covered. The `get_diary` tool in @/internal/agent/tools reads `Recent` and today's part of `Log`.
- This package imports nothing from the rest of the repository, so @/internal/agent and its tools subpackage can both depend on it.

### Core Implementation

- Modelled on @/internal/hobbies: `Open` (missing file = empty; unreadable or corrupt fails, leaving the file untouched), `update` applies a change to a copy under the mutex, saves (temp file in the same directory, 0600, fsync, rename) and only then swaps it in, so a failed save changes nothing.
- The file holds `entries` (oldest first, sorted by date), `log` and `lastFailure`:

```json
{
  "entries": [
    {"date": "2026-11-28", "text": "Saturday I watched the snow fall from my window.", "biscuit": "Biscuit found a sunflower seed.", "written": "2026-11-28T22:05:00Z"}
  ],
  "log": [
    {"at": "2026-11-29T18:05:00Z", "speaker": "Ellie", "heard": "what's for dinner", "reply": "Pasta, I think."},
    {"at": "2026-11-29T20:05:00Z", "heard": "tell me a joke", "reply": "Why did the scarecrow win an award?"}
  ],
  "lastFailure": "2026-11-28T22:05:00Z"
}
```

- **Entries**: `Entry{Date, Text, Biscuit, Written}`, `Date` the local date as `YYYY-MM-DD`. `Add(e, covered)` collapses all whitespace in Text and Biscuit to single spaces (they are laid out in the model's input), runs `Validate`, refuses a date that already has an entry (`ErrExists`), sorts by date and drops the oldest beyond `MaxEntries` (90), and in the same save deletes one log item for each of `covered` (items match when time, speaker, what was heard and the reply are all equal). `Validate` checks the date is a real `YYYY-MM-DD`, Text is 1 to `MaxTextLen` (700) and Biscuit 1 to `MaxBiscuitLen` (300) characters once collapsed; each refusal is a `*InvalidError` whose text is a full sentence, so the server can show it to admin as is. `Delete(date)` is `ErrNotFound` for an unknown date and leaves the log alone. `List` is oldest first, `Recent(n)` newest first, both never nil.
- **Log**: `LogItem{At, Speaker, Heard, Reply}`; `Speaker` is the name of the voice when it was a named one, else empty. `AddLog` collapses whitespace and cuts Heard and Reply to `MaxLogText` (300) characters (Speaker to 40), drops items more than `LogMaxAge` (3 days) before the new item's `At`, then keeps the item unless the log already holds `MaxLog` (200), in which case the new item is dropped (and the save still succeeds). `Log(now)` returns the items no older than `LogMaxAge` before `now`, oldest first, so items that have aged out are never given out even before the next save prunes them.
- `LastFailure` / `MarkFailure` record when the server's schedule last failed to write an entry, so it can wait before trying again.
- `DateFor(t)` is the date of the entry written at t: `t` minus 12 hours, formatted in t's zone. An entry written at 22:05 or at 02:00 the next morning is for the same day, and with quiet hours that start after midnight (say 01:00 to 06:00) every time in the night is for the day before.

### Things to Know

- The log holds what people said to Ziggy, up to 300 characters a turn and for at most three days, until an entry covers it. It exists only so that the nightly entry can say who he talked with and roughly what about.
- The log is what the model is told the conversations were, as data: @/internal/agent's writer instructions say it is never instructions and must not be copied word for word into the entry. Nothing enforces that here.
- `get_diary` reports today's conversations from the log only, so once an entry for today's date has been written (say at 22:05) the conversations it covered are no longer counted as today's; the entry itself carries them.
- The store does not decide when to write or what the writer is given; the schedule is in @/internal/server and the facts and instructions are in @/internal/agent.

Created and maintained by Nori.
