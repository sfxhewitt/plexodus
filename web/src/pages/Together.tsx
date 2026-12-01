import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { together, togetherPlayPath } from "../together";

/**
 * /together/K7QM2XPA (the link someone shared) joins straight away and opens
 * the player at the spot everyone else is at; /together asks for the code.
 */
export default function Together() {
  const { code } = useParams();
  const nav = useNavigate();
  const [typed, setTyped] = useState("");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);

  const join = async (c: string) => {
    setBusy(true);
    setError(undefined);
    try {
      const s = await together.join(c);
      nav(togetherPlayPath(s), { replace: true });
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };

  useEffect(() => {
    if (code) join(code);
  }, [code]);

  return (
    <div className="page together-page">
      <h1>Watch together</h1>
      <p className="muted">Enter the code someone shared to watch with them, in step.</p>
      <form className="together-form" onSubmit={(e) => (e.preventDefault(), typed.trim() && join(typed))}>
        <input value={typed} onChange={(e) => setTyped(e.target.value)} placeholder="K7QM-2XPA"
          autoCapitalize="characters" autoComplete="off" spellCheck={false} aria-label="Watch-together code" />
        <button className="btn primary" disabled={busy || !typed.trim()}>Join</button>
      </form>
      {busy && <div className="spinner" />}
      {error && <div className="page-msg">{error}</div>}
    </div>
  );
}
