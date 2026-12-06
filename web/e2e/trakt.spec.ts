// Settings → Trakt: link the profile's Trakt account with a code, on the
// web and on the TV, and see how the sync is doing.
import { expect, test } from "./fixtures";

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test("web: link with a code, then status, the two-way switch and unlink", async ({ page }, info) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/settings/trakt?tv=0");
  const box = page.getByTestId("trakt");
  await box.getByRole("button", { name: "Link Trakt account" }).click();
  await expect(page.getByTestId("trakt-code")).toContainText("A1B2C3D4");
  await expect(box.getByRole("link", { name: "trakt.tv/activate" })).toHaveAttribute("href", "https://trakt.tv/activate");
  await page.screenshot({ path: info.outputPath("web-trakt-code.png") });
  // The code is entered on Trakt; the page notices by itself.
  await expect(box).toContainText("Linked to daniel", { timeout: 15_000 });
  await expect(page.getByTestId("trakt-status")).toContainText("2,554 plays from Plexodus are on Trakt, and 120 plays came from Trakt.");
  await expect(page.getByTestId("trakt-status")).toContainText("2 plays will be sent once their titles are matched.");
  await page.screenshot({ path: info.outputPath("web-trakt-linked.png") });
  const pull = box.getByRole("checkbox");
  await expect(pull).toBeChecked();
  await pull.click();
  await expect(pull).not.toBeChecked();
  await box.getByRole("button", { name: "Unlink" }).click();
  await box.getByRole("button", { name: "Press again to unlink" }).click();
  await expect(box.getByRole("button", { name: "Link Trakt account" })).toBeVisible();
});

test("web: when the code isn't accepted, sign in with a link and paste Trakt's code", async ({ page }, info) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/settings/trakt?tv=0");
  const box = page.getByTestId("trakt");
  await box.getByRole("button", { name: "Link Trakt account" }).click();
  await box.getByRole("button", { name: /Sign in with a link instead/ }).click();
  await expect(box.getByRole("link", { name: "Sign in to Trakt" })).toHaveAttribute("href", /^https:\/\/auth\.trakt\.tv\/oauth\/authorize/);
  await box.getByLabel("Code from Trakt").fill("nope");
  await box.getByRole("button", { name: "Link", exact: true }).click();
  await expect(box).toContainText("Trakt didn't accept that code");
  await page.screenshot({ path: info.outputPath("web-trakt-paste.png") });
  await box.getByLabel("Code from Trakt").fill("PASTED");
  await box.getByRole("button", { name: "Link", exact: true }).click();
  await expect(box).toContainText("Linked to daniel", { timeout: 15_000 });
});

test("TV: the code to type on a phone, then linked", async ({ page, openTv }, info) => {
  await openTv("/settings/trakt");
  const box = page.getByTestId("tv-trakt");
  await expect(box).toBeVisible();
  await page.locator('[data-fk="trakt-link"]').focus();
  await page.keyboard.press("Enter");
  await expect(page.getByTestId("tv-trakt-code")).toContainText("A1B2C3D4");
  await expect(page.getByTestId("tv-trakt-code")).toContainText("trakt.tv/activate");
  await page.screenshot({ path: info.outputPath("tv-trakt-code.png") });
  await expect(box).toContainText("daniel", { timeout: 15_000 });
  await expect(page.getByTestId("tv-trakt-status")).toContainText("2,554 plays from Plexodus are on Trakt");
  await expect(page.locator('[data-fk="trakt-unlink"]')).toBeVisible();
  await page.screenshot({ path: info.outputPath("tv-trakt-linked.png") });
});
