import { FormEvent, ReactNode, useEffect, useState } from "react";
import { Link, NavLink, useParams } from "react-router-dom";
import { AdminUser, api, fmtSize, Invite, Library, PlexStatus, PlexSyncStatus, ScanProgress, User } from "../api";
import { ChevronLeft, ChevronRight, Copy, Folder, Grid, Link as LinkIcon, Phone, Play, Plus, Refresh, Search, Server, Trash, Users as UsersIcon, X } from "../components/Icons";
import ClaudeAccess from "../components/ClaudeAccess";
import TraktSettings from "../components/Trakt";
import { useApi, useUser } from "../hooks";
import { deviceLipSync, native, phoneLipSync } from "../native";

function ago(ts?: number | string) {
  if (!ts) return "never";
  const t = typeof ts === "number" ? ts * 1000 : Date.parse(ts);
  const s = Math.max(0, (Date.now() - t) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

function FolderPicker({ onPick, onClose }: { onPick: (p: string) => void; onClose: () => void }) {
  const [path, setPath] = useState("/");
  const { data, error } = useApi<{ path: string; parent: string; dirs: string[] }>(`/api/fs?path=${encodeURIComponent(path)}`);
  return (
    <div className="modal-back" onClick={onClose}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>Choose a folder</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Close"><X /></button>
        </div>
        <div className="fs-path">{data?.path || path}</div>
        {error && <div className="err">{error}</div>}
        <div className="fs-list">
          {data?.parent && <button onClick={() => setPath(data.parent)}>..</button>}
          {data?.dirs.map((d) => (
            <button key={d} onClick={() => setPath((data.path === "/" ? "" : data.path) + "/" + d)}><Folder size={16} /> {d}</button>
          ))}
        </div>
        <div className="modal-foot">
          <button className="btn primary" onClick={() => data && onPick(data.path)}>Use this folder</button>
        </div>
      </div>
    </div>
  );
}

function LibraryForm({ initial, onDone, onCancel }: { initial?: Library; onDone: () => void; onCancel: () => void }) {
  const [name, setName] = useState(initial?.name || "");
  const [kind, setKind] = useState<"movies" | "shows">(initial?.kind || "movies");
  const [paths, setPaths] = useState<string[]>(initial?.paths || [""]);
  const [trust, setTrust] = useState(initial?.trustDirMtime || false);
  const [picking, setPicking] = useState<number | null>(null);
  const [error, setError] = useState<string>();

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(undefined);
    const body = { name, kind, paths: paths.filter(Boolean), trustDirMtime: trust };
    try {
      if (initial) await api.put(`/api/libraries/${initial.id}`, body);
      else await api.post("/api/libraries", body);
      api.invalidate();
      onDone();
    } catch (err) {
      setError((err as Error).message);
    }
  };

  return (
    <form className="card form" onSubmit={submit}>
      <div className="form-row">
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} placeholder="Movies" /></label>
        <label>Type
          <select value={kind} onChange={(e) => setKind(e.target.value as "movies" | "shows")}>
            <option value="movies">Movies</option>
            <option value="shows">TV shows</option>
          </select>
        </label>
      </div>
      <label>Folders</label>
      {paths.map((p, i) => (
        <div key={i} className="path-row">
          <input value={p} onChange={(e) => setPaths(paths.map((x, j) => (j === i ? e.target.value : x)))} placeholder="/mnt/gdrive/Movies" />
          <button type="button" className="icon-btn glass" onClick={() => setPicking(i)} title="Browse"><Folder size={18} /></button>
          {paths.length > 1 && <button type="button" className="icon-btn glass" onClick={() => setPaths(paths.filter((_, j) => j !== i))}><X size={18} /></button>}
        </div>
      ))}
      <button type="button" className="btn glass sm" onClick={() => setPaths([...paths, ""])}><Plus size={16} /> Add folder</button>
      <label className="check">
        <input type="checkbox" checked={trust} onChange={(e) => setTrust(e.target.checked)} />
        <span>
          <b>Skip unchanged folders</b>
          <span className="muted"> Re-list a folder only when its modified time changes. This makes rescans much faster, but only turn it on if your mount updates folder times when files are added. Local disks and rclone mounts that are written to through the mount do; changes made directly on Google Drive may not show up. A full scan always lists everything, and one runs every night (4am by default). Libraries of 50,000+ files have this switched on automatically once.</span>
        </span>
      </label>
      {error && <div className="err">{error}</div>}
      <div className="form-actions">
        <button className="btn primary">{initial ? "Save" : "Add library"}</button>
        <button type="button" className="btn glass" onClick={onCancel}>Cancel</button>
      </div>
      {picking !== null && (
        <FolderPicker onClose={() => setPicking(null)} onPick={(p) => {
          setPaths(paths.map((x, j) => (j === picking ? p : x)));
          setPicking(null);
        }} />
      )}
    </form>
  );
}

function Libraries() {
  const { data: libs, reload } = useApi<Library[]>("/api/libraries");
  const [scans, setScans] = useState<ScanProgress[]>([]);
  const [editing, setEditing] = useState<Library | "new" | null>(null);

  useEffect(() => {
    let t: ReturnType<typeof setTimeout>;
    const poll = async () => {
      const s = await api.get<ScanProgress[]>("/api/scan/status").catch(() => []);
      setScans(s);
      const running = s.some((x) => x.running);
      if (running) reload();
      t = setTimeout(poll, running ? 1500 : 6000);
    };
    poll();
    return () => clearTimeout(t);
  }, [reload]);

  const scan = async (id: number, full: boolean) => {
    await api.post(`/api/libraries/${id}/scan${full ? "?full=1" : ""}`);
    setTimeout(() => api.get<ScanProgress[]>("/api/scan/status").then(setScans), 300);
  };
  const scanAll = async (full: boolean) => {
    await api.post(`/api/libraries/scan${full ? "?full=1" : ""}`);
    setTimeout(() => api.get<ScanProgress[]>("/api/scan/status").then(setScans), 300);
  };
  const anyRunning = scans.some((x) => x.running);
  const refreshMeta = async (l: Library) => {
    if (!confirm(`Re-fetch posters, descriptions and episode details for everything in "${l.name}" from TMDB? This runs in the background and can take a while for a big library.`)) return;
    await api.post(`/api/libraries/${l.id}/refresh`);
  };
  const remove = async (l: Library) => {
    if (!confirm(`Remove the library "${l.name}"? Your files are not touched.`)) return;
    await api.del(`/api/libraries/${l.id}`);
    api.invalidate();
    reload();
  };

  return (
    <section className="settings-section">
      <div className="section-head">
        <span className="muted">{libs ? `${libs.length} ${libs.length === 1 ? "library" : "libraries"}, rescanned every 15 minutes` : ""}</span>
        {!editing && (
          <div className="row-btns">
            {(libs?.length ?? 0) > 1 && (
              <>
                <button className="btn glass sm" onClick={() => scanAll(false)} disabled={anyRunning} title="Scan every library, one after another"><Refresh size={16} /> Scan all</button>
                <button className="btn glass sm" onClick={() => scanAll(true)} disabled={anyRunning} title="Full scan of every library, one after another">Full scan all</button>
              </>
            )}
            <button className="btn primary sm" onClick={() => setEditing("new")}><Plus size={16} /> Add library</button>
          </div>
        )}
      </div>
      {editing && (
        <LibraryForm initial={editing === "new" ? undefined : editing} onCancel={() => setEditing(null)}
          onDone={() => { setEditing(null); reload(); }} />
      )}
      <div className="lib-list">
        {libs?.map((l) => {
          const s = scans.find((x) => x.libraryId === l.id);
          return (
            <div key={l.id} className="card lib-row">
              <div className="lib-row-main">
                <div className="t">{l.name} <span className="chip">{l.kind === "movies" ? "Movies" : "TV"}</span></div>
                <div className="muted small">{l.paths.join(" · ")}</div>
                <div className="stats">
                  <span><b>{l.count.toLocaleString()}</b> titles</span>
                  <span><b>{l.fileCount.toLocaleString()}</b> files</span>
                  <span><b>{fmtSize(l.totalSize)}</b></span>
                  {l.pendingMetadata > 0 && <span><b>{l.pendingMetadata.toLocaleString()}</b> awaiting metadata</span>}
                  <span>last scan {ago(l.lastScanAt)}</span>
                </div>
                {s?.running && (
                  <div className="scan-live">
                    <div className="spinner sm" /> Scanning: {s.dirs.toLocaleString()} folders listed
                    {s.dirsSkipped ? `, ${s.dirsSkipped.toLocaleString()} skipped` : ""}, {s.files.toLocaleString()} files,
                    {" "}+{s.added} new
                  </div>
                )}
                {!s?.running && s?.finished && (
                  <div className="muted small">
                    Last scan took {((Date.parse(s.finished) - Date.parse(s.started)) / 1000).toFixed(1)}s: +{s.added} new, {s.updated} changed, {s.removed} removed
                    {s.error && <span className="err-inline"> · {s.error}</span>}
                  </div>
                )}
              </div>
              <div className="lib-row-actions">
                <button className="btn glass sm" onClick={() => scan(l.id, false)} disabled={s?.running}><Refresh size={16} /> Scan</button>
                <button className="btn glass sm" onClick={() => scan(l.id, true)} disabled={s?.running} title="List every folder, ignoring remembered folder times">Full scan</button>
                <button className="btn glass sm" onClick={() => refreshMeta(l)} title="Re-fetch metadata for every title in this library">Refresh metadata</button>
                <button className="btn glass sm" onClick={() => setEditing(l)}>Edit</button>
                <button className="icon-btn glass" onClick={() => remove(l)} title="Remove library"><Trash size={18} /></button>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}

type PlexSignInT = {
  enabled: boolean; publish: boolean; publicUrl: string; seenUrl: string; published: string;
  status: { url: string; ok: boolean; error?: string; at: string };
};
type PlexT = { url: string; tokenSet: boolean; tokenFromEnv: boolean; pathMap: string; status: PlexStatus; sync: PlexSyncStatus; signIn: PlexSignInT };
type PlexSection = { title: string; type: string; locations: { plex: string; local: string; exists: boolean }[] };

function PlexImport() {
  const { data, setData } = useApi<PlexT>("/api/plex");
  const [url, setUrl] = useState<string>();
  const [token, setToken] = useState("");
  const [pathMap, setPathMap] = useState<string>();
  const [sections, setSections] = useState<PlexSection[]>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const running = data?.status.running;

  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => api.get<PlexT>("/api/plex").then((d) => {
      setData(d);
      if (!d.status.running) api.invalidate();
    }), 1000);
    return () => clearInterval(t);
  }, [running, setData]);

  const save = async () => {
    const d = await api.put<PlexT>("/api/plex", { url: url ?? data?.url, token, pathMap: pathMap ?? data?.pathMap });
    setData(d);
    setToken("");
    return d;
  };
  const test = async () => {
    setBusy(true);
    setError(undefined);
    try {
      await save();
      setSections(await api.post<PlexSection[]>("/api/plex/test"));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const start = async () => {
    setError(undefined);
    try {
      await api.post("/api/plex/import");
      setData(await api.get<PlexT>("/api/plex"));
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const s = data?.status;
  const locs = sections?.flatMap((x) => x.locations) ?? [];
  const missing = locs.filter((l) => !l.exists).length;
  const noneFound = locs.length > 0 && missing === locs.length;

  return (
    <section className="settings-section">
      <h2>Import from Plex</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Brings over your Plex libraries, artwork, descriptions, watch history and intro/credit markers in one pass. Your files aren't read, so it's fast even on Google Drive. Afterwards Plexodus keeps itself up to date and Plex is optional.
        </p>
        <div className="form-row">
          <label>Plex server URL
            <input value={url ?? data?.url ?? ""} onChange={(e) => setUrl(e.target.value)} placeholder="http://127.0.0.1:32400" />
          </label>
          <label>Token
            <input type="password" value={token} onChange={(e) => setToken(e.target.value)}
              placeholder={data?.tokenSet ? (data.tokenFromEnv ? "set from PLEX_TOKEN" : "saved") : "X-Plex-Token"} />
          </label>
        </div>
        <label>Path mapping <span className="muted small">(only if Plex sees your files at different paths than Plexodus)</span>
          <input value={pathMap ?? data?.pathMap ?? ""} onChange={(e) => setPathMap(e.target.value)} placeholder="/data/media=/mnt/gdrive" />
        </label>
        {sections && (
          <div className="plex-sections">
            {sections.map((x) => (
              <div key={x.title} className="plex-sec">
                <div><b>{x.title}</b> <span className="chip">{x.type === "movie" ? "Movies" : "TV"}</span></div>
                {x.locations.map((l) => (
                  <div key={l.plex} className={`small ${l.exists ? "ok" : "err"}`}>
                    {l.exists ? "✓" : "✗ not found:"} {l.local}
                  </div>
                ))}
              </div>
            ))}
            {noneFound ? (
              <div className="err">None of these folders are visible here. Add a path mapping so Plex paths point at this machine's mount.</div>
            ) : missing > 0 && (
              <div className="muted small">{missing === 1 ? "1 folder isn't" : `${missing} folders aren't`} visible here. You can still import; items in {missing === 1 ? "it" : "them"} won't play until the folder is back.</div>
            )}
          </div>
        )}
        {error && <div className="err">{error}</div>}
        {s && (s.running || (s.finished && !s.finished.startsWith("0001"))) && (
          <div className={s.running ? "scan-live" : "muted small"}>
            {s.running && <div className="spinner sm" />}
            {s.phase}{s.section ? ` · ${s.section}` : ""}: {s.items.toLocaleString()} items, {s.files.toLocaleString()} files,{" "}
            {s.watched.toLocaleString()} watch records, {s.markers.toLocaleString()} markers
            {s.error && <span className="err-inline"> · {s.error}</span>}
          </div>
        )}
        <div className="form-actions">
          <button className="btn glass" onClick={test} disabled={busy || running}>{busy ? "Checking…" : "Save & check connection"}</button>
          <button className="btn primary" onClick={start} disabled={running || !sections || noneFound}>Import</button>
        </div>
      </div>
    </section>
  );
}

const secs = (ms: number) =>
  ms < 1000 ? "under a second" : ms < 60_000 ? `${Math.round(ms / 1000)} s` : `${Math.round(ms / 60_000)} min`;

const setTime = (t?: string) => (t && !t.startsWith("0001") ? t : undefined);

function PlexSync() {
  const { data, setData } = useApi<PlexT>("/api/plex");
  const [error, setError] = useState<string>();
  // lastRun as it was when "Sync now" was pressed; null when not waiting.
  const [since, setSince] = useState<{ lastRun: string; at: number } | null>(null);
  const [, rerender] = useState(0);
  const sync = data?.sync;
  const busy = since !== null || !!sync?.running;

  // Poll while a sync is queued or running; otherwise just refresh the "x min ago" text.
  useEffect(() => {
    const t = setInterval(() => {
      if (!busy) return rerender((n) => n + 1);
      api.get<PlexT>("/api/plex").then((d) => {
        setData(d);
        const finished = !d.sync.running && (!since || (d.sync.lastRun ?? "") !== since.lastRun || Date.now() - since.at > 60_000);
        if (finished) {
          setSince(null);
          api.invalidate();
        }
      });
    }, busy ? 1000 : 30_000);
    return () => clearInterval(t);
  }, [busy, since, setData]);

  if (!data || !data.tokenSet || !data.url) return null;

  const run = async () => {
    setError(undefined);
    try {
      const r = await api.post<{ sync: PlexT["sync"]; queued?: boolean }>("/api/plex/sync");
      setData({ ...data, sync: r.sync });
      // When one is already running, the poll follows it; no need to wait for another.
      if (r.queued !== false) setSince({ lastRun: sync?.lastRun ?? "", at: Date.now() });
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const toggle = async (on: boolean) => setData(await api.put<PlexT>("/api/plex", { syncEnabled: on }));
  const every = async (m: number) => setData(await api.put<PlexT>("/api/plex", { syncIntervalMinutes: m }));
  const ex = sync?.extras;
  const cols = setTime(ex?.collectionsAt);
  const last = setTime(sync?.lastRun);
  const ok = setTime(sync?.lastOk);

  return (
    <section className="settings-section">
      <h2>Watch status from Plex</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Anything you watch in a Plex app shows up here as watched, with its resume point and on Up Next.
          Each check only asks Plex what was played since the last one, so it is quick and light. It only reads from Plex, and never replaces progress you made more recently in Plexodus.
        </p>
        <label className="check">
          <input type="checkbox" checked={!!sync?.enabled} onChange={(e) => toggle(e.target.checked)} />
          <span><b>Keep in sync automatically</b></span>
        </label>
        {sync?.enabled && (
          <div className="form-row">
          <label>Check Plex every
            <select value={sync.intervalMinutes} onChange={(e) => every(Number(e.target.value))}>
              {[5, 10, 15, 30, 60].map((m) => (
                <option key={m} value={m}>{m === 60 ? "hour" : `${m} minutes`}</option>
              ))}
            </select>
          </label>
          </div>
        )}
        <div className={busy ? "scan-live" : "muted small"}>
          {busy && <div className="spinner sm" />}
          {busy ? "Syncing from Plex…" : last ? (
            <>
              Last sync {ago(last)}, took {secs(sync!.tookMs)}: {sync!.checked.toLocaleString()} recently played {sync!.checked === 1 ? "item" : "items"} checked,{" "}
              {sync!.updated.toLocaleString()} updated
              {sync!.error && <span className="err-inline"> · failed: {sync!.error}{ok ? ` (last good sync ${ago(ok)})` : ""}</span>}
            </>
          ) : sync?.enabled ? "First sync runs within a minute of the server starting." : "Not synced yet."}
        </div>
        <div className="muted small">
          {ex?.running && ex.phase ? (
            <>Copying {ex.phase} from Plex in the background…</>
          ) : (
            <>
              Intro and credits markers are copied hourly and collections every 6 hours
              {cols ? `; collections last copied ${ago(cols)}${ex?.collectionsTookSeconds ? `, took ${secs(ex.collectionsTookSeconds * 1000)}` : ""}` : ""}.
            </>
          )}
          {ex?.error && <span className="err-inline"> · last attempt failed: {ex.error} (retrying within the hour)</span>}
        </div>
        {ex?.watchlist && <PlexWatchlistLine wl={ex.watchlist} />}
        <PlexFriends sync={sync} onToggle={async (on) => setData(await api.put<PlexT>("/api/plex", { friendsSync: on }))} />
        {error && <div className="err">{error}</div>}
        <div className="form-actions">
          <button className="btn glass" onClick={run} disabled={busy || data.status.running}>Sync from Plex now</button>
        </div>
      </div>
    </section>
  );
}

/** Friends who sign in with Plex: their own Plex history, copied into their accounts. */
function PlexFriends({ sync, onToggle }: { sync?: PlexT["sync"]; onToggle: (on: boolean) => void }) {
  if (!sync) return null;
  const friends = sync.friends ?? [];
  return (
    <>
      <label className="check">
        <input type="checkbox" checked={!!sync.friendsEnabled} onChange={(e) => onToggle(e.target.checked)} />
        <span>
          <b>Friends get their own Plex history</b>
          <span className="muted small" style={{ display: "block" }}>
            Anyone who signs in with Plex has what they've watched on your Plex server marked as watched in their own account here, and listed in their History.
            Once they've signed in with Plex since this was added, where they stopped part-way through and their Plex Watchlist come over too.
            Their plays never touch your account, and nothing is written to Plex. For those two extras this server keeps each friend's Plex sign-in; turning this off deletes them.
          </span>
        </span>
      </label>
      {sync.friendsEnabled && (
        <div className="muted small">
          {friends.length === 0 ? "Nobody has signed in with Plex yet." : (
            <ul style={{ margin: 0, paddingLeft: 18 }}>
              {friends.map((f) => (
                <li key={f.name}>
                  <b>{f.name}</b>: {f.syncedAt ? (
                    <>
                      {f.plays.toLocaleString()} {f.plays === 1 ? "play" : "plays"} copied, checked {ago(f.syncedAt)}
                      {f.full
                        ? <>; resume points{f.watchlist && !f.watchlist.error ? ` and Plex Watchlist (${f.watchlist.copied.toLocaleString()} of ${f.watchlist.onPlex.toLocaleString()} in your library)` : ""} too</>
                        : <>; watched status and history only until they next sign in with Plex</>}
                    </>
                  ) : "first copy runs with the next check"}
                  {f.error && <span className="err-inline"> · {f.error}</span>}
                  {f.watchlist?.error && <span className="err-inline"> · Plex Watchlist: {f.watchlist.error}</span>}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </>
  );
}

/** What the copy of the Plex Watchlist last did, with the titles still to arrive. */
function PlexWatchlistLine({ wl }: { wl: NonNullable<PlexT["sync"]["extras"]["watchlist"]> }) {
  const missing = Math.max(0, wl.onPlex - wl.copied);
  const waiting = wl.waiting ?? [];
  return (
    <div className="muted small">
      {wl.error && !wl.onPlex ? (
        <span className="err-inline">Your Plex Watchlist couldn't be copied: {wl.error}</span>
      ) : (
        <>
          Your Plex Watchlist is copied to your watchlist here every 15 minutes: {wl.copied.toLocaleString()} of{" "}
          {wl.onPlex.toLocaleString()} {wl.onPlex === 1 ? "title" : "titles"} found in your library
          {missing > 0 && `; ${missing.toLocaleString()} ${missing === 1 ? "isn't" : "aren't"} in your library yet and will be added when ${missing === 1 ? "it arrives" : "they arrive"}`}.
          {" "}Titles you've already watched are left off, and a title leaves your watchlist once you've watched it.
          {wl.error && <span className="err-inline"> · last attempt failed: {wl.error}</span>}
          {waiting.length > 0 && (
            <details style={{ marginTop: 4 }}>
              <summary>Not in your library yet</summary>
              {waiting.join(" · ")}
              {missing > waiting.length && ` · and ${(missing - waiting.length).toLocaleString()} more`}
            </details>
          )}
        </>
      )}
    </div>
  );
}

function PlexSignInSettings() {
  const { data, setData } = useApi<PlexT>("/api/plex");
  const [addr, setAddr] = useState<string>();
  const [error, setError] = useState<string>();
  if (!data || !data.tokenSet || !data.url || !data.signIn) return null;
  const si = data.signIn;
  const put = async (body: Record<string, unknown>) => {
    setError(undefined);
    try {
      setData(await api.put<PlexT>("/api/plex", body));
      // The server updates Plex in the background; show the result shortly after.
      setTimeout(() => api.get<PlexT>("/api/plex").then(setData, () => {}), 3000);
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const address = si.publicUrl || si.seenUrl;
  const st = si.status;
  return (
    <section className="settings-section">
      <h2>Sign in with Plex</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Anyone your Plex server is shared with can sign in with their Plex account, with no password to hand out.
          They get their own account and see the libraries you share with them in Plex. If you stop sharing with them in Plex,
          they lose access here within the hour.
        </p>
        <label className="check">
          <input type="checkbox" checked={si.enabled} onChange={(e) => put({ signInEnabled: e.target.checked })} />
          <span><b>Allow Sign in with Plex</b></span>
        </label>
        <label className="check">
          <input type="checkbox" checked={si.publish} disabled={!si.enabled} onChange={(e) => put({ publish: e.target.checked })} />
          <span>
            <b>Let the Plexodus app find this server</b>
            <span className="muted small"> Adds this server's address to your Plex server's "Custom server access URLs", which Plex shares with
              your friends. The app then finds this server after they sign in with Plex, so nobody types an address.</span>
          </span>
        </label>
        <label>Public address of this server
          <input value={addr ?? si.publicUrl} placeholder={si.seenUrl || window.location.origin}
            onChange={(e) => setAddr(e.target.value)} />
        </label>
        <div className="muted small">
          {!si.publicUrl && si.seenUrl && <>Using {si.seenUrl}, the address you opened Plexodus at. </>}
          {si.enabled && si.publish && (st?.error
            ? <span className="err-inline">Couldn't update Plex: {st.error}</span>
            : si.published ? <>Published to Plex as {si.published}.</>
            : address ? "Publishing to Plex…" : "Set the address your friends use to reach this server.")}
        </div>
        {error && <div className="err">{error}</div>}
        <div className="form-actions">
          <button className="btn glass" disabled={addr === undefined || addr === si.publicUrl}
            onClick={() => put({ publicUrl: addr ?? "" }).then(() => setAddr(undefined))}>Save address</button>
        </div>
      </div>
    </section>
  );
}

type ShareTargetT = { id: string; name: string; plexUser: string; addedAt: number };

/** Link someone's Plex account so Share can put titles on their Plex Watchlist. */
function ShareToPlex() {
  const { data, setData } = useApi<{ targets: ShareTargetT[] }>("/api/share/targets");
  const [name, setName] = useState("");
  const [pin, setPin] = useState<{ id: number; code: string }>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    if (!pin) return;
    let stop = false;
    const started = Date.now();
    const poll = async () => {
      while (!stop && Date.now() - started < 15 * 60 * 1000) {
        await new Promise((r) => setTimeout(r, 2500));
        if (stop) return;
        try {
          const r = await api.get<{ done: boolean }>(`/api/share/link/${pin.id}`);
          if (r.done) {
            setPin(undefined);
            setName("");
            setData(await api.get("/api/share/targets"));
            return;
          }
        } catch (e) {
          setError((e as Error).message);
          setPin(undefined);
          return;
        }
      }
      if (!stop) setPin(undefined);
    };
    poll();
    return () => { stop = true; };
  }, [pin, setData]);
  if (!data) return null;
  const link = async () => {
    setError(undefined);
    try {
      setPin(await api.post<{ id: number; code: string }>("/api/share/link", { name: name.trim() }));
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const remove = async (t: ShareTargetT) => {
    if (!confirm(`Stop sharing to ${t.name}'s Plex watchlist?`)) return;
    setData(await api.del(`/api/share/targets/${t.id}`));
  };
  return (
    <section className="settings-section">
      <h2>Share to Plex</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Link someone's Plex account once, and a Share button appears in the player (press Down while watching) and on every film and show.
          It puts the film, or the whole show, on their Plex Watchlist, which they see in every Plex app. They don't need Plexodus.
        </p>
        {data.targets.map((t) => (
          <div key={t.id} className="row" style={{ display: "flex", alignItems: "center", gap: 12 }}>
            <span style={{ flex: 1 }}><b>{t.name}</b> <span className="muted small">Plex account {t.plexUser}</span></span>
            <button className="btn glass sm" onClick={() => remove(t)}><Trash size={16} /> Remove</button>
          </div>
        ))}
        {pin ? (
          <div>
            <p style={{ margin: "4px 0" }}>
              On a phone or computer signed in to <b>their</b> Plex account, go to{" "}
              <a href="https://plex.tv/link" target="_blank" rel="noreferrer">plex.tv/link</a> and enter:
            </p>
            <div style={{ fontSize: 32, fontWeight: 700, letterSpacing: 6, margin: "6px 0" }}>{pin.code}</div>
            <div className="muted small"><span className="spinner sm" /> Waiting for Plex… this page updates by itself.</div>
          </div>
        ) : (
          <>
            <label>Their name, as the button shows it
              <input value={name} placeholder="Dad" onChange={(e) => setName(e.target.value)} />
            </label>
            <div className="form-actions">
              <button className="btn glass" onClick={link}><Plus size={16} /> Link a Plex account</button>
            </div>
          </>
        )}
        {error && <div className="err">{error}</div>}
      </div>
    </section>
  );
}

type SettingsT = {
  tmdbKeySet: boolean; tmdbKeyMasked: string; tmdbKeyFromEnv: boolean; apiKey: string;
  anthropicKeySet: boolean; anthropicKeyMasked: string; anthropicKeyFromEnv: boolean; askModel: string;
  detectMarkers: boolean;
  onlineSubtitles?: boolean;
  upNextMinMinutes?: number;
  autoUpdate?: AutoUpdateT;
};

type AutoUpdateT = {
  enabled: boolean; fromEnv: boolean; version: string; installed: boolean; pending?: boolean;
  last?: { state: string; message?: string; checkedAt?: number; updatedAt?: number; version?: string };
};

function Updates() {
  const { data, setData, reload } = useApi<SettingsT>("/api/settings");
  const [busy, setBusy] = useState(false);
  const u = data?.autoUpdate;
  // While an "Update now" is pending, check back until the updater has run
  // (the server restarts in between, so a failed fetch is expected).
  useEffect(() => {
    if (!u?.pending && !busy) return;
    const t = setInterval(reload, 4000);
    return () => clearInterval(t);
  }, [u?.pending, busy, reload]);
  useEffect(() => {
    if (busy && u && !u.pending) setBusy(false);
  }, [busy, u]);
  if (!u) return null;
  const put = async (body: object) => setData(await api.put<SettingsT>("/api/settings", body));
  const updateNow = async () => {
    if (!confirm("Install the latest version now? Plexodus restarts, so anyone watching will see their player pause for a few seconds.")) return;
    setBusy(true);
    await put({ updateNow: true });
  };
  return (
    <section className="settings-section">
      <h2>Updates</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Running version <b>{u.version}</b>.
          {u.installed
            ? " Plexodus checks for a new release every 2 minutes and installs it straight away. Anyone watching sees a short pause, and their player carries on from the same spot."
            : " This server was installed without the automatic updater. Run the install command once more on the server to add it:"}
        </p>
        {!u.installed && <pre className="code">curl -fsSL https://github.com/sfxhewitt/plexodus/releases/download/latest/install.sh | sudo bash</pre>}
        {u.installed && (
          <>
            <label className="check">
              <input type="checkbox" checked={u.enabled} disabled={u.fromEnv}
                onChange={(e) => put({ autoUpdate: e.target.checked })} />
              <span><b>Update automatically</b>{u.fromEnv && <span className="muted"> (turned off by PLEXODUS_AUTO_UPDATE in the server's settings file)</span>}</span>
            </label>
            {u.last && (
              <p className="muted small" style={{ margin: 0 }}>
                {u.last.message} Last checked {ago(u.last.checkedAt)}
                {u.last.updatedAt ? `, last updated ${ago(u.last.updatedAt)}` : ""}.
              </p>
            )}
            <div className="form-actions">
              <button className="btn glass" disabled={busy || u.pending} onClick={updateNow}>
                {busy || u.pending ? "Updating…" : "Update now"}
              </button>
            </div>
          </>
        )}
      </div>
    </section>
  );
}

function AskSettings() {
  const { data, setData } = useApi<SettingsT>("/api/settings");
  const [key, setKey] = useState("");
  const [msg, setMsg] = useState<string>();
  const save = async (k: string) => {
    setData(await api.put<SettingsT>("/api/settings", { anthropicKey: k }));
    setKey("");
    setMsg(k ? "Saved. Try typing a request in the search box and pressing Enter." : "Key removed. Search falls back to basic mode.");
  };
  const stored = data?.anthropicKeySet && !data.anthropicKeyFromEnv;
  return (
    <section className="settings-section">
      <h2>Plain-English search</h2>
      <form className="card form" onSubmit={(e: FormEvent) => (e.preventDefault(), save(key))}>
        <label>Anthropic API key
          <input value={key} onChange={(e) => setKey(e.target.value)} autoComplete="off"
            placeholder={data?.anthropicKeySet ? `${data.anthropicKeyMasked}${data.anthropicKeyFromEnv ? " (from environment)" : ""}` : "sk-ant-…"} />
        </label>
        <p className="muted small">
          Type a request like “90s heist films under two hours I haven’t seen” or “something like Severance” in search and press Enter.
          With a key, Claude ({data?.askModel || "claude"}) turns it into a library search and suggests titles; repeated searches are cached.
          Without one, a built-in parser handles decades, lengths, genres and “haven’t seen”. Keys come from console.anthropic.com → API keys.
        </p>
        {msg && <div className="ok">{msg}</div>}
        <div className="form-actions">
          {stored && <button type="button" className="btn glass" onClick={() => save("")}>Remove key</button>}
          <button className="btn primary" disabled={!key.trim()}>Save key</button>
        </div>
      </form>
    </section>
  );
}

function TmdbKey() {
  const { data, setData } = useApi<SettingsT>("/api/settings");
  const [key, setKey] = useState("");
  const [msg, setMsg] = useState<string>();
  const save = async (e: FormEvent) => {
    e.preventDefault();
    const s = await api.put<SettingsT>("/api/settings", { tmdbKey: key });
    setData(s);
    setKey("");
    setMsg("Saved. Matching runs in the background.");
  };
  return (
      <section className="settings-section">
        <h2>Metadata</h2>
        <form className="card form" onSubmit={save}>
          <label>TMDB API key
            <input value={key} onChange={(e) => setKey(e.target.value)}
              placeholder={data?.tmdbKeySet ? `${data.tmdbKeyMasked}${data.tmdbKeyFromEnv ? " (from environment)" : ""}` : "Paste your v3 API key or v4 read token"} />
          </label>
          <p className="muted small">Posters, backdrops, descriptions and episode titles come from TMDB. You can get a free key at themoviedb.org → Settings → API.</p>
          {msg && <div className="ok">{msg}</div>}
          <div className="form-actions"><button className="btn primary" disabled={!key}>Save key</button></div>
        </form>
      </section>
  );
}

/** Up Next threshold and the recap/intro/credits finder. */
function PlaybackSettings() {
  const { data, setData } = useApi<SettingsT>("/api/settings");
  return (
    <>
      <section className="settings-section">
        <h2>Up Next</h2>
        <div className="card form">
          <label htmlFor="upnext-min">Show a film or episode in Up Next after watching</label>
          <select id="upnext-min" value={data?.upNextMinMinutes ?? 10}
            onChange={async (e) => setData(await api.put<SettingsT>("/api/settings", { upNextMinMinutes: Number(e.target.value) }))}>
            {[0, 2, 5, 10, 15, 20, 30].map((m) => (
              <option key={m} value={m}>{m === 0 ? "Any amount" : `${m} minutes`}</option>
            ))}
          </select>
          <p className="muted small">
            Titles only played for a moment stay off Up Next until you get this far in (or half way, for anything shorter). Applies to everyone, including progress synced from Plex.
          </p>
        </div>
      </section>
      <section className="settings-section">
        <h2>Skip buttons</h2>
        <div className="card form">
          <p className="muted small" style={{ margin: 0 }}>
            Intro and credits markers come from Plex where it has them. Plexodus also finds recaps, and intros or credits Plex didn't mark,
            when an episode starts playing: first from chapter names, then by comparing its sound with the episodes around it.
            This reads the previous two episodes once (usually already cached if you watched them) and gets the next episode ready while you finish this one.
            Nothing is read during library scans.
          </p>
          <label className="check">
            <input type="checkbox" checked={data?.detectMarkers ?? true}
              onChange={async (e) => setData(await api.put<SettingsT>("/api/settings", { detectMarkers: e.target.checked }))} />
            <span><b>Find recaps, intros and credits on first play</b></span>
          </label>
        </div>
      </section>
      <section className="settings-section">
        <h2>Subtitles</h2>
        <div className="card form">
          <p className="muted small" style={{ margin: 0 }}>
            When a film or episode has no English subtitles of its own, Plexodus looks for some on OpenSubtitles the first time it is played
            and picks the ones timed for that copy: by the file's fingerprint where it can, otherwise by frame rate, running time and release name.
            They appear in the player as <b>Downloaded</b>, with <b>Try another</b> if they are out of time, and are kept on the server, not beside your media.
            Up to 200 downloads a day, with no account needed.
          </p>
          <label className="check">
            <input type="checkbox" checked={data?.onlineSubtitles ?? true}
              onChange={async (e) => setData(await api.put<SettingsT>("/api/settings", { onlineSubtitles: e.target.checked }))} />
            <span><b>Download missing subtitles</b></span>
          </label>
        </div>
      </section>
    </>
  );
}

function Integrations() {
  const { data, setData } = useApi<SettingsT>("/api/settings");
  const regen = async () => {
    if (!confirm("Generate a new API key? Anything using the old key will stop working.")) return;
    setData(await api.put<SettingsT>("/api/settings", { regenerateApiKey: true }));
  };
  const origin = window.location.origin;
  return (
      <section className="settings-section">
        <h2>Integrations</h2>
        <div className="card form">
          <label>API key</label>
          <div className="path-row">
            <input readOnly value={data?.apiKey || ""} onFocus={(e) => e.target.select()} />
            <button className="btn glass sm" onClick={regen}>Regenerate</button>
          </div>
          <p className="muted small">
            Libraries are rescanned automatically every 15 minutes. Scripts or tools can also ask for an immediate scan of a single folder:
          </p>
          <pre className="code">curl -X POST "{origin}/api/scan?apikey={data?.apiKey || "KEY"}&path=/mnt/media/Movies/Some%20Movie%20(2024)"</pre>
        </div>
      </section>
  );
}

function LibraryPicker({ all, libs, onChange }: { all: boolean; libs: number[]; onChange: (all: boolean, libs: number[]) => void }) {
  const { data: libraries } = useApi<Library[]>("/api/libraries");
  const toggle = (id: number) => onChange(false, libs.includes(id) ? libs.filter((x) => x !== id) : [...libs, id]);
  return (
    <div className="lib-picker">
      <button type="button" className={`pick ${all ? "on" : ""}`} onClick={() => onChange(!all, libs)}>All libraries, including future ones</button>
      {libraries?.map((l) => (
        <button type="button" key={l.id} className={`pick ${!all && libs.includes(l.id) ? "on" : ""}`} disabled={all} onClick={() => toggle(l.id)}>
          {l.name}
        </button>
      ))}
    </div>
  );
}

function AccessModal({ u, onClose, onSaved }: { u: AdminUser; onClose: () => void; onSaved: () => void }) {
  const [all, setAll] = useState(u.allLibraries);
  const [libs, setLibs] = useState(u.libraries);
  const [followPlex, setFollowPlex] = useState(u.followPlex);
  const [error, setError] = useState<string>();
  const save = async () => {
    setError(undefined);
    try {
      await api.put(`/api/users/${u.id}/access`, { allLibraries: all, libraries: libs, followPlex });
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  return (
    <div className="modal-back" onClick={onClose}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>Libraries {u.username} can see</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Close"><X /></button>
        </div>
        {u.plexUsername && (
          <div className="lib-picker">
            <button type="button" className={`pick ${followPlex ? "on" : ""}`} onClick={() => setFollowPlex(true)}>Same as their Plex share</button>
            <button type="button" className={`pick ${!followPlex ? "on" : ""}`} onClick={() => setFollowPlex(false)}>Choose in Plexodus</button>
          </div>
        )}
        {u.plexUsername && (
          <p className="muted small" style={{ margin: "8px 0" }}>
            {followPlex
              ? `${u.plexUsername} sees the libraries you share with them in Plex, checked every hour.`
              : "Your choice below sticks, whatever you share in Plex. Removing them from Plex sharing altogether still signs them out."}
          </p>
        )}
        {!followPlex && <LibraryPicker all={all} libs={libs} onChange={(a, l) => { setAll(a); setLibs(l); }} />}
        {error && <div className="err">{error}</div>}
        <div className="modal-foot"><button className="btn primary" onClick={save} disabled={!followPlex && !all && libs.length === 0}>Save</button></div>
      </div>
    </div>
  );
}

function Invites() {
  const { data: invites, reload } = useApi<Invite[]>("/api/invites");
  const { data: libraries } = useApi<Library[]>("/api/libraries");
  const [all, setAll] = useState(false);
  const [libs, setLibs] = useState<number[]>([]);
  const [note, setNote] = useState("");
  const [days, setDays] = useState(7);
  const [anyone, setAnyone] = useState(false);
  const [made, setMade] = useState<{ url: string; code?: string; codeError?: string }>();
  const [error, setError] = useState<string>();
  const create = async () => {
    setError(undefined);
    try {
      const r = await api.post<{ url: string; code?: string; codeError?: string }>("/api/invites",
        { allLibraries: all, libraries: libs, note, days, maxUses: anyone ? 0 : 1 });
      setMade(r);
      setNote("");
      reload();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const revoke = async (t: string) => {
    await api.del(`/api/invites/${t}`);
    reload();
  };
  const names = (inv: Invite) => inv.allLibraries ? "All libraries" : inv.libraries.map((id) => libraries?.find((l) => l.id === id)?.name).filter(Boolean).join(", ");
  return (
    <section className="settings-section">
      <h2>Share libraries</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Invite a friend: they type the invite code into the Plexodus app (no server address needed) or open the link. They choose their own
          username and password, see only the libraries you pick, and get their own watch history and profiles.
        </p>
        <LibraryPicker all={all} libs={libs} onChange={(a, l) => { setAll(a); setLibs(l); }} />
        <div className="lib-picker">
          {[1, 7, 30, 365].map((d) => (
            <button key={d} type="button" className={`pick ${days === d ? "on" : ""}`} onClick={() => setDays(d)}>
              {d === 1 ? "1 day" : d === 365 ? "1 year" : `${d} days`}
            </button>
          ))}
          <button type="button" className={`pick ${!anyone ? "on" : ""}`} onClick={() => setAnyone(false)}>One person</button>
          <button type="button" className={`pick ${anyone ? "on" : ""}`} onClick={() => setAnyone(true)}
            title="Anyone with the code can make an account until it expires or you revoke it, e.g. for an app store reviewer">Anyone with the code</button>
        </div>
        <div className="path-row">
          <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Who is it for? (optional note)" />
          <button className="btn primary" onClick={create} disabled={!all && libs.length === 0}>Create invite</button>
        </div>
        {error && <div className="err">{error}</div>}
        {made && (
          <>
            {made.code && !made.codeError && (
              <div className="invite-code">
                <span className="muted small">Invite code</span>
                <b>{made.code}</b>
                <button className="btn glass sm" onClick={() => navigator.clipboard?.writeText(made.code!)}><Copy size={16} /> Copy</button>
              </div>
            )}
            {made.codeError && <div className="muted small">{made.codeError}</div>}
            <div className="path-row">
              <input readOnly value={made.url} onFocus={(e) => e.target.select()} />
              <button className="btn glass sm" onClick={() => navigator.clipboard?.writeText(made.url)}><Copy size={16} /> Copy link</button>
            </div>
          </>
        )}
        {invites && invites.length > 0 && (
          <div className="invite-list">
            {invites.map((inv) => (
              <div key={inv.token} className="invite-row">
                <div>
                  <div className="t">
                    {inv.code && <span className="chip">{inv.code}</span>} {inv.note || "Invite"} <span className="muted small">· {names(inv)}</span>
                  </div>
                  <div className="muted small">
                    {inv.usedBy ? `Accepted by ${inv.usedBy}` : `Expires ${new Date(inv.expiresAt * 1000).toLocaleDateString()}`}
                    {inv.maxUses === 0 && ` · anyone with the code · used ${inv.uses} ${inv.uses === 1 ? "time" : "times"}`}
                  </div>
                </div>
                {!inv.usedBy && <button className="btn glass sm" onClick={() => revoke(inv.token)}>Revoke</button>}
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}

function Users() {
  const { user } = useUser();
  const { data: users, reload } = useApi<AdminUser[]>("/api/users");
  const { data: libraries } = useApi<Library[]>("/api/libraries");
  const [name, setName] = useState("");
  const [pass, setPass] = useState("");
  const [admin, setAdmin] = useState(false);
  const [error, setError] = useState<string>();
  const [editing, setEditing] = useState<AdminUser>();
  const add = async (e: FormEvent) => {
    e.preventDefault();
    setError(undefined);
    try {
      const u = await api.post<User>("/api/users", { username: name, password: pass, isAdmin: admin });
      setName("");
      setPass("");
      setAdmin(false);
      reload();
      // Pick what a new friend can see straight away.
      if (!u.isAdmin) setEditing({ ...u, followPlex: false });
    } catch (err) {
      setError((err as Error).message);
    }
  };
  const del = async (u: User) => {
    if (!confirm(`Delete ${u.username}? Their watch history is removed too.`)) return;
    await api.del(`/api/users/${u.id}`);
    reload();
  };
  const reset = async (u: User) => {
    const p = prompt(`New password for ${u.username}`);
    if (p) await api.put(`/api/users/${u.id}/password`, { password: p }).catch((e) => alert(e.message));
  };
  const access = (u: AdminUser) => {
    let s: string;
    if (u.isAdmin || u.allLibraries) s = "All libraries";
    else if (!u.libraries.length) s = "No libraries";
    else s = u.libraries.map((id) => libraries?.find((l) => l.id === id)?.name).filter(Boolean).join(", ");
    if (u.plexUsername && !u.isAdmin) s += u.followPlex ? " · from Plex sharing" : " · chosen in Plexodus";
    return s;
  };
  return (
    <section className="settings-section">
      <h2>Users</h2>
      <div className="card">
        {users?.map((u) => (
          <div key={u.id} className="user-row">
            <span className="avatar static"><span>{u.username[0].toUpperCase()}</span></span>
            <div className="user-main">
              <span className="t">
                {u.username} {u.isAdmin && <span className="chip">admin</span>}{" "}
                {u.plexUsername && <span className="chip" title={`Plex account: ${u.plexUsername}`}>Plex</span>}
              </span>
              <span className="muted small">{access(u)}</span>
            </div>
            <span className="spacer" />
            {!u.isAdmin && <button className="btn glass sm" onClick={() => setEditing(u)}>Libraries</button>}
            <button className="btn glass sm" onClick={() => reset(u)}>Reset password</button>
            {u.id !== user?.id && <button className="icon-btn glass" onClick={() => del(u)}><Trash size={18} /></button>}
          </div>
        ))}
        <form className="user-add" onSubmit={add}>
          <input placeholder="Username" value={name} onChange={(e) => setName(e.target.value)} />
          <input placeholder="Password" type="password" value={pass} onChange={(e) => setPass(e.target.value)} />
          <label className="check inline"><input type="checkbox" checked={admin} onChange={(e) => setAdmin(e.target.checked)} /> Admin</label>
          <button className="btn primary sm" disabled={!name || !pass}><Plus size={16} /> Add user</button>
        </form>
        {error && <div className="err">{error}</div>}
      </div>
      {editing && <AccessModal u={editing} onClose={() => setEditing(undefined)} onSaved={() => { setEditing(undefined); reload(); }} />}
    </section>
  );
}

const fmtSync = (ms: number) => (!ms ? "In sync" : `Sound ${Math.abs(ms)} ms ${ms > 0 ? "later" : "earlier"}`);

/**
 * This phone or tablet's lip sync offset (Bluetooth headphones and speakers
 * add delay no file knows about). Kept in the app, added to every file's fix.
 */
function DeviceLipSync() {
  const read = () => {
    try {
      return native?.audioDelay?.() || 0;
    } catch {
      return 0;
    }
  };
  const [ms, setMs] = useState(read);
  useEffect(() => {
    const on = () => setMs(read());
    window.addEventListener("plexodus:audio-delay", on);
    return () => window.removeEventListener("plexodus:audio-delay", on);
  }, []);
  const change = (v: number) => {
    const next = Math.max(-5000, Math.min(5000, v));
    native?.setAudioDelay?.(next);
    setMs(next);
  };
  return (
    <section className="settings-section" data-testid="device-lipsync">
      <h2>Lip sync on this device</h2>
      <div className="card form">
        <p className="muted small">
          If voices are early or late on everything you play here (Bluetooth headphones and speakers often add delay),
          set it once for this device. Calibrate plays a beep with a flash: tap the buttons until they land together, then Done.
          Fix with another phone shows a test and a QR code: film this screen with a second phone and the delay is set for you.
          For one bad file, tap Audio sync in the player instead.
        </p>
        <div className="lipsync-row">
          <strong>{fmtSync(ms)}</strong>
          <span className="spacer" />
          <button className="btn glass sm" onClick={() => change(ms - 20)}>Sound earlier</button>
          <button className="btn glass sm" onClick={() => change(ms + 20)}>Sound later</button>
          <button className="btn glass sm" disabled={!ms} onClick={() => change(0)}>Reset</button>
          {native?.calibrateAudio && <button className={`btn ${phoneLipSync() ? "glass" : "primary"} sm`} onClick={() => native?.calibrateAudio?.()}>Calibrate</button>}
          {phoneLipSync() && <button className="btn primary sm" onClick={() => native?.calibrateWithPhone?.()}>Fix with another phone</button>}
        </div>
      </div>
    </section>
  );
}

type Cat = { key: string; label: string; hint: string; icon: ReactNode; body: ReactNode };

/** True on phone-width screens, where Settings is a list you tap into. */
function useNarrow() {
  const q = "(max-width: 860px)";
  const [narrow, setNarrow] = useState(() => window.matchMedia(q).matches);
  useEffect(() => {
    const m = window.matchMedia(q);
    const on = () => setNarrow(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return narrow;
}

/**
 * Settings by category. On a computer or tablet the categories sit down the
 * left with the chosen one beside them; on a phone they are a list, and
 * tapping one opens it with a way back.
 */
export default function Settings() {
  const { user } = useUser();
  const { section } = useParams();
  const narrow = useNarrow();
  const cats: Cat[] = [
    ...(deviceLipSync() ? [{ key: "device", label: "This device", hint: "Lip sync for this phone or tablet", icon: <Phone size={20} />, body: <DeviceLipSync /> }] : []),
    ...(user?.isAdmin ? [
      { key: "libraries", label: "Libraries", hint: "Folders and scans", icon: <Grid size={20} />, body: <Libraries /> },
      {
        key: "plex", label: "Plex", hint: "Import, sync and sharing", icon: <LinkIcon size={20} />,
        body: <><PlexImport /><PlexSync /><PlexSignInSettings /><ShareToPlex /></>,
      },
    ] : []),
    ...(user && !user.kids ? [{ key: "trakt", label: "Trakt", hint: "Send what you watch to trakt.tv", icon: <Refresh size={20} />, body: <TraktSettings /> }] : []),
    ...(user && !user.kids ? [{ key: "claude", label: "Claude access", hint: "Let Claude manage your watchlist", icon: <LinkIcon size={20} />, body: <ClaudeAccess /> }] : []),
    ...(user?.isAdmin ? [
      { key: "playback", label: "Playback", hint: "Up Next and skip buttons", icon: <Play size={20} />, body: <PlaybackSettings /> },
      { key: "metadata", label: "Metadata and search", hint: "TMDB and plain-English search", icon: <Search size={20} />, body: <><TmdbKey /><AskSettings /></> },
      { key: "people", label: "People", hint: "Invites, users and access", icon: <UsersIcon size={20} />, body: <><Invites /><Users /></> },
      { key: "server", label: "Server", hint: "Updates and the API key", icon: <Server size={20} />, body: <><Updates /><Integrations /></> },
    ] : []),
  ];
  const picked = cats.find((c) => c.key === section);
  // A phone shows the list first; wider screens open the first category.
  const cat = picked || (narrow && cats.length > 1 ? undefined : cats[0]);
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [cat?.key]);

  if (cats.length <= 1) {
    return (
      <div className="settings page">
        <h1>Settings</h1>
        {cat ? cat.body : <p className="muted">There is nothing to set up here. The server's settings are for its admin.</p>}
      </div>
    );
  }
  const list = (
    <nav className="settings-nav" aria-label="Settings categories">
      {cats.map((c) => (
        <NavLink key={c.key} to={`/settings/${c.key}`} replace={!narrow} className={c.key === cat?.key ? "on" : ""}
          aria-current={c.key === cat?.key ? "page" : undefined}>
          <span className="ic">{c.icon}</span>
          <span className="tx"><b>{c.label}</b><span className="muted small">{c.hint}</span></span>
          <ChevronRight size={18} className="chev" />
        </NavLink>
      ))}
    </nav>
  );
  return (
    <div className={`settings page ${narrow ? "narrow" : "wide"}`}>
      {narrow && cat ? (
        <Link to="/settings" className="settings-back"><ChevronLeft size={18} /> Settings</Link>
      ) : (
        <h1>Settings</h1>
      )}
      <div className="settings-layout">
        {(!narrow || !cat) && list}
        {cat && (
          <div className="settings-pane" key={cat.key} data-section={cat.key}>
            <h2 className="settings-title">{cat.label}</h2>
            {cat.body}
          </div>
        )}
      </div>
    </div>
  );
}
