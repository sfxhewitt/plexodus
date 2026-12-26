// Home and the library tabs recover when the server is slow or fails,
// instead of spinning forever.
import { expect, test } from "./fixtures";
import { focused, waitForFocus } from "./focus";

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test.afterEach(({ unhandled }) => {
  expect(unhandled, "API calls the mock doesn't answer (add them to e2e/mock.ts)").toEqual([]);
});

test("home that fails to load offers Try again, and the library tabs come back by themselves", async ({ page, openTv }) => {
  // Fail until the test says otherwise (dev-mode React runs effects twice).
  let failing = true;
  await page.route("**/api/home", (route) =>
    failing ? route.fulfill({ status: 500, contentType: "application/json", body: '{"error":"database is busy"}' }) : route.fallback());
  await page.route("**/api/libraries", (route) =>
    failing ? route.fulfill({ status: 500, contentType: "application/json", body: '{"error":"database is busy"}' }) : route.fallback());

  await openTv("/");
  await expect(page.getByText("Home didn't load")).toBeVisible();
  await expect(page.getByText("The server is busy right now. Try again in a moment.")).toBeVisible();
  expect((await focused(page)).text).toContain("Try again");
  await expect(page.locator(".tv-tab-btn")).toHaveCount(5); // search, Home, Watchlist, History, Collections only, for now

  failing = false;
  await page.keyboard.press("Enter");
  await waitForFocus(page, "hero-play");
  // The tab bar retries the library list on its own.
  await expect(page.locator(".tv-tab-btn")).not.toHaveCount(5, { timeout: 15_000 });
});

test("a page opened while the server restarts waits for it and loads, with no error", async ({ page, openTv }) => {
  // The first tries can't connect at all, as when the server is restarting to install an update.
  let refused = 3;
  await page.route("**/api/wrapped*", (route) => (refused-- > 0 ? route.abort("connectionrefused") : route.fallback()));

  await openTv("/wrapped?extras=1");
  await expect(page.locator('[data-fk="wr-next"]')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText("Can't reach your Plexodus server")).toHaveCount(0);
  expect(refused).toBeLessThan(1);
});
