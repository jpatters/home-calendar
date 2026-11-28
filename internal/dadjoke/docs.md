# Noridoc: dadjoke

Path: @/internal/dadjoke

### Overview

- Supplies the dad jokes Ziggy tells once in a while, fetched from icanhazdadjoke.com (`DefaultURL`).
- A `Teller` keeps one joke ready in the background and decides per turn, by a random roll, whether this turn gets it (about one turn in `OneIn`, 10).

### How it fits into the larger codebase

```
 cmd/server  server.Options{DadJokes: dadjoke.DefaultURL}
        |
 internal/server newAgent(issuer, jokesURL)
        |  dadjoke.New(jokesURL, nil).Maybe   (skipped when the URL is empty)
        v
 internal/agent  Options.Joke -> situation(): called once per turn, outside quiet hours
        |
        v
 per-turn developer message: "... finish it with this dad joke ... <joke> If you need to ask them something, skip the joke."
```

- @/internal/server only builds a `Teller` when `Options.DadJokes` is non-empty; server tests leave it empty, so they never reach the real site.
- @/internal/agent decides when to ask: never during quiet hours (so no joke is used up at night), and only in the per-turn situation message, never the cached opening instructions. Whether the model actually tells the joke is up to the model.

### Core Implementation

- `New(url, roll)` starts fetching the first joke straight away, so a turn never waits on the site. A nil `roll` means `rand.N(OneIn) == 0`; tests pass their own.
- `Maybe()` rolls under the mutex: a no returns "" and leaves the ready joke for a later turn. A yes takes the ready joke and clears it, so each joke is told at most once even when turns overlap. The joke taken can be "" if the first fetch hasn't arrived or the last one failed. Every call then runs `refill`, which starts a fetch when nothing is ready or in flight, so a failed fetch is retried on the very next turn, lucky or not.
- `refill` (called with the mutex held) starts a background goroutine only when nothing is ready and no fetch is in flight, so at most one fetch runs at a time.
- `fetch` sends `GET` with `Accept: application/json` and `User-Agent: home-calendar/1.0 (+https://github.com/jpatters/home-calendar)` (the site asks clients to name the app and give a contact URL), using an HTTP client with a 5 s timeout. It decodes `{"id","joke","status"}` and keeps the trimmed `joke`.

### Things to Know

- Errors (network, non-200 status, undecodable JSON) are logged with a `dadjoke:` prefix and leave no joke ready. There is no background retry loop: the next turn triggers the next fetch, so a site that stays down sees at most one request per turn.
- The roll happens before the ready joke is looked at, so a yes-roll with nothing ready still spends the roll and yields no joke that turn.

Created and maintained by Nori.
