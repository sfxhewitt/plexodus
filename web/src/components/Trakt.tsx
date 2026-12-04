import { FormEvent, useState } from "react";
import { TRAKT_NEW_APP, TRAKT_REDIRECT, traktSummary, useTrakt } from "../trakt";

/** Settings → Trakt: link this profile's Trakt account and see how the sync is doing. */
export default function TraktSettings() {
  const t = useTrakt();
  const { info } = t;
  const [id, setId] = useState("");
  const [secret, setSecret] = useState("");
  const [saving, setSaving] = useState(false);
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
            <div className="form-actions"><button className="btn primary" onClick={t.link}>Link Trakt account</button></div>
          )}
          {link && !acct && (
            <div className="trakt-code" data-testid="trakt-code">
              {link.error ? (
                <p className="err">Not linked: {link.error}.</p>
              ) : (
                <>
                  <p style={{ margin: 0 }}>
                    Open <a href={link.url} target="_blank" rel="noreferrer"><b>{link.url.replace(/^https?:\/\//, "")}</b></a>, sign in to Trakt and enter this code:
                  </p>
                  <div className="trakt-code-box">{link.userCode}</div>
                  <div className="scan-live"><div className="spinner sm" />Waiting for the code to be entered…</div>
                </>
              )}
              <div className="form-actions">
                {link.error && <button className="btn primary" onClick={t.link}>Get a new code</button>}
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
      {info.canSetUp && (!info.configured || info.appSource === "settings") && (
        <section className="settings-section">
          <h2>Trakt API app</h2>
          <form className="card form" onSubmit={save}>
            {info.configured ? (
              <p className="muted small" style={{ margin: 0 }}>This server has its Trakt API app. Enter a new Client ID and Secret only to replace it.</p>
            ) : (
              <ol className="muted small" style={{ margin: 0, paddingLeft: "1.2rem" }}>
                <li>Open <a href={TRAKT_NEW_APP} target="_blank" rel="noreferrer">trakt.tv/oauth/applications/new</a> and sign in.</li>
                <li>Name: <b>Plexodus</b>. Redirect uri: <code>{TRAKT_REDIRECT}</code>. Leave the rest and press Save app.</li>
                <li>Copy the Client ID and Client Secret it shows into the boxes below. This is done once for the whole server.</li>
              </ol>
            )}
            <label>Client ID
              <input value={id} onChange={(e) => setId(e.target.value)} autoComplete="off" spellCheck={false} />
            </label>
            <label>Client Secret
              <input value={secret} onChange={(e) => setSecret(e.target.value)} type="password" autoComplete="off" />
            </label>
            <div className="form-actions"><button className="btn primary" disabled={!id.trim() || !secret.trim() || saving}>{saving ? "Checking with Trakt…" : "Save"}</button></div>
          </form>
        </section>
      )}
    </>
  );
}
