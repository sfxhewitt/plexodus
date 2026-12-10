import { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { api, User } from "./api";

/** Fetches a URL, showing any cached copy immediately while revalidating. */
export function useApi<T>(url: string | null) {
  const [data, setData] = useState<T | undefined>(() => (url ? api.cached<T>(url) : undefined));
  const [error, setError] = useState<string>();
  const [tick, setTick] = useState(0);
  const current = useRef(url);

  useEffect(() => {
    current.current = url;
    if (!url) return;
    const cached = api.cached<T>(url);
    if (cached) setData(cached);
    else setData(undefined);
    setError(undefined);
    api.get<T>(url).then(
      (d) => current.current === url && setData(d),
      (e: Error) => current.current === url && setError(e.message),
    );
  }, [url, tick]);

  const reload = useCallback(() => setTick((t) => t + 1), []);
  return { data, error, reload, setData };
}

/**
 * Like useApi, for results that follow typing: what was showing stays up
 * until the answer for the new text arrives (no blank flash between
 * letters), an answer already fetched shows at once, and a slow answer for
 * older text never replaces a newer one. `fresh` says the data is for this
 * URL rather than left over from the one before.
 */
export function useLiveApi<T>(url: string | null) {
  const [got, setGot] = useState<{ url: string; data: T }>();
  const [failed, setFailed] = useState<{ url: string; message: string }>();
  useEffect(() => {
    if (!url) return;
    let live = true;
    api.get<T>(url).then(
      (data) => live && setGot({ url, data }),
      (e: Error) => live && setFailed({ url, message: e.message }),
    );
    return () => {
      live = false;
    };
  }, [url]);
  if (!url) return { data: undefined, fresh: false, error: undefined };
  const mine = got?.url === url ? got.data : api.cached<T>(url);
  return { data: mine ?? got?.data, fresh: mine !== undefined, error: failed?.url === url ? failed.message : undefined };
}

export function useDebounced<T>(value: T, ms: number) {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

export const UserContext = createContext<{
  user: User | null;
  setUser: (u: User | null) => void;
  /** Opens "Who's watching?" (or profile management). */
  openProfiles?: (manage?: boolean) => void;
}>({
  user: null,
  setUser: () => {},
});

export const useUser = () => useContext(UserContext);
