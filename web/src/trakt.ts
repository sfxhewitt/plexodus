import { useCallback, useEffect, useState } from "react";
import { api } from "./api";

/** What the last sync of this profile's Trakt account did (see internal/trakt). */
export interface TraktStatus {
  at?: number;
  lastOk?: number;
  running: boolean;
  sent: number;
  pulled: number;
  noId: number;
  error?: string;
  onTrakt: number;
  notFound: number;
  fromTrakt: number;
}

export interface TraktInfo {
  /** The server has a Trakt API app to talk to Trakt with. */
  configured: boolean;
  appSource: "" | "settings" | "environment";
  /** This viewer may enter the API app (the server's admin). */
  canSetUp: boolean;
  account: { username: string; linkedAt: number; pull: boolean; plexPlays: boolean; status: TraktStatus } | null;
  /** A code waiting to be entered at trakt.tv/activate. */
  /** paste: sign in at url and paste the code Trakt shows; otherwise type userCode at url. */
  link: { userCode: string; url: string; expiresAt: number; error?: string; paste?: boolean } | null;
}

/** Where a Trakt API app is made, and what to type there. */
export const TRAKT_NEW_APP = "https://developer.trakt.tv";
export const TRAKT_REDIRECT = "urn:ietf:wg:oauth:2.0:oob";

/**
 * This profile's Trakt link, kept fresh while a code is waiting or a sync
 * is running (every 2 s), otherwise every 30 s.
 */
export function useTrakt() {
  const [info, setInfo] = useState<TraktInfo>();
  const [error, setError] = useState<string>();
  const [waiting, setWaiting] = useState(0); // "Sync now" pressed at
  const busy = !!info?.link && !info.link.error && !info.link.paste || !!info?.account?.status.running || Date.now() - waiting < 8000;

  const load = useCallback(() => api.get<TraktInfo>("/api/trakt").then(setInfo).catch((e) => setError((e as Error).message)), []);
  useEffect(() => {
    load();
  }, [load]);
  useEffect(() => {
    const t = setInterval(load, busy ? 2000 : 30_000);
    return () => clearInterval(t);
  }, [busy, load]);

  const run = async (what: () => Promise<TraktInfo>) => {
    setError(undefined);
    try {
      setInfo(await what());
      return true;
    } catch (e) {
      setError((e as Error).message);
      return false;
    }
  };
  return {
    info, error, busy,
    link: (paste = false) => run(() => api.post<TraktInfo>("/api/trakt/link", { paste })),
    finishLink: (code: string) => run(() => api.post<TraktInfo>("/api/trakt/link/code", { code })),
    cancelLink: () => run(() => api.del<TraktInfo>("/api/trakt/link")),
    unlink: () => run(() => api.del<TraktInfo>("/api/trakt")),
    setPlexPlays: (plexPlays: boolean) => run(() => api.put<TraktInfo>("/api/trakt", { plexPlays })),
    setPull: (pull: boolean) => run(() => api.put<TraktInfo>("/api/trakt", { pull })),
    syncNow: () => {
      setWaiting(Date.now());
      return run(() => api.post<TraktInfo>("/api/trakt/sync"));
    },
    saveApp: (clientId: string, clientSecret: string) => run(() => api.put<TraktInfo>("/api/trakt/app", { clientId, clientSecret })),
  };
}

function ago(ts: number) {
  const s = Math.max(0, Date.now() / 1000 - ts);
  if (s < 90) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  return `${Math.round(s / 86400)} days ago`;
}

const plays = (n: number) => `${n.toLocaleString()} ${n === 1 ? "play" : "plays"}`;

/** The status in plain words, one sentence per line. */
export function traktSummary(st: TraktStatus): string[] {
  if (!st.at) return ["The first sync starts within a few seconds of linking and sends your whole history."];
  const out: string[] = [];
  out.push(`Last synced ${ago(st.at)}. ${plays(st.onTrakt)} from Plexodus ${st.onTrakt === 1 ? "is" : "are"} on Trakt` +
    (st.fromTrakt ? `, and ${plays(st.fromTrakt)} came from Trakt.` : "."));
  if (st.noId) out.push(`${plays(st.noId)} will be sent once ${st.noId === 1 ? "its title is" : "their titles are"} matched.`);
  if (st.notFound) out.push(`Trakt doesn't know the ${st.notFound === 1 ? "title" : "titles"} of ${plays(st.notFound)}.`);
  return out;
}

/** A film or show with plays of this profile on Trakt. */
export interface TraktSent { kind: "movie" | "show"; tmdb: number; title: string; year?: number; plays: number; inPlex: number; last: number }
export interface TraktBlocked { kind: "movie" | "show"; tmdb: number; title: string }
export interface TraktSentList { sent: TraktSent[]; blocked: TraktBlocked[]; removed?: number }
