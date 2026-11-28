# reminders-bridge

Apple has no online API for Reminders. Upgraded and shared lists can only be
reached through EventKit on a Mac or iPhone. `reminders-bridge` runs on a Mac
that stays on. It lets the calendar server read your Reminders lists, add to
them and check items off over your local network, and iCloud syncs every
change to everyone's iPhones.

The Mac must be signed in to the iCloud account that owns your lists, or that
was invited to them.

## Build

You need Go and Apple's command line tools (EventKit is reached through cgo):

```sh
xcode-select --install          # once, if `xcode-select -p` fails
brew install go                 # or the installer from go.dev
git clone https://github.com/jpatters/home-calendar.git
cd home-calendar
cmd/reminders-bridge/build.sh    # builds ~/bin/reminders-bridge
```

`build.sh` embeds `Info.plist`, which says why the program wants Reminders
(macOS won't ask on behalf of a program that doesn't), and signs it with a
fixed identifier so a rebuild keeps the access you granted. A plain
`go build` produces a binary macOS may refuse without asking.

## Run it at login

1. Make a token: `openssl rand -hex 32`.
2. Copy `com.home-calendar.reminders-bridge.plist` to `~/Library/LaunchAgents/`.
   Replace `YOU` with your user name and `PASTE-THE-TOKEN-HERE` with the token.
   Then `chmod 600` the copy, because it holds the token.
3. Load it:

   ```sh
   launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.home-calendar.reminders-bridge.plist
   ```

4. macOS asks whether `reminders-bridge` may access your Reminders. Allow it.
   If no prompt appears and `~/Library/Logs/reminders-bridge.log` says access isn't
   granted, turn it on in **System Settings → Privacy & Security → Reminders**,
   then restart the service:

   ```sh
   launchctl kickstart -k gui/$(id -u)/com.home-calendar.reminders-bridge
   ```

It has to be a LaunchAgent (it runs in your login session), not a
LaunchDaemon. EventKit needs the logged-in user. Keep the Mac logged in, and
set it never to sleep: **System Settings → Energy → Prevent automatic
sleeping**.

If macOS asks again after a rebuild, allow it again. If Reminders access
stays denied, `tccutil reset Reminders com.home-calendar.reminders-bridge`
clears the old answer so it asks afresh on the next start.

## Connect the calendar

In the calendar's admin page, go to **Assistant → Apple Reminders**. Enter
`http://<the Mac's address>:8787` and the token, press **Connect**, then tick
the lists Ziggy can use. He can't see the others.

## API

Every request needs `Authorization: Bearer <token>`.

| Request | Answer |
| --- | --- |
| `GET /lists` | `[{"id","title"}]` |
| `GET /lists/{list}/items` | the list's open items, `[{"id","title"}]` |
| `POST /lists/{list}/items` with `{"title":"Milk"}` | the new item |
| `POST /lists/{list}/items/{item}/complete` | the checked-off item |

Traffic is plain HTTP on your network, so anyone who can watch it there can
read the token.
