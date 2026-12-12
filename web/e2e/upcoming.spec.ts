// Search also lists films and shows that aren't in the library yet (from
// TMDB), greyed and dated; they go on the Watchlist to wait for.
import { expect, test } from "./fixtures";
import { press, waitForFocus } from "./focus";

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test("phone: an unreleased film shows under the search, goes on the Watchlist and comes off", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/search?q=home&tv=0");
  const cards = page.getByTestId("upcoming-card");
  await expect(cards).toHaveCount(3);
  await expect(page.getByRole("heading", { name: "Not in your library yet" })).toBeVisible();
  await expect(cards.nth(0)).toContainText("Coming 5 Mar 2099");
  await expect(cards.nth(1)).toContainText("Coming soon");
  await expect(cards.nth(2)).toContainText("Not in library");

  const btn = cards.nth(0).getByRole("button");
  await expect(btn).toHaveText(/Watchlist/);
  await btn.click();
  await expect(btn).toHaveText(/On Watchlist/);
  await expect(page.locator(".upcoming-msg")).toContainText("ready to play when it arrives");
  await page.screenshot({ path: "test-results/upcoming-search-phone.png", fullPage: true });

  await page.goto("/watchlist?tv=0");
  await expect(page.getByRole("heading", { name: "Waiting to arrive" })).toBeVisible();
  await expect(page.locator(".watchlist-page .page-msg")).toHaveCount(0);
  const waiting = page.getByTestId("upcoming-card");
  await expect(waiting).toHaveCount(1);
  await page.screenshot({ path: "test-results/upcoming-watchlist-phone.png" });
  await waiting.getByRole("button").click();
  await page.goto("/watchlist?tv=0");
  await expect(page.locator(".watchlist-page .page-msg")).toContainText("Nothing on your Watchlist yet");
});

test("search results don't wait for the titles that aren't in the library", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  // TMDB never answers: the library's own matches still show.
  await page.route("**/api/search/upcoming*", () => {});
  await page.goto("/search?q=Low+Tide&tv=0");
  await expect(page.locator(".search .grid a").first()).toBeVisible();
});

test("tv: OK on an upcoming film adds it to the Watchlist, and the Watchlist tab shows it waiting", async ({ page, openTv }) => {
  await openTv("/search?q=home+sweet");
  const card = page.locator(".tv-card.upcoming");
  await expect(card).toHaveCount(1);
  await expect(card).toContainText("Coming 5 Mar 2099");
  await expect(card).toContainText("OK to add to Watchlist");
  // Nothing in the library matches: Enter in the box goes to the film.
  await page.locator(".tv-search-input input").focus();
  await page.keyboard.press("Enter");
  await waitForFocus(page, /^c-/);
  await press(page, "Enter");
  await expect(card).toContainText("On your Watchlist");
  await expect(page.locator(".tv-toast")).toContainText("ready to play when it arrives");
  await page.screenshot({ path: "test-results/upcoming-search-tv.png" });

  await openTv("/watchlist");
  await expect(page.locator(".tv-card.upcoming.wanted")).toHaveCount(1);
  await waitForFocus(page, /^c-/);
  await page.screenshot({ path: "test-results/upcoming-watchlist-tv.png" });
});
