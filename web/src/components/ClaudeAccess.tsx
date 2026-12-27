import { useRef, useState } from "react";
import { api } from "../api";
import { Copy } from "./Icons";
import { useApi } from "../hooks";

interface AccessKey {
  id: number;
  name: string;
  hint: string;
  created: number;
  lastUsed: number;
}

function when(ts: number) {
  if (!ts) return "never used";
  const s = Math.max(0, Date.now() / 1000 - ts);
  if (s < 120) return "used just now";
  if (s < 3600) return `used ${Math.floor(s / 60)} minutes ago`;
  if (s < 172800) return `used ${Math.floor(s / 3600)} hours ago`;
  return `used ${Math.floor(s / 86400)} days ago`;
}

/**
 * Claude access: a key the viewer gives to their assistant so it can look
 * titles up, see what they have watched and manage their watchlist, with no
 * signed-in device. The key is shown once, here, and can be switched off.
 */
export default function ClaudeAccess() {
  const { data, reload } = useApi<{ keys: AccessKey[] }>("/api/me/keys");
  const [made, setMade] = useState<string>();
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const box = useRef<HTMLInputElement>(null);

  const create = async () => {
    setError(undefined);
    setBusy(true);
    try {
      const r = await api.post<{ key: string }>("/api/me/keys", { name: "Claude" });
      setMade(r.key);
      setCopied(false);
      reload();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  // Most servers are plain http, where the browser's clipboard is switched
  // off, so fall back to selecting the box and copying the old way.
  const copy = async () => {
    if (!made) return;
    try {
      if (!navigator.clipboard) throw new Error("no clipboard");
      await navigator.clipboard.writeText(made);
    } catch {
      box.current?.focus();
      box.current?.select();
      try {
        document.execCommand("copy");
      } catch {
        return; // left selected, for a long-press Copy
      }
    }
    setCopied(true);
  };
  const off = async (k: AccessKey) => {
    if (!confirm("Switch this key off? Claude won't be able to reach your watchlist until you make a new one.")) return;
    await api.del(`/api/me/keys/${k.id}`);
    reload();
  };
  const keys = data?.keys || [];

  return (
    <section className="settings-section">
      <div className="card form">
        <p className="muted small" style={{ margin: 0 }}>
          Give Claude a key and it can add films and shows to your watchlist for you, from a list or a link you send it, without a TV or computer
          switched on. A key can search the library, see what you have watched and change your watchlist. It can't play or delete anything,
          change settings or see anyone else's profile.
        </p>
        {made ? (
          <>
            <label>Your new key</label>
            <div className="path-row">
              <input ref={box} readOnly value={made} onFocus={(e) => e.target.select()} aria-label="Access key" />
              <button className="btn glass sm" onClick={copy}><Copy size={16} /> {copied ? "Copied" : "Copy"}</button>
            </div>
            <p className="muted small" style={{ margin: 0 }}>
              Copy it now and paste it to Claude. It is shown only this once; if you lose it, switch it off below and make another.
            </p>
          </>
        ) : (
          <div><button className="btn primary" disabled={busy} onClick={create}>Make a key for Claude</button></div>
        )}
        {error && <div className="err">{error}</div>}
        {keys.length > 0 && (
          <div className="invite-list">
            {keys.map((k) => (
              <div key={k.id} className="invite-row">
                <div>
                  <div className="t">{k.name} <span className="chip">…{k.hint}</span></div>
                  <div className="muted small">Made {new Date(k.created * 1000).toLocaleDateString()} · {when(k.lastUsed)}</div>
                </div>
                <button className="btn glass sm" onClick={() => off(k)}>Switch off</button>
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
