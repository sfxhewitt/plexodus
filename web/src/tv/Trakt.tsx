import { useState } from "react";
import { traktSummary, useTrakt } from "../trakt";
import { TvButton } from "./components";

/** TV Settings → Trakt: link this profile's Trakt account with a code typed on a phone. */
export default function TraktChoices() {
  const t = useTrakt();
  const { info } = t;
  const [confirmUnlink, setConfirmUnlink] = useState(false);
  if (!info) return <p className="tv-muted tv-section-note">{t.error || "Loading…"}</p>;
  const acct = info.account;
  const link = info.link;
  return (
    <section className="tv-lib-prefs" data-testid="tv-trakt">
      <h2 className="tv-section-title">Your Trakt account</h2>
      <p className="tv-muted tv-section-note">
        Everything this profile has watched goes to its Trakt account, and new plays follow as you finish them.
        What you are watching shows on Trakt while it plays.
      </p>
      {!info.configured && (
        <p className="tv-muted tv-section-note">
          Trakt isn't set up on this server yet. {info.canSetUp ? "Open Settings in a browser on your phone or computer and choose Trakt." : "Its owner can do that in Settings."}
        </p>
      )}
      {link && !acct && !link.error && link.paste && (
        <p className="tv-muted tv-section-note" data-testid="tv-trakt-paste">
          Trakt needs you to sign in on its website for this one. Open Plexodus in a browser on your phone or computer, go to Settings, then Trakt, and link from there.
        </p>
      )}
      {link && !acct && !link.error && !link.paste && (
        <div className="tv-trakt-code" data-testid="tv-trakt-code">
          <p>On your phone or computer open <b>{link.url.replace(/^https?:\/\//, "")}</b>, sign in to Trakt and enter</p>
          <div className="tv-trakt-code-box">{link.userCode}</div>
          <p className="tv-muted">Waiting for the code to be entered…</p>
        </div>
      )}
      {link && !acct && link.error && <p className="tv-muted tv-section-note">Not linked: {link.error}.</p>}
      {acct && (
        <>
          <dl className="tv-facts">
            <dt>Linked to</dt><dd>{acct.username || "Trakt"}</dd>
            <dt>Sync</dt>
            <dd data-testid="tv-trakt-status">
              {acct.status.running ? "Syncing with Trakt…" : traktSummary(acct.status).join(" ")}
              {!acct.status.running && acct.status.error ? ` Last sync failed: ${acct.status.error}.` : ""}
            </dd>
            <dt>From Trakt</dt>
            <dd>{acct.pull ? "What Trakt says you watched elsewhere is marked watched here." : "Nothing is brought in from Trakt."}</dd>
          </dl>
        </>
      )}
      {t.error && <p className="tv-muted tv-note">{t.error}</p>}
      <div className="tv-settings-actions" data-row data-row-top>
        {info.configured && !acct && (!link || link.error) && <TvButton fk="trakt-link" onClick={() => t.link()}>{link?.error ? "Get a new code" : "Link Trakt account"}</TvButton>}
        {link && !acct && <TvButton fk="trakt-cancel" onClick={t.cancelLink}>Cancel</TvButton>}
        {acct && <TvButton fk="trakt-sync" onClick={t.syncNow}>Sync now</TvButton>}
        {acct && <TvButton fk="trakt-pull" onClick={() => t.setPull(!acct.pull)}>{acct.pull ? "Stop bringing in from Trakt" : "Bring in from Trakt"}</TvButton>}
        {acct && (
          <TvButton fk="trakt-unlink" onClick={() => (confirmUnlink ? (setConfirmUnlink(false), t.unlink()) : setConfirmUnlink(true))}>
            {confirmUnlink ? "Press again to unlink" : "Unlink"}
          </TvButton>
        )}
      </div>
    </section>
  );
}
