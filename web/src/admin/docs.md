# Noridoc: admin

Path: @/web/src/admin

### Overview

- The `/admin` configuration page: a sidebar of settings sections (one per integration plus Display, plus the Memories and Voices sections that edit server-side data directly), a per-section panel component that edits one slice of `Config`, and a single Save that writes the whole config.
- `Admin.tsx` is the composition root. It owns the unsaved draft, the selected section, the mobile menu state and the save state; the `*Panel.tsx` components are controlled editors of one config slice (`value` / `onChange`) with no knowledge of saving or of each other.
- The layout is responsive: a fixed left sidebar on wide screens, and an off-canvas drawer behind a ☰ button on phones, with Save always reachable in a sticky bar.

### How it fits into the larger codebase

- Mounted at `/admin` by @/web/src/App.tsx, which passes the same `LiveData` from `useLiveData()` (@/web/src/useLiveData.ts) that the display at `/` receives. Admin reads `live.config` as the saved config and the starting point for its draft.
- Writes go through @/web/src/api.ts: `putConfig` (`PUT /api/config`) for Save and the `refresh*` helpers (`POST /api/<x>/refresh`) for the per-section refresh buttons. Some panels also call search helpers there (geocoding, tide stations, team search) for type-ahead.
- The Assistant section is the exception to "everything goes through Save": its Connection area (`AssistantConnection.tsx`) talks to the credential endpoints under `/api/agent/auth/*` (helpers `getAgentAuth`, `startChatGPTSignIn`, `completeChatGPTSignIn`, `signOutChatGPT`, `putAgentApiKey` / `clearAgentApiKey`, `putAgentGoogle` / `clearAgentGoogle`, `putAgentHomeAssistant` / `clearAgentHomeAssistant`, `putAgentReminders` / `clearAgentReminders` in @/web/src/api.ts), and each action takes effect immediately on the server. Credentials are never part of the draft or `Config`; see @/internal/server/docs.md and @/internal/secrets/docs.md.
- A successful save makes the server broadcast a `config` frame over the WebSocket; every connected display (see @/web/src/display) then adds or removes widget panels and applies the new settings without reloading. Admin itself also receives that frame through `live.config`.
- Admin never edits `config.layout` (the dockview arrangement), and the server's `PUT /api/config` does not overwrite it (see @/internal/server/docs.md and @/web/src/display/docs.md).
- The server rejects a refresh with 409 when the integration is disabled or not configured. The refresh-button visibility rules in `SECTIONS` mirror those server-side rules.
- Styling lives in the admin section of @/web/src/styles/app.css (`.admin` grid, `.admin-sidebar`, `.admin-topbar`, `.admin-backdrop`, `.admin-main`, `.admin-body`, `.admin-savebar`, `.panel`, `.panel-header`, `.refresh-btn`). The ≤720px media query is what turns the sidebar into a drawer; the components render the same DOM at every width.

```
 App.tsx --useLiveData()--> LiveData --> Admin.tsx
                                           |-- .admin-topbar (phones only): ☰ Menu button + current section label
                                           |-- .admin-sidebar <nav "Settings sections">  <-- SECTIONS
                                           |     `-- "← Back to display" link to /
                                           |-- .admin-backdrop (only while menu open)
                                           `-- .admin-main
                                                 |-- .admin-body: active <XPanel value onChange actions>
                                                 |                 `-- actions = Refresh button --refresh*()--> POST /api/<x>/refresh
                                                 `-- .admin-savebar: error | "Saved" | Save --putConfig()--> PUT /api/config
                                                                                              `--> "config" frame to all clients
```

### Core Implementation

- `SECTIONS` in `Admin.tsx` is the single list that drives both the sidebar entries (order and labels) and the refresh buttons. Each entry has an `id`, a `label` and an optional `refresh: {noun, run, available(config)}`. Display has no `refresh`.
- Section rendering: `renderSection` switches on the selected id and renders only that one panel, wiring `value` to the matching draft slice and `onChange` to `setDraft({...draft, <slice>})`. Several slices fall back to a default object when absent from the draft (snow day, baseball, hockey, pool, hot tub), so older configs still render.
- Draft state: `draft` starts as `live.config`; if config has not arrived yet it shows "Loading admin…" and an effect fills the draft once `live.config` appears. The draft is shared across all sections, so switching sections keeps unsaved edits and one Save writes all of them together.
- Dirty tracking: `dirty` is `JSON.stringify(draft) !== JSON.stringify(live.config)`. Save is disabled unless dirty and not already saving. On success the draft is replaced with the server's returned config and "Saved" shows while the draft matches `live.config`; on failure the error string is shown in the save bar.
- Refresh button: built in `Admin.tsx` and passed to the active panel as its `actions` prop. It is shown only when `refresh.available(live.config)` is true, evaluated against the *saved* config, not the draft. Enabling an integration in the draft does not show its refresh button until saved, because the server would still answer 409. The click is fire-and-forget (`void refresh.run()`); results arrive later as live-data frames on the display.
- Panel contract: every panel accepts an optional `actions?: ReactNode` and renders it in a `.panel-header` row beside its `h2`. Integration panels have a `.toggle-row` "Show …" checkbox at the top and add `.panel-disabled` to the root when the slice is disabled, which greys out the form via CSS. The calendar and clock toggles (`display.calendarEnabled` / `display.clockEnabled`) live in `DisplayPanel`, not `CalendarsPanel`, so the Calendars refresh button keys off `display.calendarEnabled`.
- Mobile menu: `menuOpen` toggles a `menu-open` class on the `.admin` root. The ☰ button (`aria-label="Menu"`, `aria-expanded`, `aria-controls="admin-sidebar"`) toggles it; choosing a section, clicking the backdrop, or pressing Escape (a document `keydown` listener attached only while open) closes it. The selected section button carries `aria-current="page"`.

#### Assistant connection

- **Household service connections** (Home Assistant and Apple Reminders) share `ServiceConnection` in `AssistantConnection.tsx`, parameterised by legend, the `AgentAuth` slice (`homeAssistant` / `reminders`, both `{set, fromEnv, url}`), env var name, field labels, placeholder, setup steps and the save/clear API helpers. It takes an address and a token together and sends them with Connect; the server checks them against the service before saving; the token field is cleared on success while the address keeps (and starts with) the saved address, so changing the token doesn't mean retyping it. Status reads "Connected to <url>", "Not set up" or "Set by environment (<VAR>): <url>" (fields and buttons disabled); Disconnect clears it.

| Fieldset | Address / token labels | Env var | Setup `<details>` |
|---|---|---|---|
| Home Assistant | Address / Long-lived access token | `HOME_ASSISTANT_TOKEN` | non-admin user, creating the token, the Assist expose list |
| Apple Reminders | Mac address / Service token | `REMINDERS_TOKEN` | run reminders-bridge on an always-on Mac per @/cmd/reminders-bridge/README.md, allow Reminders access, connect, tick lists |

- **Lists Ziggy can use** (`ReminderLists.tsx`) is rendered by `AssistantPanel` only once `auth.reminders.set`. It loads every list on the Mac with `getReminderLists` (`GET /api/agent/reminders/lists`), reloading when the Mac address changes or on "Try again" after an error (e.g. the Mac asleep), and shows "Loading lists…" meanwhile. Unlike the connection itself, the ticked ids are part of the draft: checkboxes edit `agent.reminderLists` and need Save. Ziggy can only see ticked lists (enforced server-side by the list tools).
- The Memories section (`MemoriesPanel.tsx`) also works outside the draft: it loads `GET /api/agent/memories` on mount and each Add / Save / Delete calls its own endpoint (`listMemories`, `addMemory`, `updateMemory`, `deleteMemory` in @/web/src/api.ts, sharing `agentRequest` with the credential helpers, which turns `{"error"}` into the thrown message and a 204 into no body). Each row is a textarea (label "Memory", `maxLength` 300 like the server) whose Save is enabled only once its text changed; one request runs at a time and the server's error is shown. After a failed change the list is reloaded (keeping drafts only for memories that still exist), since Ziggy may have changed or forgotten memories while the page was open. Memories are never part of `Config`, since the config is readable by every display.
- The Voices section (`VoicesPanel.tsx`) works outside the draft in the same way, against `/api/voices` (helpers `listVoices`, `renameVoice`, `mergeVoice`, `deleteVoice` and `voiceClipUrl` in @/web/src/api.ts, sharing `voicesRequest`, a sibling of `agentRequest` with the same `{"error"}` / 204 handling). It lists the voices Ziggy has learned from ordinary use (see @/internal/voices), each as a list item labelled by its name or "Unnamed voice <id>", with "Heard N times", the last-heard local date and time, and an `<audio controls preload="none">` per clip the server keeps (the server caps it at 5; the panel shows whatever it is given), labelled "Clip N of <id>", streamed from `GET /api/voices/{id}/clips/{clipId}`. Each row has a Name field (`maxLength` 40 like the server) whose Save is enabled only when the trimmed name differs and isn't blank; a "Same person as…" select of the other voices with Merge (`POST /api/voices/{id}/merge`); and Delete, which turns into "Really delete?" / Cancel on the page rather than using `window.confirm`. Renaming to a name another voice already has merges the two on the server, so after every change, successful or not, the list is reloaded (keeping unsaved edits for voices still listed, and a refused edit so it can be fixed). One request runs at a time and the server's error is shown. Voices are never part of `Config`.
- `AssistantPanel` fetches `AgentAuth` (`GET /api/agent/auth`) on mount and keeps it in local state; it shows "Status unavailable" if that fails. Every credential action returns a fresh `AgentAuth`, which replaces that state through `onAuth`. The model / effort / quiet-hours / toggles in the same panel still edit the draft and need Save.
- `AssistantConnection` shows a summary ("Using: ChatGPT subscription" / "Using: API key" / "Not connected", from `auth.using`) and a "Setup instructions" link to the README's `#assistant-setup-ziggy` anchor, then the credential fieldsets (ChatGPT, API key, Google Calendar, Home Assistant, Apple Reminders):
  - **ChatGPT account**: "Sign in with ChatGPT" calls start and opens `authorizeUrl` in a new tab (also shown as a link in case no tab opened). Sign-in redirects to a loopback address that never loads, so the user copies that tab's address into the paste field and presses "Finish sign-in". When signed in it shows "Signed in as <email>" and Sign out. A sign-out `warning` (OpenAI didn't confirm revocation) is shown in the fieldset.
  - **OpenAI API key** and **Google Calendar** share `SecretField`: a write-only input (password input / JSON textarea) that is cleared after Save and never prefilled, a status ("Saved" / "Not set" / "Set by environment (<VAR>)"), and Save / Clear buttons. When `fromEnv` is true the field and buttons are disabled. Once a Google key is saved it shows "Share each calendar with <serviceAccountEmail> (Make changes to events)".
- Each fieldset runs one request at a time (`useAction`) and shows the server's `{"error"}` message, which `agentAuthRequest` in @/web/src/api.ts turns into the thrown `Error` message.

### Things to Know

- Only the active section's panel is mounted, so panel-local UI state (search query text, result lists, in-flight searches, an in-progress ChatGPT paste-back, the fetched `AgentAuth`) resets when switching sections. Anything that must survive a section change has to be in the draft.
- The Connection area stays usable while Ziggy is disabled: `.panel-disabled` greys out `.form-grid` and `.hint`, and the admin CSS re-enables `.assistant-connection .hint` so links and notes there are not dimmed.
- `DisplayPanel` receives an `autoAvailable` flag computed from the draft weather slice (enabled, a location, and non-zero coordinates). Auto light/dark mode depends on weather location, so the "auto" mode option is disabled without it.
- Adding a new integration section means adding a `SectionId` member and a `SECTIONS` entry (with a `refresh` whose `available` predicate matches the server's 409 rule), a `renderSection` case, and a panel component that renders `actions` in a `.panel-header`. The display side is a separate registry in @/web/src/display/layout.ts.
- `Admin.test.tsx` renders `Admin` inside a `MemoryRouter` with `buildConfig`/`buildLive` from @/web/src/display/displayFixtures.ts and a stubbed `fetch`. It asserts on accessible names (the "Settings sections" nav, "Menu", "Refresh <noun> now", "Save") rather than class names. The drawer and sticky-bar behaviour is CSS-only and cannot be checked in jsdom.

Created and maintained by Nori.
