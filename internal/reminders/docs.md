# Noridoc: reminders

Path: @/internal/reminders

### Overview

- Lets Ziggy read, add to and check off the household's Apple Reminders lists (mainly the shared grocery list). Apple has no server API for upgraded/shared Reminders lists (iCloud CalDAV stopped carrying them in iOS 13), and the calendar server runs in Docker on Linux, so the only way in is EventKit on a Mac.
- The package itself holds the `List` / `Item` types and the server-side HTTP `Client` that talks to the Mac. The `bridge` subpackage (@/internal/reminders/bridge) is the HTTP service that runs *on* the Mac, and `remindertest` (@/internal/reminders/remindertest) runs that same service over an in-memory store for tests.
- The Mac binary is @/cmd/reminders-bridge (setup in @/cmd/reminders-bridge/README.md): a LaunchAgent on an always-on Mac signed in to the iCloud account that owns (or was invited to) the lists.

### How it fits into the larger codebase

```
 Ziggy tools (get_lists / add_to_list / check_off)   admin "Lists Ziggy can use"
   internal/agent/tools/lists.go                      GET /api/agent/reminders/lists
            |  tools.Deps.Lists                                 |
            v                                                   v
   internal/reminders.Client  (built by internal/server from secrets.Reminders)
            |  HTTP on the LAN, "Authorization: Bearer <REMINDERS_TOKEN>"
            v
 Mac mini: cmd/reminders-bridge (LaunchAgent)
   bridge.Handler --> bridge.Store = bridge.EventKit --> go-eventkit (cgo) --> EventKit / iCloud
```

- @/internal/server builds a `reminders.New(url, token)` client from @/internal/secrets `Reminders()` in `refreshAgent` (as `tools.Deps.Lists`), in `handlePutReminders` (to verify a connection by listing lists before saving), and in `handleGetReminderLists` (the admin list picker). See @/internal/server/docs.md.
- @/internal/agent/tools consumes the client through its `ListsControl` interface; which lists Ziggy may touch is `agent.reminderLists` in config (list ids, ticked in @/web/src/admin `ReminderLists.tsx`). The Mac service itself has no notion of which lists are allowed; it serves every list it can see to anyone with the token, and the allow-list is enforced on the calendar server side.
- The token lives only in `secrets.json` / `REMINDERS_TOKEN`; config (which is broadcast to every browser) holds just the list ids.
- go-eventkit (`github.com/BRO3886/go-eventkit`, v0.16.0) is cgo and builds stubs off macOS that return `ErrUnsupported`, so importing `bridge` does not break Linux/Docker builds of the server; only the Mac binary actually reaches EventKit.

### Core Implementation

- **Wire protocol** (`bridge.Handler`), all JSON, all behind a bearer token compared with `subtle.ConstantTimeCompare` (mismatch: 401 `{"error":"wrong token"}`):

| Route | Result |
|---|---|
| `GET /lists` | `[{id, title}]` of every list on the Mac |
| `GET /lists/{list}/items` | open items `[{id, title}]` of that list |
| `POST /lists/{list}/items` `{title}` | the created item; body capped at 4 KiB; title whitespace-collapsed (`strings.Fields` joined by a space), must be 1-300 chars else 400 |
| `POST /lists/{list}/items/{item}/complete` | the completed item |

  `bridge.ErrNotFound` becomes 404 `{"error":"not found"}`; any other store error is logged on the Mac and answered 500.
- **Client (`client.go`)**: `New(baseURL, token)` keeps only scheme and host; each request has an 8 s timeout (`callTimeout`, inside Ziggy's per-turn deadline). Path segments are `url.PathEscape`d. Every failure is a sentence suitable for speaking or showing in admin:

| Response | Error |
|---|---|
| transport failure / unreadable body | "couldn't reach the Reminders service at <host>" |
| `Content-Type` not `application/json` | "something answered at <host>, but it isn't the Reminders service" |
| 401 | `ErrBadToken` |
| 404 | `ErrNotFound` (but on `Lists`, a 404 means "isn't the Reminders service", since the service always has `/lists`) |
| other non-200 | the service's `error` text, or "isn't the Reminders service" when there is none |
| 200 with undecodable JSON | "isn't the Reminders service" |

- **`bridge.EventKit` adapter (`eventkit.go`)** implements `bridge.Store` on top of a small `eventKit` interface (the subset of go-eventkit used, with `kit` wrapping `*ek.Client`). Its shape is dictated by go-eventkit's matching rules:
  - go-eventkit filters reminders by list *title* (its list-id option is treated as a name, case-insensitively), so `Items` resolves the id to a title, fetches open reminders by title, then keeps only those whose `ListID` equals the requested id (two lists can share a title).
  - `Add` creates by list name (go-eventkit puts it on the first list with that title). If the new reminder's `ListID` is not the requested list, it deletes it and refuses with a `sayable` error ("more than one list is named …; rename one", or, if the delete fails, that it was added to the wrong list and couldn't be removed).
  - `Complete` looks the reminder up by id, but go-eventkit matches id *prefixes*, so it requires the exact id, the same list, and not already completed; otherwise `ErrNotFound`.
  - `NewEventKit` returns `ek.ErrAccessDenied` when macOS hasn't granted Reminders access; @/cmd/reminders-bridge/main.go turns that and `ErrUnsupported` into fatal setup messages.
- **remindertest**: `New(t, lists...)` starts `httptest` with the real `bridge.Handler` and `Token` over an in-memory `Store` (sequential `item-N` ids, done flags). `Fail(err)` makes every call fail, `FailWrites(err)` only `Add`/`Complete`; `Open` and `ItemID` are assertion helpers. Used by the client, server and tool tests so they exercise the real wire protocol.
- **Mac binary (@/cmd/reminders-bridge)**: `main.go` requires `REMINDERS_TOKEN` of at least 16 chars, listens on `-addr` (default `:8787`), plain HTTP on the LAN. `build.sh` links with `-sectcreate __TEXT __info_plist Info.plist` (so macOS TCC has usage descriptions and will prompt when run under launchd) and ad-hoc signs with the fixed identifier `com.home-calendar.reminders-bridge`, so a rebuild keeps the access already granted. `com.home-calendar.reminders-bridge.plist` is the LaunchAgent template (token in `EnvironmentVariables`, `KeepAlive`, log file under `~/Library/Logs`).

### Things to Know

- **Error privacy**: go-eventkit's errors name every list on the Mac (e.g. "list not found: X (available: A, B, C)"). Since the service's error text reaches Ziggy and the admin page, `answer` only passes through `sayable` errors (ones the bridge words itself); every other store error is logged on the Mac and replaced by a fixed sentence pointing at the Mac's reminders-bridge log. This keeps names of lists that were not shared with Ziggy from leaking.
- `ErrNotFound` covers "no such list", "no such item", "item is on a different list" and "item already done" alike, on both sides of the wire.
- The adapter is tested in `eventkit_test.go` against `fakeKit`, a fake that mirrors go-eventkit v0.16.0's behaviour (title matching, id-prefix lookup, first-list-by-title creation, list-naming errors). Upgrading go-eventkit means re-checking those rules against the fake.
- Only open items are ever returned; completed reminders are invisible to the calendar server.

Created and maintained by Nori.
