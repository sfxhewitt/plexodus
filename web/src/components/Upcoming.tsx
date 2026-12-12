import { useState } from "react";
import { art } from "../api";
import { Upcoming, isOut, upcomingKey, upcomingLabel } from "../upcoming";
import { Img } from "./Cards";
import { Check, Plus } from "./Icons";

/** A title that isn't in the library: greyed, with its date and a Watchlist button. */
export function UpcomingCard({ u, onToggle }: { u: Upcoming; onToggle: (u: Upcoming) => void }) {
  const label = upcomingLabel(u);
  return (
    <div className={`poster-card missing upcoming${u.wanted ? " wanted" : ""}`} title={u.overview || undefined} data-testid="upcoming-card">
      <div className="poster-frame">
        <Img src={art(u.poster, "w342")} alt={u.title} title={u.title} />
        <span className="upcoming-tag">{isOut(u) ? "Not in library" : label}</span>
      </div>
      <div className="poster-meta">
        <div className="t">{u.title}</div>
        <div className="s">{[u.year || "", u.kind === "show" ? "Show" : ""].filter(Boolean).join(" · ") || label}</div>
      </div>
      <button className={`btn sm upcoming-btn ${u.wanted ? "on" : "glass"}`} onClick={() => onToggle(u)} aria-pressed={u.wanted}>
        {u.wanted ? <Check size={14} /> : <Plus size={14} />} {u.wanted ? "On Watchlist" : "Watchlist"}
      </button>
    </div>
  );
}

/** A grid of them under a heading, with a line saying what happened after a tap. */
export function UpcomingSection({ title, hint, items, toggle }: {
  title: string; hint?: string; items: Upcoming[];
  toggle: (u: Upcoming) => Promise<{ message: string }>;
}) {
  const [msg, setMsg] = useState("");
  if (!items.length) return null;
  return (
    <section className="upcoming-section">
      <h2 className="section-title">{title}</h2>
      {hint && <p className="muted small upcoming-hint">{hint}</p>}
      <div className="grid">
        {items.map((u) => <UpcomingCard key={upcomingKey(u)} u={u} onToggle={(x) => toggle(x).then((r) => setMsg(r.message))} />)}
      </div>
      <div className="muted small upcoming-msg" role="status">{msg}</div>
    </section>
  );
}
