import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { useDebounced, useLiveApi } from "./hooks";

// Films and shows that aren't in the library (not out yet, or not added
// yet), shared by the TV and web interfaces. Search lists them under the
// library's own results; they can go on the Watchlist and turn into the
// ordinary, playable title when they arrive.

export type Upcoming = {
  tmdbId: number; kind: "movie" | "show"; title: string; year?: number;
  /** YYYY-MM-DD; missing while no date has been announced. */
  releaseDate?: string;
  poster?: string; overview?: string;
  /** On your Watchlist, waiting to arrive. */
  wanted: boolean;
};

export const upcomingKey = (u: Pick<Upcoming, "kind" | "tmdbId">) => `${u.kind}:${u.tmdbId}`;

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** "Coming 5 Mar 2027", "Coming soon", or (already out) "Not in your library yet". */
export function upcomingLabel(u: Pick<Upcoming, "releaseDate">, now = new Date()) {
  if (!u.releaseDate) return "Coming soon";
  const d = new Date(u.releaseDate + "T23:59:59");
  if (isNaN(d.getTime())) return "Coming soon";
  if (d < now) return "Not in your library yet";
  // Day first whatever the device's region says: TVs often claim to be American.
  return `Coming ${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()}`;
}

/** Whether it is out already (somewhere), just not in the library. */
export const isOut = (u: Pick<Upcoming, "releaseDate">, now = new Date()) => !!u.releaseDate && new Date(u.releaseDate + "T23:59:59") < now;

/** Puts a title on the Watchlist to wait for, or takes it off. Returns the library item if it has arrived meanwhile. */
export async function setWanted(u: Upcoming, on: boolean) {
  const r = await api.post<{ itemId?: number }>("/api/wanted", { kind: u.kind, tmdbId: u.tmdbId, on });
  api.invalidate("/api/watchlist");
  api.invalidate("/api/search/upcoming");
  return r;
}

export const wantedMessage = (u: Upcoming, on: boolean) =>
  on ? `${u.title} is on your Watchlist. It will be ready to play when it arrives.` : `${u.title} removed from your Watchlist`;

/**
 * A list of such titles whose Watchlist state can be flipped: the change
 * shows at once and is put back if the server refuses. `toggle` resolves to
 * the message to show.
 */
export function useWantedToggle(items: Upcoming[] | undefined) {
  const [flips, setFlips] = useState<Record<string, boolean>>({});
  // A new list from the server is the truth again.
  useEffect(() => setFlips({}), [items]);
  const list = (items || []).map((u) => (upcomingKey(u) in flips ? { ...u, wanted: flips[upcomingKey(u)] } : u));
  const toggle = useCallback(async (u: Upcoming) => {
    const on = !u.wanted;
    const k = upcomingKey(u);
    setFlips((f) => ({ ...f, [k]: on }));
    try {
      const r = await setWanted(u, on);
      return r.itemId ? { message: `${u.title} is in your library and now on your Watchlist`, itemId: r.itemId } : { message: wantedMessage(u, on) };
    } catch (e) {
      setFlips((f) => ({ ...f, [k]: !on }));
      return { message: (e as Error).message };
    }
  }, []);
  return { list, toggle };
}

/**
 * TMDB's matches for what was typed that aren't in the library. Asked for
 * on its own, after a pause in typing, so it never holds the library's
 * results back; if TMDB can't be reached there is simply nothing to show.
 */
export function useUpcomingSearch(q: string) {
  const dq = useDebounced(q.trim(), 350);
  const want = dq.length >= 2 && dq === q.trim();
  const { data, fresh } = useLiveApi<{ items: Upcoming[] }>(want ? `/api/search/upcoming?q=${encodeURIComponent(dq)}` : null);
  // Leftovers from the text before aren't shown against new text.
  const items = want && fresh ? data?.items : undefined;
  const { list, toggle } = useWantedToggle(items);
  return { items: list, toggle };
}
