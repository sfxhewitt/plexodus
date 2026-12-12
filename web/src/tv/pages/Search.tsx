import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { AskResult, Card, Collection, looksLikeQuestion } from "../../api";
import { Search as SearchIcon, Sparkle } from "../../components/Icons";
import { useApi, useDebounced, useLiveApi } from "../../hooks";
import { TvCard, TvRow, useBackdrop } from "../components";
import { focusEl, focusKey } from "../focus";
import { usePageFocus, useToast } from "../hooks";
import { playItem } from "../play";
import { CollectionTile } from "../collectionTile";
import { UpcomingRow } from "../Upcoming";
import { useUpcomingSearch } from "../../upcoming";

type Results = { movies: Card[]; shows: Card[]; episodes: Card[]; collections?: Collection[] };
const KEYS = "abcdefghijklmnopqrstuvwxyz1234567890".split("");
const EXAMPLES = ["90s heist films under two hours I haven't seen", "Something like Severance", "Funny shows I haven't started", "Scary films from the 80s"];

export default function SearchPage() {
  const [params, setParams] = useSearchParams();
  const nav = useNavigate();
  const toast = useToast();
  const [q, setQ] = useState(() => params.get("q") || "");
  // The request being asked in plain English (Enter, the Ask key or an example).
  const [asked, setAsked] = useState(() => (params.get("ask") === "1" ? (params.get("q") || "").trim() : ""));
  // Enter was pressed on this text and its title matches aren't in yet.
  const [entered, setEntered] = useState("");
  // Just long enough to fold a burst of letters (a remote's own keyboard,
  // voice) into one look-up; a key pressed with the D-pad searches at once.
  const dq = useDebounced(q.trim(), 60);
  const asking = !!asked && asked === dq;
  // Titles are looked up on every letter, and always: a plain-English
  // request never holds them back. Films and shows first; episodes (far
  // more of them to look through) follow on their own.
  const { data: titles, fresh: titlesIn, error: titlesError } = useLiveApi<Results>(dq ? `/api/search?q=${encodeURIComponent(dq)}&part=titles` : null);
  const { data: eps, fresh: epsIn, error: epsError } = useLiveApi<Results>(dq && !asking ? `/api/search?q=${encodeURIComponent(dq)}&part=episodes` : null);
  const data = titles && { ...titles, episodes: eps?.episodes ?? [] };
  const { data: answer, error: askError } = useApi<AskResult>(asking ? `/api/ask?q=${encodeURIComponent(asked)}` : null);
  // Titles that aren't in the library yet come from TMDB, separately and last.
  const upcoming = useUpcomingSearch(q);
  const ask = (text: string) => {
    const t = text.trim();
    if (!t) return;
    setQ(t);
    setAsked(t);
    // The examples go away while Claude thinks; park focus on the Ask key.
    if (document.activeElement instanceof HTMLElement && document.activeElement.dataset.fk?.startsWith("ex-")) focusKey("k-ask");
  };

  // When an answer arrives, move to it (unless the viewer has started typing).
  useEffect(() => {
    if (!answer) return;
    const a = document.activeElement as HTMLElement | null;
    const fk = a?.dataset.fk || "";
    if (a && a.isConnected && (fk.startsWith("k-") && fk !== "k-ask")) return;
    // Already on a title that matched while Claude was thinking: stay there.
    if (a && a.isConnected && a.closest(".tv-search-results")) return;
    focusEl(document.querySelector<HTMLElement>(".tv-search-results [data-f]"));
  }, [answer]);
  useBackdrop(undefined);
  usePageFocus(true);

  // Keep the query in the URL so Back from a result comes back to it.
  useEffect(() => {
    const want = asking ? "1" : null;
    if ((params.get("q") || "") !== dq || params.get("ask") !== want) setParams(dq ? (asking ? { q: dq, ask: "1" } : { q: dq }) : {}, { replace: true, state: { focus: document.activeElement instanceof HTMLElement ? document.activeElement.dataset.fk : undefined } });
  }, [dq, asking]);

  // Enter: titles that match are what was wanted, so go to them. Only text
  // that matches no title and reads like a request is asked in plain English.
  useEffect(() => {
    if (!entered) return;
    if (entered !== q.trim()) return setEntered("");
    if (entered !== dq || (!titlesIn && !titlesError)) return;
    setEntered("");
    const first = document.querySelector<HTMLElement>(".tv-search-results .tv-row [data-f]");
    if (first) focusEl(first);
    else if (looksLikeQuestion(entered)) ask(entered);
  }, [entered, q, dq, titlesIn, titlesError]);

  const type = (k: string) => setQ((v) => (v + k).slice(0, 60));
  const results = data && dq ? data : undefined;
  const empty = !asking && results && titlesIn && (epsIn || epsError) && !results.movies.length && !results.shows.length && !results.episodes.length && !results.collections?.length;
  // Titles already listed above the answer aren't repeated in it.
  const listed = new Set(asking && results ? [...results.movies, ...results.shows].map((c) => c.id) : []);
  const picks = answer ? answer.picks.filter((c) => !listed.has(c.id)) : [];
  const matches = answer ? answer.matches.filter((c) => !listed.has(c.id)) : [];
  const titleRows = results && (
    <>
      {results.movies.length > 0 && (
        <TvRow id="sr-movies" title="Movies">
          {results.movies.map((c) => <TvCard key={c.id} c={c} shape="poster" onSelect={() => nav(`/item/${c.id}`)} onPlay={() => playItem(c.id).catch((e: Error) => toast(e.message))} />)}
        </TvRow>
      )}
      {results.collections && results.collections.length > 0 && (
        <TvRow id="sr-collections" title="Collections">
          {results.collections.map((c) => <CollectionTile key={c.id} c={c} onSelect={() => nav(`/collection/${c.id}`)} />)}
        </TvRow>
      )}
      {results.shows.length > 0 && (
        <TvRow id="sr-shows" title="Shows">
          {results.shows.map((c) => <TvCard key={c.id} c={c} shape="poster" onSelect={() => nav(`/item/${c.id}`)} />)}
        </TvRow>
      )}
    </>
  );

  return (
    <div className="tv-search">
      <div className="tv-kb" data-column data-group="kb" data-remember="true">
        <label className="tv-search-input">
          <SearchIcon size={26} />
          <input data-f data-fk="input" value={q} placeholder="Search or ask" enterKeyHint="search" onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Enter") return;
              e.preventDefault();
              setEntered(q.trim());
            }} />
        </label>
        <div className="tv-keys">
          {KEYS.map((k, i) => (
            <button key={k} data-f data-fk={`k-${k}`} data-autofocus={i === 0 ? "" : undefined} className="tv-key" onClick={() => type(k)}>{k}</button>
          ))}
          <button data-f data-fk="k-space" className="tv-key wide" onClick={() => type(" ")}>Space</button>
          <button data-f data-fk="k-del" className="tv-key wide" onClick={() => setQ((v) => v.slice(0, -1))}>Delete</button>
          <button data-f data-fk="k-clear" className="tv-key wide" onClick={() => (setQ(""), setAsked(""))}>Clear</button>
          <button data-f data-fk="k-ask" className={`tv-key ask ${q.trim() ? "" : "dim"}`} onClick={() => ask(q)}><Sparkle size={22} /> Ask in plain English</button>
        </div>
      </div>
      <div className="tv-search-results" data-column data-vscroll="reveal" data-margin="3rem">
        {!dq && (
          <div className="tv-search-hint">
            <h1 className="tv-h1">Search</h1>
            <p className="tv-muted">Type a title with the keys on the left, or select the box to use your remote's keyboard or voice search. You can also ask for what you're in the mood for:</p>
            <div className="tv-ask-examples" data-group="kb">
              {EXAMPLES.map((x, i) => (
                <button key={x} data-f data-fk={`ex-${i}`} className="tv-ask-example" onClick={() => ask(x)}><Sparkle size={20} /> {x}</button>
              ))}
            </div>
          </div>
        )}
        {/* Titles first, the moment they match; the plain-English answer follows below. */}
        {asking && titleRows}
        {asking && !answer && !askError && <div className="tv-search-hint"><p className="tv-ask-q"><Sparkle size={22} /> “{asked}”</p><p className="tv-muted">Finding titles that fit…</p></div>}
        {asking && askError && <div className="tv-search-hint"><p className="tv-muted">{askError}</p></div>}
        {asking && answer && (
          <>
            <div className="tv-search-hint">
              <p className="tv-ask-q"><Sparkle size={22} /> “{asked}”</p>
              <h1 className="tv-h1 tv-ask-title">{answer.summary}</h1>
              {answer.notice && <p className="tv-muted">{answer.notice}</p>}
              {!picks.length && !matches.length && !listed.size && <p className="tv-muted">Nothing in your library fits that. Try saying it another way.</p>}
            </div>
            {picks.length > 0 && (
              <TvRow id="ask-picks" title="Best fits">
                {picks.map((c) => <TvCard key={c.id} c={c} shape="poster" onSelect={() => nav(`/item/${c.id}`)} onPlay={c.kind === "movie" ? () => playItem(c.id).catch((e: Error) => toast(e.message)) : undefined} />)}
              </TvRow>
            )}
            {matches.length > 0 && (
              <TvRow id="ask-matches" title={picks.length ? "More that match" : "Matches"}>
                {matches.map((c) => <TvCard key={c.id} c={c} shape="poster" onSelect={() => nav(`/item/${c.id}`)} onPlay={c.kind === "movie" ? () => playItem(c.id).catch((e: Error) => toast(e.message)) : undefined} />)}
              </TvRow>
            )}
          </>
        )}
        {empty && <div className="tv-search-hint"><p className="tv-muted">Nothing in your library matches “{dq}”.</p></div>}
        {!asking && titleRows}
        {!asking && results && results.episodes.length > 0 && (
          <TvRow id="sr-eps" title="Episodes">
            {results.episodes.map((c) => <TvCard key={c.id} c={c} shape="land" onSelect={() => nav(`/item/${c.id}`)} onPlay={() => playItem(c.id).catch((e: Error) => toast(e.message))} />)}
          </TvRow>
        )}
        {dq && <UpcomingRow id="sr-upcoming" title="Not in your library yet" items={upcoming.items} toggle={upcoming.toggle} />}
      </div>
    </div>
  );
}
