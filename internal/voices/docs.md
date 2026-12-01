# Noridoc: voices

Path: @/internal/voices

### Overview

- Learns the household's voices from ordinary use, with no enrollment, so Ziggy can be told who is speaking. Each hearing is a speaker embedding (512 floats from the CAM++ model in @/cmd/voiceprint), its length in seconds, and the WAV clip.
- Owns `voices.json` (owner-only, beside `config.json`) holding each voice's id, name, hearing count and times, whether Ziggy has been prompted to ask its name, and up to `MaxSamples` embeddings; and a `voices/` directory beside it (owner-only) holding up to `MaxClips` WAV clips per voice so the household can listen to a voice before naming or merging it.
- Embeddings never leave the package: `Voice` (what `List` returns) has no embedding field, and `Result` carries only the id, name, count and asked flag.

### How it fits into the larger codebase

```
 Echo -> Home Assistant -> voiceprint (cmd/voiceprint, Wyoming proxy) -> STT
                              | POST /api/voices/heard {embedding, seconds, wav}
                              v
 internal/server  -- Identify(Heard) --> internal/voices  -> voices.json, voices/*.wav
   |-- admin /api/voices: List, Rename, SetCalendars, Merge, Delete, Clip
   `-- the next spoken converse takes the latest Result -> internal/agent
           situation message ("sounds like Ellie (voice v2)"), name_voice tool -> NameUnnamed,
           MarkAsked once Ziggy has been told to ask a voice's name
```

- Opened once at startup with `Open(PathFor(configPath))`, like @/internal/memories. A corrupt `voices.json` fails startup rather than being replaced.
- Voice data is private household data: it is served only by the admin voice endpoints, never in `/api/config`, `/api/agent` or WebSocket frames.

### Core Implementation

- `Identify` L2-normalises the embedding and scores every voice as the highest cosine similarity among its samples. With the best and second-best scores:
  - best `>= MatchAt` (0.50) and ahead of the second by `>= Margin` (0.08): a match. `Heard` and `LastHeard` update and the clip is kept; only if the clip is at least `LearnSeconds` (1.5 s) long is the embedding added as a sample (oldest dropped past `MaxSamples`), so a voice follows gradual change (a cold, a growing child) without learning from short, noisy clips.
  - best `< NewBelow` (0.30), or no voices yet, and the clip at least `LearnSeconds` long: a new unnamed voice with this embedding as its only sample and the clip kept. A shorter clip that matches no voice is unknown, so short, noisy clips never start voices.
  - anything else, or a clip shorter than `MinSeconds` (1 s): unknown (`Result.VoiceID == ""`), and nothing is learned or kept.
- Each `Identify` logs one calibration line, e.g. `voices: heard 2.1s: best v3 0.71, next v1 0.42 → v3` (`→ new v4`, `→ unknown`, or `too short → unknown`), so thresholds can be tuned from real hearings.
- `Identify` also forgets unnamed voices heard only once whose hearing is more than `PruneAfter` (30 days) before `Heard.At`, so visitors and misheard one-offs don't pile up.
- Ids are `v1`, `v2`, … from a counter stored in the file, so a deleted or merged-away id is never handed out again; they are short so the model can say and pass them (`name_voice`).
- Names are whitespace-collapsed (`strings.Fields`, so a name can't break the line Ziggy is given about the speaker) and must be 1–40 characters, else `ErrInvalid`. `Rename` (admin) merges the voice into another voice that already has the name (case-insensitively) and returns the merged voice. `NameUnnamed` (Ziggy's `name_voice`) never merges: it refuses a voice that already has a name with `ErrAlreadyNamed`, so Ziggy can't overwrite a name the household set, and a name another voice already has with `ErrNameTaken`, whose sentence tells Ziggy a grown-up can merge the two voices in the calendar's settings; only an admin can join two voices.
- `Merge(from, into)` adds `from`'s hearings, samples and clips to `into`, widens its first/last heard times, and gives it `from`'s name only if it has none. Samples and clips carry no times of their own, so the two lists are concatenated with the less recently heard voice's first (`from`'s on a tie) and then capped to `MaxSamples` / `MaxClips`: the caps drop the staler voice's entries first, and `Voice.Clips` stays oldest first except where two voices' hearing periods overlapped.
- `Voice.Calendars` lists the ids of the configured calendars that are a named voice's person's. `SetCalendars(id, ids)` replaces the list (ids trimmed, blanks and duplicates dropped, order kept) and refuses an unnamed voice with `ErrNotNamed`; `Merge` and a merging `Rename` keep the union (the target's ids first); `Delete` drops them with the voice. The store does not know the config, so an id of a calendar that was since removed stays until the list is next set; whoever uses the list ignores such ids. `List` never returns a nil list, and a file written before calendars existed opens with none.
- Every change goes through `update`: apply to a deep copy under the mutex, write new clip files (temp file + rename, `0600`), write `voices.json` the same way, and only then swap the copy in. If either write fails, the new clips are removed and nothing changes. Clip files no voice refers to any more (dropped past `MaxClips`, deleted, pruned) are removed after the save. A hearing that is unknown and prunes nothing writes nothing. `voices.json` is rewritten on every hearing, so it is written compact (`json.Marshal`, not indented).
- `Open` deletes any `.wav` in the clips directory that no voice refers to: a crash between writing a clip and saving `voices.json` would otherwise leave it there forever. A failure to delete one is only logged; an unreadable clips directory fails `Open`.

### Things to Know

- Clip files are named `<clipId>.wav` (a UUID), not by voice, so merging moves clips by changing ids in `voices.json` without renaming files. `Clip` only reads ids listed on that voice, so a request can't reach other files.
- The thresholds are starting points for CAM++ on household audio; the log line is how to recalibrate them.
- `Heard.At` is when the hearing happened (zero means now) and drives both the voice's times and pruning.
- Identify rejects an empty, all-zero or non-finite embedding, or one whose length differs from the stored samples, with `ErrBadEmbedding` rather than guessing; nothing changes.

Created and maintained by Nori.
