import type {
  AgentAuth,
  BaseballTeam,
  Config,
  DiaryEntry,
  GeoResult,
  HockeyTeam,
  HotTubSnapshot,
  InventedHobby,
  Memory,
  PoolSnapshot,
  ReminderList,
  RoomLight,
  Satellite,
  TideStation,
  Voice,
  VoicePipeline,
} from "./types";

export async function getConfig(): Promise<Config> {
  const res = await fetch("/api/config");
  if (!res.ok) throw new Error(`GET /api/config ${res.status}`);
  return res.json();
}

export async function putConfig(c: Config): Promise<Config> {
  const res = await fetch("/api/config", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(c),
  });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || `PUT /api/config ${res.status}`);
  }
  return res.json();
}

export async function putLayout(layout: object | null): Promise<void> {
  const res = await fetch("/api/layout", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(layout),
  });
  if (!res.ok) throw new Error(`PUT /api/layout ${res.status}`);
}

export async function refreshCalendars(): Promise<void> {
  await fetch("/api/calendar/refresh", { method: "POST" });
}

export async function refreshWeather(): Promise<void> {
  await fetch("/api/weather/refresh", { method: "POST" });
}

export async function refreshSnowDay(): Promise<void> {
  await fetch("/api/snowday/refresh", { method: "POST" });
}

export async function refreshTide(): Promise<void> {
  await fetch("/api/tide/refresh", { method: "POST" });
}

export async function refreshBaseball(): Promise<void> {
  await fetch("/api/baseball/refresh", { method: "POST" });
}

export async function refreshHockey(): Promise<void> {
  await fetch("/api/hockey/refresh", { method: "POST" });
}

export async function refreshPool(): Promise<void> {
  await fetch("/api/pool/refresh", { method: "POST" });
}

export async function refreshHotTub(): Promise<void> {
  await fetch("/api/hottub/refresh", { method: "POST" });
}

export async function closeScreen(): Promise<void> {
  const res = await fetch("/api/screen", { method: "DELETE" });
  if (!res.ok) throw new Error(`DELETE /api/screen ${res.status}`);
}

export async function dismissTimer(id: string): Promise<void> {
  const res = await fetch(`/api/timers/${encodeURIComponent(id)}`, { method: "DELETE" });
  if (!res.ok) throw new Error(`DELETE /api/timers/${id} ${res.status}`);
}

export function screenImageUrl(url: string): string {
  return `/api/screen/image?url=${encodeURIComponent(url)}`;
}

export async function setHotTubTarget(targetF: number): Promise<HotTubSnapshot> {
  const res = await fetch("/api/hottub/target", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ targetF }),
  });
  if (!res.ok) throw new Error(`POST /api/hottub/target ${res.status}`);
  return res.json();
}

export async function setPoolTarget(targetC: number): Promise<PoolSnapshot> {
  const res = await fetch("/api/pool/target", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ targetC }),
  });
  if (!res.ok) throw new Error(`POST /api/pool/target ${res.status}`);
  return res.json();
}

// The credential endpoints answer errors with {"error": "message"}; that
// message is what the admin shows, so it becomes the thrown error's message.
// Assistant endpoints answer errors as {"error": "..."}, which becomes the
// thrown Error's message.
async function agentRequest<T>(method: string, path: string, body?: object): Promise<T> {
  const res = await fetch(`/api/agent${path}`, {
    method,
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || `${method} /api/agent${path} ${res.status}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

// The voice endpoints answer errors the same way as the assistant ones.
async function voicesRequest<T>(method: string, path: string, body?: object): Promise<T> {
  const res = await fetch(`/api/voices${path}`, {
    method,
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || `${method} /api/voices${path} ${res.status}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

// The hobby endpoints answer errors the same way as the assistant ones.
async function hobbiesRequest<T>(method: string, path: string): Promise<T> {
  const res = await fetch(`/api/hobbies${path}`, { method });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || `${method} /api/hobbies${path} ${res.status}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

// The diary endpoints answer errors the same way as the hobby ones.
async function diaryRequest<T>(method: string, path: string): Promise<T> {
  const res = await fetch(`/api/diary${path}`, { method });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || `${method} /api/diary${path} ${res.status}`);
  }
  return res.status === 204 ? (undefined as T) : res.json();
}

function agentAuthRequest<T = AgentAuth>(method: string, path: string, body?: object): Promise<T> {
  return agentRequest<T>(method, `/auth${path}`, body);
}

export function getAgentAuth(): Promise<AgentAuth> {
  return agentAuthRequest("GET", "");
}

export function startChatGPTSignIn(): Promise<{ authorizeUrl: string }> {
  return agentAuthRequest("POST", "/chatgpt/start");
}

export function completeChatGPTSignIn(redirectUrl: string): Promise<AgentAuth> {
  return agentAuthRequest("POST", "/chatgpt/complete", { redirectUrl });
}

export function signOutChatGPT(): Promise<AgentAuth> {
  return agentAuthRequest("DELETE", "/chatgpt");
}

export function putAgentApiKey(key: string): Promise<AgentAuth> {
  return agentAuthRequest("PUT", "/api-key", { key });
}

export function clearAgentApiKey(): Promise<AgentAuth> {
  return agentAuthRequest("DELETE", "/api-key");
}

export function putAgentGoogle(json: string): Promise<AgentAuth> {
  return agentAuthRequest("PUT", "/google", { json });
}

export function clearAgentGoogle(): Promise<AgentAuth> {
  return agentAuthRequest("DELETE", "/google");
}

export function putAgentHomeAssistant(url: string, token: string): Promise<AgentAuth> {
  return agentAuthRequest("PUT", "/home-assistant", { url, token });
}

export function clearAgentHomeAssistant(): Promise<AgentAuth> {
  return agentAuthRequest("DELETE", "/home-assistant");
}

export function putAgentReminders(url: string, token: string): Promise<AgentAuth> {
  return agentAuthRequest("PUT", "/reminders", { url, token });
}

export function clearAgentReminders(): Promise<AgentAuth> {
  return agentAuthRequest("DELETE", "/reminders");
}

export function getReminderLists(): Promise<ReminderList[]> {
  return agentRequest("GET", "/reminders/lists");
}

export function getRoomLights(): Promise<RoomLight[]> {
  return agentRequest("GET", "/home-assistant/lights");
}

export function getPipelines(): Promise<VoicePipeline[]> {
  return agentRequest("GET", "/home-assistant/pipelines");
}

export function getSatellites(): Promise<Satellite[]> {
  return agentRequest("GET", "/home-assistant/satellites");
}

export async function geocode(query: string, signal?: AbortSignal): Promise<GeoResult[]> {
  const res = await fetch(`/api/weather/geocode?q=${encodeURIComponent(query)}`, { signal });
  if (!res.ok) throw new Error(`GET /api/weather/geocode ${res.status}`);
  const data = await res.json();
  return Array.isArray(data) ? data : [];
}

export async function tideStationSearch(query: string, signal?: AbortSignal): Promise<TideStation[]> {
  const res = await fetch(`/api/tide/stations?q=${encodeURIComponent(query)}`, { signal });
  if (!res.ok) throw new Error(`GET /api/tide/stations ${res.status}`);
  const data = await res.json();
  return Array.isArray(data) ? data : [];
}

export async function baseballTeamSearch(query: string, signal?: AbortSignal): Promise<BaseballTeam[]> {
  const res = await fetch(`/api/baseball/teams?q=${encodeURIComponent(query)}`, { signal });
  if (!res.ok) throw new Error(`GET /api/baseball/teams ${res.status}`);
  const data = await res.json();
  return Array.isArray(data) ? data : [];
}

export async function hockeyTeamSearch(query: string, signal?: AbortSignal): Promise<HockeyTeam[]> {
  const res = await fetch(`/api/hockey/teams?q=${encodeURIComponent(query)}`, { signal });
  if (!res.ok) throw new Error(`GET /api/hockey/teams ${res.status}`);
  const data = await res.json();
  return Array.isArray(data) ? data : [];
}

export async function listMemories(): Promise<Memory[]> {
  return (await agentRequest<{ memories: Memory[] }>("GET", "/memories")).memories;
}

export function addMemory(text: string): Promise<Memory> {
  return agentRequest("POST", "/memories", { text });
}

export function updateMemory(id: string, text: string): Promise<Memory> {
  return agentRequest("PUT", `/memories/${encodeURIComponent(id)}`, { text });
}

export function deleteMemory(id: string): Promise<void> {
  return agentRequest("DELETE", `/memories/${encodeURIComponent(id)}`);
}

export async function listVoices(): Promise<Voice[]> {
  return (await voicesRequest<{ voices: Voice[] }>("GET", "")).voices;
}

/** Names a voice; if another voice already has that name the two are merged and the merged voice is returned. */
export function renameVoice(id: string, name: string): Promise<Voice> {
  return voicesRequest("PUT", `/${encodeURIComponent(id)}`, { name });
}

/** Replaces the configured calendars that are a named voice's; the server refuses an unnamed voice. */
export function setVoiceCalendars(id: string, calendars: string[]): Promise<Voice> {
  return voicesRequest("PUT", `/${encodeURIComponent(id)}`, { calendars });
}

export function mergeVoice(id: string, into: string): Promise<void> {
  return voicesRequest("POST", `/${encodeURIComponent(id)}/merge`, { into });
}

export function deleteVoice(id: string): Promise<void> {
  return voicesRequest("DELETE", `/${encodeURIComponent(id)}`);
}

export function voiceClipUrl(id: string, clipId: string): string {
  return `/api/voices/${encodeURIComponent(id)}/clips/${encodeURIComponent(clipId)}`;
}

/** The hobbies Ziggy invented, oldest first. */
export async function listHobbies(): Promise<InventedHobby[]> {
  return (await hobbiesRequest<{ hobbies: InventedHobby[] }>("GET", "")).hobbies;
}

export function deleteHobby(id: string): Promise<void> {
  return hobbiesRequest("DELETE", `/${encodeURIComponent(id)}`);
}

/** Asks Ziggy to invent a hobby now; resolves once he has, which can take minutes. */
export function inventHobby(): Promise<InventedHobby> {
  return hobbiesRequest("POST", "/invent");
}

/** Ziggy's diary entries, newest first. */
export async function listDiary(): Promise<DiaryEntry[]> {
  return (await diaryRequest<{ entries: DiaryEntry[] }>("GET", "")).entries;
}

export function deleteDiaryEntry(date: string): Promise<void> {
  return diaryRequest("DELETE", `/${encodeURIComponent(date)}`);
}

/** Asks Ziggy to write the entry for the current diary date now; resolves once he has, which can take minutes. */
export function writeDiaryEntry(): Promise<DiaryEntry> {
  return diaryRequest("POST", "/write");
}
