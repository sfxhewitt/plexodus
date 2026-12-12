import { createContext, memo, ReactNode, useContext, useEffect, useRef, useState } from "react";
import { art, Card, episodeLabel } from "../api";
import { artReady } from "../artPreload";
import { Check, Play } from "../components/Icons";
import { ambientPrefs, closeTrailerFull, onTrailer, onTrailerFull, stopTrailer, trailerFull } from "./ambient";
import { CardMenuOptions, useCardMenu, useLongPress } from "./menu";
import { onPlayBusy } from "./play";
import { RTBadge } from "../rt";
import { focusables, focusEl } from "./focus";
import { TrailerVideo } from "./Trailer";

// ---------- shared backdrop ----------

export const BackdropCtx = createContext<(url?: string) => void>(() => {});
export const useBackdrop = (url: string | undefined, delay = 0) => {
  const set = useContext(BackdropCtx);
  useEffect(() => {
    if (!delay) return set(url);
    const t = setTimeout(() => set(url), delay);
    return () => clearTimeout(t);
  }, [url, set, delay]);
};

/** Leaves the full-screen trailer; Up goes on to the tab bar, as it would without a trailer. */
function exitFull(dir?: "up") {
  closeTrailerFull();
  if (dir !== "up") return;
  const tabs = focusables().filter((el) => el.closest(".tv-nav"));
  focusEl(tabs.find((el) => el.hasAttribute("data-default")) || tabs[0], true);
}

/** Full-screen backdrop that cross-fades between images, with a trailer over the art when a page asks for one. */
export function Backdrop({ url }: { url?: string }) {
  const [trailer, setTrailer] = useState<number>();
  useEffect(() => onTrailer(setTrailer), []);
  const [full, setFull] = useState(trailerFull);
  useEffect(() => onTrailerFull(setFull), []);
  // Starting playback, or the app going to the background, stops the trailer.
  useEffect(() => onPlayBusy((b) => b && stopTrailer()), []);
  useEffect(() => {
    const vis = () => document.hidden && stopTrailer();
    document.addEventListener("visibilitychange", vis);
    return () => document.removeEventListener("visibilitychange", vis);
  }, []);
  const [layers, setLayers] = useState<{ url: string; key: number; ready: boolean }[]>([]);
  const n = useRef(0);
  useEffect(() => {
    if (!url) {
      setLayers((l) => l.map((x) => ({ ...x, ready: false })));
      return;
    }
    const key = ++n.current;
    const img = new Image();
    img.onload = () => setLayers((l) => [...l.filter((x) => x.key !== key).slice(-1).map((x) => ({ ...x, ready: false })), { url, key, ready: true }]);
    img.src = url;
  }, [url]);
  return (
    <div className={`tv-backdrop ${full && trailer !== undefined ? "full" : ""}`} aria-hidden="true">
      {layers.map((l) => (
        <div key={l.key} className={`tv-backdrop-img ${l.ready ? "on" : ""}`} style={{ backgroundImage: `url(${l.url})` }} />
      ))}
      {trailer !== undefined && <TrailerVideo key={trailer} id={trailer} sound={ambientPrefs().trailerSound} onEnd={stopTrailer}
        full={full} onExitFull={exitFull} />}
      <div className="tv-backdrop-shade" />
      <div className="tv-grain" />
    </div>
  );
}

// ---------- images ----------

function hue(s: string) {
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) % 360;
  return h;
}

export function Art({ src, title, className }: { src?: string; title: string; className?: string }) {
  // A picture fetched ahead (artPreload) is shown at once: no placeholder, no fade.
  const first = (u?: string) => (!u ? "err" : artReady(u) ? "ok" : "loading");
  const [state, setState] = useState<"loading" | "ok" | "err">(() => first(src));
  // Reset when the image changes, during render: an effect would run after a
  // cached image's onLoad and hide it again.
  const [shownSrc, setShownSrc] = useState(src);
  if (shownSrc !== src) {
    setShownSrc(src);
    setState(first(src));
  }
  const now = artReady(src);
  return (
    <div className={`tv-art ${className || ""}`} style={{ "--h": hue(title) } as React.CSSProperties}>
      {state !== "ok" && <div className="tv-art-fallback"><span>{state === "err" ? title : ""}</span></div>}
      {src && state !== "err" && (
        <img src={src} alt="" loading={now ? "eager" : "lazy"} decoding={now ? "sync" : "async"} className={state === "ok" ? "in" : ""}
          onLoad={() => setState("ok")} onError={() => setState("err")} />
      )}
    </div>
  );
}

// ---------- cards ----------

export function cardSub(c: Card) {
  if (c.kind === "episode") return `${episodeLabel(c)}${c.title ? ` · ${c.title}` : ""}`;
  if (c.kind === "season") return `${c.leafCount || 0} episodes`;
  return c.year ? String(c.year) : "";
}

function Badge({ c }: { c: Card }) {
  if (c.kind === "show" || c.kind === "season") {
    const left = (c.leafCount || 0) - (c.viewedLeafCount || 0);
    if (c.leafCount && left === 0) return <span className="tv-badge done"><Check size={14} /></span>;
    if (left > 0 && c.viewedLeafCount) return <span className="tv-badge">{left}</span>;
    return null;
  }
  return c.watched ? <span className="tv-badge done"><Check size={14} /></span> : null;
}

function Progress({ c }: { c: Card }) {
  if (!c.position || !c.duration) return null;
  return <div className="tv-progress"><div style={{ width: `${Math.min(100, (c.position / c.duration) * 100)}%` }} /></div>;
}

export interface CardProps {
  c: Card;
  shape: "poster" | "land";
  onSelect: (c: Card) => void;
  onPlay?: (c: Card) => void;
  onFocusCard?: (c: Card) => void;
  title?: string;
  sub?: string;
  label?: string;
  autoFocus?: boolean;
  /** Where focus lands the first time you move into this card's row. */
  isDefault?: boolean;
  /** Hold OK (or Menu) for the action menu; false turns it off. */
  menu?: CardMenuOptions | false;
  /** Not in the library (an episode guide entry): greyed, not playable. */
  missing?: boolean;
  className?: string;
}

export const TvCard = memo(function TvCard({ c, shape, onSelect, onPlay, onFocusCard, title, sub, label, autoFocus, isDefault, menu, missing, className }: CardProps) {
  const openMenu = useCardMenu();
  const press = useLongPress(() => onSelect(c), menu === false || missing ? undefined : (el) => openMenu(c, menu || {}, el));
  const isEp = c.kind === "episode";
  const img = shape === "poster"
    ? art(c.poster || c.showPoster, "w342")
    : art(c.backdrop || c.showBackdrop, "w500");
  const t = title ?? (isEp && shape === "land" ? c.showTitle || c.title : c.title);
  const s = sub ?? c.note ?? (isEp && shape === "land" ? cardSub(c) : c.kind === "season" ? cardSub(c) : c.year ? String(c.year) : "");
  return (
    <button
      className={`tv-card ${shape}${missing ? " missing" : ""}${className ? ` ${className}` : ""}`}
      data-f
      data-fk={`c${c.id}`}
      data-autofocus={autoFocus ? "" : undefined}
      data-default={isDefault ? "" : undefined}
      onClick={() => onSelect(c)}
      onFocus={() => onFocusCard?.(c)}
      onKeyUp={press.onKeyUp}
      onBlur={press.onBlur}
      onContextMenu={press.onContextMenu}
      onKeyDown={(e) => {
        if (onPlay && (e.key === "MediaPlayPause" || e.key === "MediaPlay" || e.key === "p")) {
          e.preventDefault();
          onPlay(c);
          return;
        }
        press.onKeyDown?.(e);
      }}
    >
      <div className="tv-card-frame">
        <Art src={img} title={t} />
        {label && <span className="tv-card-label">{label}</span>}
        <Badge c={c} />
        <Progress c={c} />
        {shape === "poster" && !missing && <RTBadge c={c} />}
        {!missing && <span className="tv-card-play"><Play size={28} /></span>}
      </div>
      <div className="tv-card-cap">
        <div className="t">{t}</div>
        {s && <div className="s">{s}</div>}
      </div>
    </button>
  );
});

// ---------- rows ----------

export function TvRow({ id, title, children, extra }: { id: string; title?: ReactNode; children: ReactNode; extra?: ReactNode }) {
  return (
    <section className="tv-row" data-row data-group={id}>
      {title && <h2 className="tv-row-title">{title}</h2>}
      <div className="tv-track" data-hscroll>{children}</div>
      {extra}
    </section>
  );
}

// ---------- buttons ----------

export function TvButton({ children, primary, onClick, autoFocus, fk, className, icon }: {
  children?: ReactNode; primary?: boolean; onClick: () => void; autoFocus?: boolean; fk?: string; className?: string; icon?: ReactNode;
}) {
  return (
    <button className={`tv-btn ${primary ? "primary" : ""} ${icon && !children ? "icon" : ""} ${className || ""}`} data-f data-fk={fk}
      data-autofocus={autoFocus ? "" : undefined} onClick={onClick}>
      {icon}
      {children && <span>{children}</span>}
    </button>
  );
}

export function Spinner({ label }: { label?: string }) {
  return (
    <div className="tv-loading">
      <div className="tv-spinner" />
      {label && <div className="tv-loading-label">{label}</div>}
    </div>
  );
}
