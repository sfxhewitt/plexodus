import { FormEvent, useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { TRAKT_NEW_APP, TRAKT_REDIRECT, TraktSent, TraktSentList, traktSummary, useTrakt } from "../trakt";

/** Settings → Trakt: link this profile's Trakt account and see how the sync is doing. */
export default function TraktSettings() {
  const t = useTrakt();
  const { info } = t;
  const [id, setId] = useState("");
  const [secret, setSecret] = useState("");
  const [saving, setSaving] = useState(false);
  const [code, setCode] = useState("");
  const [confirmUnlink, setConfirmUnlink] = useState(false);
  if (!info) return t.error ? <div className="err">{t.error}</div> : null;

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    if (await t.saveApp(id, secret)) {
      setId("");
      setSecret("");
    }
    setSaving(false);
  };
  const acct = info.account;
  const link = info.link;

  return (
    <>
      <section className="settings-section" data-testid="trakt">
        <h2>Your Trakt account</h2>
        <div className="card form">
          <p className="muted small" style={{ margin: 0 }}>
            Everything this profile has watched goes to its Trakt account, each play with the date it happened, and new plays follow as you finish them.
            What you are watching shows on Trakt while it plays. Each profile links its own account.
          </p>
          {!info.configured && !info.canSetUp && (
            <p className="muted">Trakt isn't set up on this server yet. Its owner can do that in Settings.</p>
          )}
          {info.configured && !acct && !link && (
            <div className="form-actions"><button className="btn primary" onClick={() => t.link()}>Link Trakt account</button></div>
          )}
          {link && !acct && (
            <div className="trakt-code" data-testid="trakt-code">
              {link.error ? (
                <p className="err">Not linked: {link.error}.</p>
              ) : link.paste ? (
                <>
                  <p style={{ margin: 0 }}>
                    1. <a href={link.url} target="_blank" rel="noreferrer"><b>Sign in to Trakt</b></a> and allow Plexodus. 2. Trakt shows a code: copy it and paste it here.
                  </p>
                  <form className="path-row" onSubmit={async (e) => { e.preventDefault(); if (await t.finishLink(code)) setCode(""); }}>
                    <input value={code} onChange={(e) => setCode(e.target.value)} placeholder="Code from Trakt" autoComplete="off" spellCheck={false} aria-label="Code from Trakt" />
                    <button className="btn primary" disabled={!code.trim()}>Link</button>
                  </form>
                </>
              ) : (
                <>
                  <p style={{ margin: 0 }}>
                    Open <a href={link.url} target="_blank" rel="noreferrer"><b>{link.url.replace(/^https?:\/\//, "")}</b></a>, sign in to Trakt and enter this code:
                  </p>
                  <div className="trakt-code-box">{link.userCode}</div>
                  <div className="scan-live"><div className="spinner sm" />Waiting for the code to be entered…</div>
                  <button className="btn-link muted small" type="button" onClick={() => t.link(true)}>Code not accepted? Sign in with a link instead</button>
                </>
              )}
              <div className="form-actions">
                {link.error && <button className="btn primary" onClick={() => t.link()}>Get a new code</button>}
                <button className="btn glass" onClick={t.cancelLink}>Cancel</button>
              </div>
            </div>
          )}
          {acct && (
            <>
              <div><b>Linked to {acct.username || "Trakt"}</b></div>
              <div className={acct.status.running ? "scan-live" : "muted small"} data-testid="trakt-status">
                {acct.status.running && <div className="spinner sm" />}
                {acct.status.running ? "Syncing with Trakt…" : traktSummary(acct.status).map((l) => <div key={l}>{l}</div>)}
                {!acct.status.running && acct.status.error && <div className="err-inline">Last sync failed: {acct.status.error}</div>}
              </div>
              <label className="check">
                <input type="checkbox" checked={acct.pull} onChange={(e) => t.setPull(e.target.checked)} />
                <span><b>Also bring in what Trakt says I watched</b><br />
                  <span className="muted small">Films and episodes watched elsewhere and recorded on Trakt are marked watched here. A resume point made here more recently is kept.</span>
                </span>
              </label>
              <label className="check">
                <input type="checkbox" checked={acct.plexPlays} onChange={(e) => t.setPlexPlays(e.target.checked)} />
                <span><b>Send what is played in Plex apps too</b><br />
                  <span className="muted small">Turn this off if someone else watches on your Plex account: then only what this profile plays in Plexodus goes to Trakt.</span>
                </span>
              </label>
              <div className="form-actions">
                <button className="btn glass" onClick={t.syncNow} disabled={t.busy}>Sync now</button>
                <button className="btn glass" onClick={() => (confirmUnlink ? (setConfirmUnlink(false), t.unlink()) : setConfirmUnlink(true))}>
                  {confirmUnlink ? "Press again to unlink" : "Unlink"}
                </button>
              </div>
            </>
          )}
          {t.error && <div className="err">{t.error}</div>}
        </div>
      </section>
      {acct && <SentToTrakt />}
      {info.canSetUp && (!info.configured || info.appSource === "settings") && (
        <section className="settings-section">
          <h2>Trakt API app</h2>
          <form className="card form" onSubmit={save}>
            {info.configured ? (
              <p className="muted small" style={{ margin: 0 }}>This server has its Trakt API app. Enter a new Client ID only to replace it.</p>
            ) : (
              <ol className="muted small" style={{ margin: 0, paddingLeft: "1.2rem" }}>
                <li>Open <a href={TRAKT_NEW_APP} target="_blank" rel="noreferrer">developer.trakt.tv</a>, sign in and create an app.</li>
                <li>Name: <b>Plexodus</b>. Redirect uri: <code>{TRAKT_REDIRECT}</code>. A Development app is all you need.</li>
                <li>Copy its Client ID into the box below. This is done once for the whole server.</li>
              </ol>
            )}
            <label>Client ID
              <input value={id} onChange={(e) => setId(e.target.value)} autoComplete="off" spellCheck={false} />
            </label>
            <label>Client Secret <span className="muted small">(only if Trakt shows one; new apps have none)</span>
              <input value={secret} onChange={(e) => setSecret(e.target.value)} type="password" autoComplete="off" />
            </label>
            <div className="form-actions"><button className="btn primary" disabled={!id.trim() || saving}>{saving ? "Saving…" : "Save"}</button></div>
          </form>
        </section>
      )}
    </>
  );
}

const keyOf = (t: { kind: string; tmdb: number }) => `${t.kind}:${t.tmdb}`;

/** What went to Trakt, title by title, with a way to take someone else's viewing back off. */
function SentToTrakt() {
  const [list, setList] = useState<TraktSentList>();
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("");
  const [onlyPlex, setOnlyPlex] = useState(false);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    api.get<TraktSentList>("/api/trakt/sent").then(setList).catch((e) => setError((e as Error).message));
  }, []);
  const shown = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return (list?.sent ?? []).filter((t) => (!q || t.title.toLowerCase().includes(q)) && (!onlyPlex || t.inPlex === t.plays));
  }, [list, filter, onlyPlex]);
  if (!list) return error ? <div className="err">{error}</div> : null;

  const toggle = (t: TraktSent) => {
    const next = new Set(picked);
    if (!next.delete(keyOf(t))) next.add(keyOf(t));
    setPicked(next);
    setMsg(undefined);
  };
  const remove = async () => {
    const titles = list.sent.filter((t) => picked.has(keyOf(t))).map(({ kind, tmdb, title }) => ({ kind, tmdb, title }));
    setBusy(true);
    setError(undefined);
    try {
      const r = await api.post<TraktSentList>("/api/trakt/sent/remove", { titles });
      setList(r);
      setPicked(new Set());
      setMsg(`Removed ${titles.length} ${titles.length === 1 ? "title" : "titles"} (${(r.removed ?? 0).toLocaleString()} plays) from Trakt. They won't be sent again.`);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  };
  const allow = async (b: { kind: string; tmdb: number }) => setList(await api.post<TraktSentList>("/api/trakt/sent/allow", b));
  const where = (t: TraktSent) => (t.inPlex === 0 ? "in Plexodus" : t.inPlex === t.plays ? "in Plex" : `${t.inPlex} in Plex, ${t.plays - t.inPlex} in Plexodus`);

  return (
    <section className="settings-section" data-testid="trakt-sent">
      <h2>What went to Trakt</h2>
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Every film and show Plexodus sent to your Trakt, latest first. Tick anything you didn't watch yourself and remove it:
          all its plays come off Trakt and it is never sent again. Nothing changes in Plexodus.
        </p>
        <div className="path-row">
          <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Find a title" aria-label="Find a title" />
        </div>
        <label className="check">
          <input type="checkbox" checked={onlyPlex} onChange={(e) => setOnlyPlex(e.target.checked)} />
          <span>Only show what was played in Plex apps</span>
        </label>
        <div className="trakt-sent-list">
          {shown.map((t) => (
            <label key={keyOf(t)} className="trakt-sent-row">
              <input type="checkbox" checked={picked.has(keyOf(t))} onChange={() => toggle(t)} />
              <span className="tx">
                <b>{t.title}</b>{t.year ? <span className="muted"> ({t.year})</span> : null}
                <span className="muted small">
                  {t.kind === "movie" ? "Film" : `${t.plays} ${t.plays === 1 ? "episode play" : "episode plays"}`}, played {where(t)}, last {new Date(t.last * 1000).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })}
                </span>
              </span>
            </label>
          ))}
          {!shown.length && <div className="muted small">{list.sent.length ? "No titles match." : "Nothing has been sent yet."}</div>}
        </div>
        {msg && <div className="ok">{msg}</div>}
        {error && <div className="err">{error}</div>}
        <div className="form-actions">
          <button className="btn primary" disabled={!picked.size || busy} onClick={remove}>
            {busy ? "Removing…" : picked.size ? `Remove ${picked.size} from Trakt` : "Remove from Trakt"}
          </button>
        </div>
        {list.blocked.length > 0 && (
          <div data-testid="trakt-blocked">
            <div><b>Never sent to Trakt</b></div>
            {list.blocked.map((b) => (
              <div key={keyOf(b)} className="trakt-sent-row">
                <span className="tx"><b>{b.title || `${b.kind} ${b.tmdb}`}</b></span>
                <button className="btn glass sm" onClick={() => allow(b)}>Send again</button>
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
