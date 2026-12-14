// What someone with a remote actually does, screen by screen, with screenshots.
import { expect, test } from "./fixtures";
import { auditFocus, expectClean, focused, press, snap, waitForFocus, walk } from "./focus";
import { ids, MOVIES_LIB } from "./mock";

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test.afterEach(({ unhandled }) => {
  expect(unhandled, "API calls the mock doesn't answer (add them to e2e/mock.ts)").toEqual([]);
});

test("home: hero, rows, tab bar and back again", async ({ page, openTv }, info) => {
  await openTv("/");
  let f = await waitForFocus(page, "hero-play");
  await snap(page, info, "01 home hero");

  // Down into the rows (Up Next first), through every row, and back up to the hero.
  const cw = await press(page, "down");
  expect(cw.fk, "Down from the hero reaches Up Next").toBe(`c${ids.movie + 3}`);
  await snap(page, info, "02 first row");
  const down = await walk(page, "down");
  expect(down.length, "Down should visit all five rows").toBe(5);
  await snap(page, info, "03 last row");
  const up = await walk(page, "up");
  expect(up.at(-2)!.fk, "Up from the rows returns to the hero").toBe(f.fk);
  expect(up.at(-1)!.fk, "...and then the Home tab").toBe("nav-home");
  expect((await press(page, "down")).fk, "Down from the tab bar goes back into the hero").toBe(f.fk);

  // Along a row and back.
  await press(page, "down");
  await press(page, "down");
  f = await press(page, "down"); // Recently Added Movies
  const along = await walk(page, "right");
  expect(along.at(-1)!.fk, "Right should reach See all at the end of the row, and stop there").toBe("more-Recently Added Movies");
  await snap(page, info, "04 end of row");
  const left = await walk(page, "left");
  expect(left.at(-1)!.fk, "Left stops at the start of the row").toBe(f.fk);

  // Up to the top: hero, then the tab bar on Home.
  const top = await walk(page, "up");
  expect(top.at(-2)!.fk).toBe("hero-play");
  expect(top.at(-1)!.fk, "Up from the hero lands on the Home tab").toBe("nav-home");
  await snap(page, info, "05 tab bar");
  expect((await press(page, "up")).fk, "Up in the tab bar stays put").toBe("nav-home");
  expect((await press(page, "left")).fk).toBe("nav-search");
  expect((await press(page, "left")).fk, "Left at the start of the tab bar stays put").toBe("nav-search");
  await press(page, "right");
  const tabs = await walk(page, "right");
  expect(tabs.at(-1)!.fk, "Right ends on the settings avatar").toBe("nav-settings");
  const back = await press(page, "down");
  expect(back.fk, "Down leaves the tab bar back into the page").toBe("hero-play");
});

test("show page: Down leaves the hero into the seasons", async ({ page, openTv }, info) => {
  await openTv(`/item/${ids.show}`);
  await waitForFocus(page, "play");
  await snap(page, info, "01 show");
  const f = await press(page, "down");
  expect(f.fk, "DPAD_DOWN from the hero buttons must reach the Seasons row").toBe(`c${ids.season}`);
  await snap(page, info, "02 seasons row");
  expect((await press(page, "up")).fk, "Up returns to the button you left").toBe("play");

  // Into a season: tabs, then episodes.
  await press(page, "down");
  await page.keyboard.press("Enter");
  await waitForFocus(page, "play");
  await snap(page, info, "03 season");
  // The buttons wrap onto two lines at this size, so Down may stop on "Go to show" first.
  let g = await press(page, "down");
  if (g.fk === "show") g = await press(page, "down");
  expect(g.fk, "Down from the hero lands on this season's tab").toBe(`s${ids.season}`);
  g = await press(page, "down");
  expect(g.fk, "then on the episode to watch next").toBe(`c${ids.episode}`);
  await walk(page, "right");
  await snap(page, info, "04 last episode");

  // Back returns to the show page with the season card focused.
  await page.keyboard.press("Escape");
  await waitForFocus(page, `c${ids.season}`);
});

test("episode page: Down leaves the hero into the other episodes", async ({ page, openTv }, info) => {
  await openTv(`/item/${ids.episode}`);
  await waitForFocus(page, "play");
  const down = await walk(page, "down");
  expect(down.at(-1)!.fk, "Down from the buttons reaches the episode itself in the row").toBe(`c${ids.episode}`);
  await snap(page, info, "01 episodes row");
});

test("movie page: buttons in a line, nothing below", async ({ page, openTv }, info) => {
  await openTv(`/item/${ids.movie}`);
  await waitForFocus(page, "play");
  await snap(page, info, "01 movie");
  const along = await walk(page, "right");
  expect(along.map((x) => x.fk)).toEqual(["play", "watched", "watchlist"]);
  expect((await press(page, "down")).fk, "nothing below the buttons: stay").toBe("watchlist");
  await press(page, "Enter");
  await expect(page.locator('[data-fk="watchlist"]')).toHaveText("On your Watchlist");
});

test("library: grid, filter bar and the filter panel", async ({ page, openTv }, info) => {
  await openTv(`/library/${MOVIES_LIB}`);
  await waitForFocus(page, /^c\d+$/);
  await snap(page, info, "01 library");
  const down = await walk(page, "down", 6);
  expect(down.length).toBeGreaterThan(4);
  await snap(page, info, "02 scrolled down");
  // Back from deep in the grid goes straight to the filters.
  expect((await press(page, "Escape")).fk, "Back from the grid jumps to Filters").toBe("filters");
  expect((await press(page, "down")).fk, "Down from the bar goes back into the grid").toMatch(/^c\d+$/);
  const up = await walk(page, "up");
  expect(up.at(-2)!.fk, "Up from the top row reaches the filter bar").toMatch(/^(filters|sort|q-|p-|clear)/);
  expect(up.at(-1)!.fk, "...and then this library's tab").toBe(`nav-lib${MOVIES_LIB}`);
  expect((await press(page, "down")).fk, "Down leaves the tab bar into the filter bar").toMatch(/^(filters|sort|q-|p-|clear)/);

  // The panel is a modal: categories on the left, choices with counts on the right.
  await page.locator('[data-fk="filters"]').focus();
  await page.keyboard.press("Enter");
  await waitForFocus(page, "cat-mood");
  await page.locator('[data-fk="cat-genre"]').focus();
  expect((await press(page, "right")).fk, "Right goes to the choices, on Any").toBe("o-genre-");
  const g = await press(page, "down");
  expect(g.fk).toMatch(/^o-genre-./);
  await page.keyboard.press("Enter");
  await expect(page.locator('.tv-fp-cat[data-fk="cat-genre"] .v')).toHaveText(g.fk.slice(8));
  await expect(page.locator(".tv-fp-total")).toHaveText(/\d+ titles?/);
  expect((await press(page, "left")).fk, "Left returns to its category").toBe("cat-genre");
  await snap(page, info, "03 filter panel");
  expect((await walk(page, "left")).length, "Left doesn't escape the modal").toBe(1);
  // Back closes it and returns to the Filters button, which counts what's on.
  await page.keyboard.press("Escape");
  await waitForFocus(page, "filters");
  await expect(page.locator('[data-fk="filters"]')).toHaveText("Filters · 1");
  await expect(page.locator('[data-fk="p-genre"]')).toBeVisible();
  // One OK on the chip removes it.
  await page.locator('[data-fk="p-genre"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.locator('[data-fk="p-genre"]')).toHaveCount(0);
  await expect(page.locator('[data-fk="filters"]')).toHaveText("Filters");
});

test("search: keyboard to results", async ({ page, openTv }, info) => {
  await openTv("/search");
  await waitForFocus(page, "k-a");
  for (const k of ["k-h", "k-a"]) {
    await page.locator(`[data-fk="${k}"]`).focus();
    await page.keyboard.press("Enter");
  }
  await expect(page.locator(".tv-row")).not.toHaveCount(0);
  await snap(page, info, "01 typed");
  // Presses a person could make: ones under 90 ms apart count as a held
  // arrow, which stops at the keyboard's edge (searchhold.spec.ts).
  const f = [];
  for (let i = 0; i < 12; i++) {
    await page.waitForTimeout(120);
    f.push(await press(page, "right"));
  }
  expect(f.some((x) => /^c\d+$/.test(x.fk)), "Right from the keyboard reaches the results").toBe(true);
  await snap(page, info, "02 results");
});

test("search: down moves between the result rows, not back to the keyboard", async ({ page, openTv }, info) => {
  // "e" matches films, a collection, shows and episodes in the mock library.
  await openTv("/search?q=e");
  await expect(page.locator(".tv-row")).toHaveCount(4);
  const rowOf = () => page.evaluate(() => document.activeElement?.closest<HTMLElement>("[data-group]")?.dataset.group || "");
  await page.locator('[data-fk="k-f"]').focus();
  await press(page, "right");
  expect(await rowOf(), "Right from the keyboard enters the first row").toBe("sr-movies");
  await press(page, "down");
  expect(await rowOf(), "Down from Movies goes to the next row").toBe("sr-collections");
  await press(page, "down");
  expect(await rowOf(), "Down goes on to Shows").toBe("sr-shows");
  await press(page, "down");
  expect(await rowOf(), "Down from Shows goes to Episodes").toBe("sr-eps");
  await snap(page, info, "01 episodes row");
  await press(page, "down");
  expect(await rowOf(), "Down from the last row stays put").toBe("sr-eps");
  await press(page, "up");
  expect(await rowOf()).toBe("sr-shows");
  await press(page, "left");
  expect(await rowOf(), "Left from a row's first card goes to the keyboard").toBe("kb");
  await press(page, "right");
  expect(await rowOf(), "Right comes back to the row you left").toBe("sr-shows");
  await press(page, "up");
  await press(page, "up");
  expect(await rowOf()).toBe("sr-movies");
  expect((await press(page, "up")).inNav, "Up from the top row goes to the top bar").toBe(true);
  // The keyboard keeps to itself too: Down from its last key doesn't wander into the results.
  await page.locator('[data-fk="k-ask"]').focus();
  expect((await press(page, "down")).fk).toBe("k-ask");
  await page.locator('[data-fk="input"]').focus();
  expect((await press(page, "up")).inNav, "Up from the search box goes to the top bar").toBe(true);
});

test("search: ask in plain English", async ({ page, openTv }, info) => {
  await openTv("/search");
  await waitForFocus(page, "k-a");
  await snap(page, info, "01 examples");
  // An example request from the hint, reached by moving right off the keyboard.
  await page.locator('[data-fk="ex-0"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".tv-ask-title")).toHaveText(/Results for 90s heist films/);
  await expect(page.locator(".tv-row")).toHaveCount(2);
  await expect(page).toHaveURL(/ask=1/);
  await snap(page, info, "02 answer");
  const f = await walk(page, "down", 4);
  expect(f.some((x) => /^c\d+$/.test(x.fk)), "Down from the example reaches the answer rows").toBe(true);

  // Typing again goes back to a title search.
  await page.locator('[data-fk="k-b"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".tv-ask-title")).toHaveCount(0);
});

test("search: a typed title shows at once and Enter goes to it, without asking in plain English", async ({ page, openTv }, info) => {
  let asks = 0;
  await openTv("/search");
  // A slow plain-English answer: titles must never wait on it.
  await page.route("**/api/ask*", async (route) => {
    asks++;
    await new Promise((r) => setTimeout(r, 1500));
    await route.fallback();
  });
  await waitForFocus(page, "k-a");
  // Four words, as a remote's own keyboard or voice search types them.
  await page.locator('[data-fk="input"]').fill("The Orchid Thief's Son");
  await expect(page.locator("#sr-movies, [data-group=sr-movies]").first()).toBeVisible();
  await page.locator('[data-fk="input"]').press("Enter");
  await expect.poll(() => page.evaluate(() => document.activeElement?.closest<HTMLElement>("[data-group]")?.dataset.group)).toBe("sr-movies");
  expect(asks, "Enter on a title that matches doesn't ask Claude").toBe(0);
  await expect(page).not.toHaveURL(/ask=1/);
  await snap(page, info, "01 title");

  // Asked on purpose: the matching titles stay on screen while the answer is on its way.
  await page.locator('[data-fk="k-ask"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.getByText("Finding titles that fit")).toBeVisible();
  await expect(page.locator("[data-group=sr-movies]").first()).toBeVisible();
  await snap(page, info, "02 asking");
  await expect(page.locator(".tv-ask-title")).toBeVisible();
  await expect(page.locator("[data-group=sr-movies]").first()).toBeVisible();

  // Text that matches no title and reads like a request is still asked on Enter.
  await page.locator('[data-fk="input"]').fill("funny shows I haven't started");
  await page.locator('[data-fk="input"]').press("Enter");
  await expect(page.locator(".tv-ask-title")).toHaveText(/funny shows/);
});

test("search: results stay up between letters", async ({ page, openTv }) => {
  await openTv("/search?q=ha");
  await expect(page.locator(".tv-row")).not.toHaveCount(0);
  // The next letter's answer is held back: the rows already showing must not blank.
  await page.route("**/api/search*", async (route) => {
    await new Promise((r) => setTimeout(r, 800));
    await route.fallback();
  });
  await page.locator('[data-fk="k-r"]').focus();
  await page.keyboard.press("Enter");
  await page.waitForTimeout(300);
  await expect(page.locator(".tv-row")).not.toHaveCount(0);
});

test("settings", async ({ page, openTv }, info) => {
  await openTv("/settings");
  // Categories down the left, starting on Account with its settings showing.
  await waitForFocus(page, "set-account");
  await expect(page.locator('[data-fk="profiles"]')).toBeVisible();
  await snap(page, info, "01 settings");
  expect((await press(page, "up")).inNav, "Up from the first category reaches the tab bar").toBe(true);
  expect((await press(page, "down")).fk, "and Down comes back").toBe("set-account");
  expect((await press(page, "right")).fk, "Right steps into the category").toBe("profiles");
  await page.keyboard.press("Escape");
  expect((await focused(page)).fk, "Back steps out to the categories").toBe("set-account");
  expect(new URL(page.url()).pathname, "without leaving Settings").toBe("/settings");

  // Down the list: each category shows as it takes focus.
  const tabs = page.locator(".tv-nav .tv-tab-btn");
  await expect(tabs.filter({ hasText: "TV Shows" })).toHaveCount(1);
  let f = await press(page, "down");
  expect(f.fk).toBe("set-libraries");
  await expect(page.locator('[data-fk="profiles"]')).toBeHidden();
  await expect(page.locator('[data-fk="lib-1-menu"]')).toBeVisible();
  const cats = await walk(page, "down");
  expect(cats.at(-1)!.fk, "Down stops on the last category").toBe("set-app");
  await expect(page.locator('[data-fk="reload"]')).toBeVisible();
  await snap(page, info, "03 this tv");
  await page.locator('[data-fk="set-screen"]').focus();
  await snap(page, info, "04 look and feel");
  await page.locator('[data-fk="set-libraries"]').focus();

  // Into the library choices: hide TV Shows from the menu.
  f = await press(page, "right");
  expect(f.fk, "Right lands on the first library").toBe("lib-1-menu");
  expect((await press(page, "left")).fk, "Left returns to the category").toBe("set-libraries");
  await press(page, "right");
  f = await press(page, "down");
  expect(f.fk).toBe("lib-2-menu");
  expect((await press(page, "right")).fk, "Right moves to the Home switch").toBe("lib-2-home");
  await press(page, "left");
  await press(page, "Enter");
  await expect(page.locator('[data-fk="lib-2-menu"]')).toHaveAttribute("aria-pressed", "false");
  await expect(tabs.filter({ hasText: "TV Shows" }), "hidden library leaves the tab bar").toHaveCount(0);
  expect(await focused(page).then((x) => x.fk), "focus stays on the switch").toBe("lib-2-menu");
  await snap(page, info, "02 library hidden");

  // And back again.
  await press(page, "Enter");
  await expect(tabs.filter({ hasText: "TV Shows" })).toHaveCount(1);
});

test("settings: playback settings on a TV box", async ({ page, openTv }, info) => {
  await page.addInitScript(() => {
    const w = window as unknown as Record<string, unknown>;
    let delay = 0, engine = "exo", fr = false;
    w.PlexodusNative = {
      isTv: () => true, version: () => "test", platform: () => "android", canEmbed: () => true,
      changeServer() {}, exit() {}, play() {},
      features: () => "recap,avsync,avsync-phone,engine,framerate-option,update",
      audioDelay: () => delay, setAudioDelay: (ms: number) => { delay = ms; },
      calibrateAudio() {}, calibrateWithPhone() {}, checkForUpdates() {},
      playerEngine: () => engine, setPlayerEngine: (e: string) => { engine = e; },
      matchFrameRate: () => fr, setMatchFrameRate: (v: boolean) => { fr = v; },
    };
  });
  await openTv("/settings/playback");
  await waitForFocus(page, "set-playback");
  expect((await press(page, "right")).fk).toBe("lipsync-phone");
  await snap(page, info, "01 playback");
  // Down through every setting; the last ones scroll into view.
  const down = await walk(page, "down");
  expect(down.at(-1)!.fk).toMatch(/^framerate-/);
  await page.locator('[data-fk="framerate-on"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".tv-lib-prefs").filter({ hasText: "Match frame rate" }).locator(".tv-pref-name .tv-muted")).toHaveText("On");
  await page.locator('[data-fk="engine-vlc"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.locator('[data-fk="engine-vlc"]')).toHaveClass(/\bon\b/);
  await snap(page, info, "02 playback scrolled");
  // Back up to the top shows the heading again.
  await walk(page, "up");
  await expect(page.locator('.tv-set-sec[data-section="playback"] .tv-section-title').first()).toBeInViewport({ ratio: 1 });
  await expect(page.locator(".tv-set-head")).toHaveText("Playback");
  expectClean(await auditFocus(page), info, "settings playback");
});

test("continue watching says how long is left", async ({ page, openTv }) => {
  await openTv("/");
  await waitForFocus(page, "hero-play");
  const card = page.locator(`[data-fk="c${ids.movie + 3}"] .tv-card-cap .s`).first();
  await expect(card).toHaveText("1h 0m left");
});
