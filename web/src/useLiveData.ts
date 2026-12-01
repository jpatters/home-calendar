import { useEffect, useRef, useState } from "react";
import type {
  AgentSnapshot,
  BaseballSnapshot,
  CalendarEvent,
  Config,
  HockeySnapshot,
  HotTubSnapshot,
  InventedHobby,
  PoolSnapshot,
  Room,
  ScreenCard,
  SnowDaySnapshot,
  TideSnapshot,
  Timer,
  Timers,
  WSFrame,
  WeatherSnapshot,
} from "./types";

/**
 * The timers, with how many milliseconds the server's clock is ahead of this
 * browser's when they arrived, so a countdown can follow the server's time.
 */
export interface LiveTimers {
  list: Timer[];
  serverOffsetMs: number;
}

const NO_TIMERS: LiveTimers = { list: [], serverOffsetMs: 0 };

function liveTimers(t: Timers | undefined): LiveTimers {
  if (!t) return NO_TIMERS;
  return { list: t.timers ?? [], serverOffsetMs: Date.parse(t.now) - Date.now() };
}

export interface LiveData {
  ready: boolean;
  connected: boolean;
  config: Config | null;
  events: CalendarEvent[];
  weather: WeatherSnapshot | null;
  snowday: SnowDaySnapshot | null;
  tide: TideSnapshot | null;
  baseball: BaseballSnapshot | null;
  hockey: HockeySnapshot | null;
  pool: PoolSnapshot | null;
  hottub: HotTubSnapshot | null;
  agent: AgentSnapshot | null;
  screen: ScreenCard | null;
  /** The hobbies Ziggy invented, oldest first. */
  hobbies: InventedHobby[];
  /** Whether Ziggy's room is dark; lit until the server says otherwise. */
  room: Room;
  /** Ziggy's timers, running and ended. */
  timers: LiveTimers;
}

const LIT: Room = { dark: false };

const INITIAL: LiveData = {
  ready: false,
  connected: false,
  config: null,
  events: [],
  weather: null,
  snowday: null,
  tide: null,
  baseball: null,
  hockey: null,
  pool: null,
  hottub: null,
  agent: null,
  screen: null,
  hobbies: [],
  room: LIT,
  timers: NO_TIMERS,
};

export function useLiveData(): LiveData {
  const [state, setState] = useState<LiveData>(INITIAL);
  const wsRef = useRef<WebSocket | null>(null);
  const backoffRef = useRef(1000);

  useEffect(() => {
    let closed = false;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

    const connect = () => {
      if (closed) return;
      const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
      const url = `${proto}//${window.location.host}/api/ws`;
      const ws = new WebSocket(url);
      wsRef.current = ws;

      ws.onopen = () => {
        backoffRef.current = 1000;
        setState((s) => ({ ...s, connected: true }));
      };

      ws.onmessage = (ev) => {
        let frame: WSFrame;
        try {
          frame = JSON.parse(ev.data);
        } catch {
          return;
        }
        setState((s) => {
          switch (frame.type) {
            case "snapshot":
              return {
                ready: true,
                connected: true,
                config: frame.config,
                events: frame.events ?? [],
                weather: frame.weather,
                snowday: frame.snowday ?? null,
                tide: frame.tide ?? null,
                baseball: frame.baseball ?? null,
                hockey: frame.hockey ?? null,
                pool: frame.pool ?? null,
                hottub: frame.hottub ?? null,
                agent: frame.agent ?? null,
                screen: frame.screen ?? null,
                hobbies: frame.hobbies ?? [],
                room: frame.room ?? LIT,
                timers: liveTimers(frame.timers),
              };
            case "calendar":
              return { ...s, events: frame.events ?? [] };
            case "weather":
              return { ...s, weather: frame.weather };
            case "snowday":
              return { ...s, snowday: frame.snowday ?? null };
            case "tide":
              return { ...s, tide: frame.tide ?? null };
            case "baseball":
              return { ...s, baseball: frame.baseball ?? null };
            case "hockey":
              return { ...s, hockey: frame.hockey ?? null };
            case "pool":
              return { ...s, pool: frame.pool ?? null };
            case "hottub":
              return { ...s, hottub: frame.hottub ?? null };
            case "agent":
              return { ...s, agent: frame.agent ?? null };
            case "screen":
              return { ...s, screen: frame.screen ?? null };
            case "hobbies":
              return { ...s, hobbies: frame.hobbies ?? [] };
            case "room":
              return { ...s, room: frame.room ?? LIT };
            case "timers":
              return { ...s, timers: liveTimers(frame.timers) };
            case "config":
              return { ...s, config: frame.config };
            default:
              return s;
          }
        });
      };

      ws.onclose = () => {
        setState((s) => ({ ...s, connected: false }));
        if (closed) return;
        const delay = backoffRef.current;
        backoffRef.current = Math.min(delay * 2, 30000);
        reconnectTimer = setTimeout(connect, delay);
      };

      ws.onerror = () => {
        ws.close();
      };
    };

    connect();

    return () => {
      closed = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      wsRef.current?.close();
    };
  }, []);

  return state;
}
