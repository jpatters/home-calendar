import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import {
  DockviewDefaultTab,
  DockviewReact,
  type DockviewApi,
  type DockviewReadyEvent,
  type IDockviewPanelHeaderProps,
  type IDockviewPanelProps,
} from "dockview-react";
import "dockview-react/dist/styles/dockview.css";
import type { CalendarEvent } from "../types";
import type { LiveData } from "../useLiveData";
import CalendarView from "./CalendarView";
import ClockWidget from "./ClockWidget";
import WeatherWidget from "./WeatherWidget";
import WeatherModal from "./WeatherModal";
import SnowDayWidget from "./SnowDayWidget";
import TideWidget from "./TideWidget";
import TideModal from "./TideModal";
import BaseballWidget from "./BaseballWidget";
import HockeyWidget from "./HockeyWidget";
import PoolWidget from "./PoolWidget";
import PoolModal from "./PoolModal";
import HotTubWidget from "./HotTubWidget";
import HotTubModal from "./HotTubModal";
import AgentPanel from "./agent/AgentPanel";
import CallCentrePanel from "./agent/CallCentrePanel";
import { followedGames } from "./agent/scene";
import { converse } from "./agent/agentApi";
import EventModal from "./EventModal";
import DayModal from "./DayModal";
import ScreenModal from "./ScreenModal";
import TimerBar from "./TimerBar";
import { reloadPage } from "../browser";
import { closeScreen, dismissTimer, putLayout } from "../api";
import { usePreservedScroll } from "./usePreservedScroll";
import {
  applyLayout,
  buildDefaultLayout,
  DOCK_THEME,
  enabledWidgetIds,
  reconcilePanels,
  serializeLayout,
  type WidgetId,
} from "./layout";

interface Props {
  live: LiveData;
}

// Panels render through dockview portals, which still sit inside this React
// tree, so they read live data from context instead of panel params.
interface DisplayContextValue {
  live: LiveData;
  openWeather: () => void;
  openTide: () => void;
  openPool: () => void;
  openHotTub: () => void;
  sendToAgent: (text: string) => Promise<void>;
  selectEvent: (ev: CalendarEvent) => void;
  selectDay: (dayISO: string) => void;
}

const DisplayContext = createContext<DisplayContextValue | null>(null);

function useDisplay(): DisplayContextValue {
  const ctx = useContext(DisplayContext);
  if (!ctx) throw new Error("display panel rendered outside DisplayContext");
  return ctx;
}

function PanelFrame({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  usePreservedScroll(ref);
  return (
    <div className="dock-panel" ref={ref}>
      {children}
    </div>
  );
}

function CalendarPanel() {
  const { live, selectEvent, selectDay } = useDisplay();
  return (
    <PanelFrame>
      <div className="calendar-pane">
      <CalendarView
        events={live.events}
        defaultView={live.config?.display.defaultView ?? "week"}
        onEventClick={selectEvent}
        onDayClick={selectDay}
        weather={live.weather}
        weatherConfig={live.config?.weather}
        />
      </div>
    </PanelFrame>
  );
}

function panel(render: (ctx: DisplayContextValue) => JSX.Element) {
  return function WidgetPanel(_: IDockviewPanelProps) {
    return <PanelFrame>{render(useDisplay())}</PanelFrame>;
  };
}

const PANELS: Record<WidgetId, React.FunctionComponent<IDockviewPanelProps>> = {
  calendar: CalendarPanel,
  clock: panel(() => <ClockWidget />),
  weather: panel(({ live, openWeather }) => (
    <WeatherWidget weather={live.weather} config={live.config?.weather} onOpen={openWeather} />
  )),
  snowday: panel(({ live }) => (
    <SnowDayWidget snowday={live.snowday} config={live.config?.snowDay} />
  )),
  tide: panel(({ live, openTide }) => (
    <TideWidget tide={live.tide} config={live.config?.tide} onOpen={openTide} />
  )),
  baseball: panel(({ live }) => (
    <BaseballWidget baseball={live.baseball} config={live.config?.baseball} />
  )),
  hockey: panel(({ live }) => <HockeyWidget hockey={live.hockey} config={live.config?.hockey} />),
  pool: panel(({ live, openPool }) => <PoolWidget pool={live.pool} onOpen={openPool} />),
  hottub: panel(({ live, openHotTub }) => (
    <HotTubWidget hottub={live.hottub} onOpen={openHotTub} />
  )),
  agent: panel(({ live, sendToAgent }) =>
    live.config?.agent.persona === "callcentre" ? (
      <CallCentrePanel agent={live.agent} settings={live.config.agent} onSend={sendToAgent} />
    ) : (
    <AgentPanel
      agent={live.agent}
      weather={live.weather}
      location={live.config?.weather}
      invented={live.hobbies}
      teamGames={live.config ? followedGames(live.hockey, live.baseball, live.config) : undefined}
      roomDark={live.room.dark}
      settings={live.config?.agent ?? DEFAULT_AGENT_SETTINGS}
      onSend={sendToAgent}
    />
    ),
  ),
};

// The agent panel only exists once config has arrived; this satisfies the
// types for the frame before that.
const DEFAULT_AGENT_SETTINGS = { textInputEnabled: false, quietStart: "22:00", quietEnd: "07:00", voiceDelayMs: 0 };

function newConversationId(): string {
  return `display-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

// Enabled widgets always have a panel, so a close button would only make a
// widget vanish until panels are next reconciled.
function Tab(props: IDockviewPanelHeaderProps) {
  return <DockviewDefaultTab {...props} hideClose />;
}

// The default 10px band along the dock's outer edge is too thin for a finger.
const EDGE_DROP_ZONE = {
  activationSize: { type: "pixels" as const, value: 40 },
  size: { type: "pixels" as const, value: 40 },
};

function setLocked(api: DockviewApi, locked: boolean): void {
  api.updateOptions({ locked, disableDnd: locked });
  for (const group of api.groups) group.header.hidden = locked;
}

export default function Display({ live }: Props) {
  const [selectedEvent, setSelectedEvent] = useState<CalendarEvent | null>(null);
  const [selectedDay, setSelectedDay] = useState<string | null>(null);
  const [tideOpen, setTideOpen] = useState(false);
  const [weatherOpen, setWeatherOpen] = useState(false);
  const [poolOpen, setPoolOpen] = useState(false);
  const [hotTubOpen, setHotTubOpen] = useState(false);
  // Owned here rather than by the panel because dockview remounts a panel's
  // component when it is moved; the server forgets idle conversations.
  const [conversationId] = useState(newConversationId);
  // `at` of the card this display closed, hidden locally until the server's
  // closed frame arrives; a newer card has a different `at` and shows.
  const [closedScreenAt, setClosedScreenAt] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  const apiRef = useRef<DockviewApi | null>(null);
  const editingRef = useRef(editing);
  // JSON of the saved layout last applied to the dock, so a config frame that
  // carries the same layout (e.g. the echo of our own save) is not re-applied.
  const appliedLayoutRef = useRef<string | null>(null);

  const ids = enabledWidgetIds(live.config);
  const idsKey = ids.join(",");
  const savedLayout = live.config?.layout ?? null;
  const layoutKey = JSON.stringify(savedLayout);
  const persona = live.config?.agent.persona;

  useEffect(() => {
    editingRef.current = editing;
    const api = apiRef.current;
    if (api) setLocked(api, !editing);
  }, [editing]);

  useEffect(() => {
    const api = apiRef.current;
    if (!api) return;
    if (!editingRef.current && layoutKey !== appliedLayoutRef.current) {
      applyLayout(api, savedLayout, ids, live.config);
      appliedLayoutRef.current = layoutKey;
    } else {
      reconcilePanels(api, ids, live.config);
    }
    setLocked(api, !editingRef.current);
    // ids, savedLayout and the panel titles are tracked through their keys.
  }, [layoutKey, idsKey, persona]);

  if (!live.ready) {
    return <div className="loading">Loading…</div>;
  }

  const onReady = (event: DockviewReadyEvent) => {
    const api = event.api;
    apiRef.current = api;
    applyLayout(api, savedLayout, ids, live.config);
    appliedLayoutRef.current = layoutKey;
    setLocked(api, !editingRef.current);
    // Groups created by dragging or reconciling start with a visible header.
    api.onDidAddGroup((group) => {
      group.header.hidden = !editingRef.current;
    });
  };

  const save = async (layout: object | null) => {
    setSaveError(null);
    try {
      await putLayout(layout);
      appliedLayoutRef.current = JSON.stringify(layout);
      setEditing(false);
    } catch {
      setSaveError("Couldn't save layout");
    }
  };

  const done = () => {
    const api = apiRef.current;
    if (api) void save(serializeLayout(api));
  };

  const reset = () => {
    const api = apiRef.current;
    if (!api) return;
    buildDefaultLayout(api, ids, live.config);
    void save(null);
  };

  const screenCard = live.screen && live.screen.at !== closedScreenAt ? live.screen : null;

  const dismissScreen = () => {
    if (screenCard) setClosedScreenAt(screenCard.at);
    // Close failures are ignored; the server's screen frames carry its state.
    closeScreen().catch(() => {});
  };

  const dismissEndedTimer = (id: string) => {
    // Failures are ignored; the server's timers frames carry its state, and it
    // removes an ended timer by itself after a few minutes.
    dismissTimer(id).catch(() => {});
  };

  const ctx: DisplayContextValue = {
    live,
    openWeather: () => setWeatherOpen(true),
    openTide: () => setTideOpen(true),
    openPool: () => setPoolOpen(true),
    openHotTub: () => setHotTubOpen(true),
    sendToAgent: async (text) => {
      await converse(text, conversationId);
    },
    selectEvent: setSelectedEvent,
    selectDay: setSelectedDay,
  };

  return (
    <DisplayContext.Provider value={ctx}>
      <div className={editing ? "display editing" : "display"}>
        <div className="display-dock">
          <DockviewReact
            components={PANELS}
            defaultTabComponent={Tab}
            onReady={onReady}
            theme={DOCK_THEME}
            dndStrategy="pointer"
            disableFloatingGroups
            dndEdges={EDGE_DROP_ZONE}
          />
        </div>

        <footer className="status-row">
          <div className="connection-indicator">
            <span className={live.connected ? "dot ok" : "dot bad"} />
            {live.connected ? "live" : "reconnecting…"}
          </div>
          <TimerBar timers={live.timers} onDismiss={dismissEndedTimer} />
          <div className="status-actions">
            {saveError && (
              <span className="layout-error" role="alert">
                {saveError}
              </span>
            )}
            {editing ? (
              <>
                <button type="button" className="status-btn" onClick={reset}>
                  Reset layout
                </button>
                <button type="button" className="status-btn primary" onClick={done}>
                  Done
                </button>
              </>
            ) : (
              <button type="button" className="status-btn" onClick={() => setEditing(true)}>
                Edit layout
              </button>
            )}
            <button type="button" className="status-btn" onClick={reloadPage}>
              <span aria-hidden="true">↻ </span>Refresh
            </button>
          </div>
        </footer>
      </div>

      {tideOpen && live.tide && (
        <TideModal tide={live.tide} config={live.config?.tide} onClose={() => setTideOpen(false)} />
      )}
      {weatherOpen && live.weather && (
        <WeatherModal
          weather={live.weather}
          config={live.config?.weather}
          onClose={() => setWeatherOpen(false)}
        />
      )}
      {poolOpen && live.pool && (
        <PoolModal pool={live.pool} onClose={() => setPoolOpen(false)} />
      )}
      {hotTubOpen && live.hottub && (
        <HotTubModal hottub={live.hottub} onClose={() => setHotTubOpen(false)} />
      )}
      {selectedEvent && (
        <EventModal event={selectedEvent} onClose={() => setSelectedEvent(null)} />
      )}
      {selectedDay && (
        <DayModal
          dayISO={selectedDay}
          events={live.events}
          onClose={() => setSelectedDay(null)}
          onEventClick={(ev) => {
            setSelectedDay(null);
            setSelectedEvent(ev);
          }}
        />
      )}
      {screenCard && (
        // Keyed by `at` so a replacement card starts scrolled to the top.
        <ScreenModal key={screenCard.at} card={screenCard} onClose={dismissScreen} />
      )}
    </DisplayContext.Provider>
  );
}
