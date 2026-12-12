import { Card } from "../api";
import { Upcoming, isOut, upcomingKey, upcomingLabel } from "../upcoming";
import { TvCard, TvRow } from "./components";
import { useToast } from "./hooks";

/** A tile for a title you don't have: TMDB's poster, not playable. */
const asCard = (u: Upcoming): Card => ({
  id: -(u.tmdbId * 2 + (u.kind === "show" ? 1 : 0)), kind: u.kind, title: u.title, year: u.year, poster: u.poster,
} as Card);

/**
 * A row of titles that aren't in the library: greyed, each with its date.
 * OK puts one on the Watchlist (or takes it off); it becomes the ordinary,
 * playable title when it arrives.
 */
export function UpcomingRow({ id, title, items, toggle, autoFocus }: {
  id: string; title: string; items: Upcoming[];
  toggle: (u: Upcoming) => Promise<{ message: string }>;
  autoFocus?: boolean;
}) {
  const toast = useToast();
  if (!items.length) return null;
  return (
    <TvRow id={id} title={title}>
      {items.map((u, i) => (
        <TvCard key={upcomingKey(u)} c={asCard(u)} shape="poster" missing menu={false} className={`upcoming${u.wanted ? " wanted" : ""}`}
          label={isOut(u) ? "Not in library" : upcomingLabel(u)}
          sub={u.wanted ? "✓ On your Watchlist" : "OK to add to Watchlist"}
          autoFocus={autoFocus && i === 0} isDefault={i === 0}
          onSelect={() => toggle(u).then((r) => toast(r.message))} />
      ))}
    </TvRow>
  );
}
