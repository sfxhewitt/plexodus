import { api } from "./api";

// Watch together (see internal/api/together.go): everyone in a session
// streams the file themselves; the server only keeps the shared play/pause
// state and position. The player polls it, follows changes made by others
// and sends its own user's play, pause and seek.

export interface TogetherState {
  code: string;
  /** "K7QM-2XPA" */
  display: string;
  itemId: number;
  fileId: number;
  playing: boolean;
  /** Seconds, as of the answer. */
  position: number;
  /** Bumped on every play, pause and seek. */
  seq: number;
  by?: string;
  host: boolean;
  people: string[];
}

export type TogetherAction = "play" | "pause" | "seek";

/** How far apart (seconds) a player may drift before it is pulled back in step. */
export const togetherDrift = 2;
export const togetherPollMs = 1000;

const path = (code: string) => `/api/together/${encodeURIComponent(code)}`;

export const together = {
  create: (itemId: number, fileId: number, position: number) =>
    api.post<TogetherState>("/api/together", { itemId, fileId, position }),
  join: (code: string) => api.post<TogetherState>(`${path(code)}/join`),
  state: (code: string) => api.get<TogetherState>(path(code)),
  control: (code: string, action: TogetherAction, position: number) =>
    api.post<TogetherState>(`${path(code)}/control`, { action, position }),
  /** Also sent as the page closes, so it can't wait for an answer. */
  leave: (code: string) => {
    const url = `${path(code)}/leave`;
    if (!navigator.sendBeacon?.(url, new Blob([], { type: "application/json" }))) {
      fetch(url, { method: "POST", keepalive: true }).catch(() => {});
    }
  },
};

/** The link that opens a session for someone else. */
export const togetherLink = (code: string) => `${window.location.origin}/together/${code}`;

/** Where in the player a session should open: its title, file and current spot. */
export const togetherPlayPath = (s: TogetherState) =>
  `/play/${s.itemId}?file=${s.fileId}&together=${s.code}&from=${Math.max(0, Math.floor(s.position))}`;
