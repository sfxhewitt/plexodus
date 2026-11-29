import { expect, test } from "./fixtures";
import { press, snap, waitForFocus } from "./focus";
import { TWO_VERSIONS } from "./mock";

// A film with a 4K Dolby Vision copy and a 1080p one. `hdr` is what the app
// says the TV is being sent ("" = plain SDR).
const app = (hdr: string) => {
  const w = window as unknown as Record<string, unknown>;
  w.PlexodusNative = {
    isTv: () => true, version: () => "test", platform: () => "android", canEmbed: () => true,
    changeServer() {}, exit() {},
    features: () => "recap,hdr-info",
    hdrTypes: () => hdr,
    play(json: string) {
      w.__played = JSON.parse(json);
    },
  };
};
const played = (page: import("@playwright/test").Page) =>
  page.waitForFunction(() => (window as unknown as { __played?: { fileId: number } }).__played?.fileId);

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test("a TV that isn't showing HDR plays the 1080p copy, and you can choose the 4K one", async ({ page, openTv }, info) => {
  await page.addInitScript(app, "");
  await openTv(`/item/${TWO_VERSIONS}`);
  await waitForFocus(page, "play");
  const version = page.locator('[data-fk="version"]');
  await expect(version).toHaveText("Version: 1080p");
  await page.keyboard.press("Enter");
  expect(await (await played(page)).jsonValue(), "Play uses the 1080p file").toBe(TWO_VERSIONS * 10 + 1);

  // The Version button lists both; choosing one sticks.
  await page.evaluate(() => delete (window as unknown as Record<string, unknown>).__played);
  await version.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator(".tv-menu .tv-modal-title")).toHaveText("Choose a version");
  await expect(page.locator(".tv-menu-item")).toHaveText([/4K Dolby Vision.*GB/, /1080p.*GB/]);
  await waitForFocus(page, `menu-v${TWO_VERSIONS * 10}`);
  await snap(page, info, "01 choose a version");
  await page.keyboard.press("Enter");
  await expect(version).toHaveText("Version: 4K Dolby Vision");
  await waitForFocus(page, "version");
  await snap(page, info, "02 version chosen");
  expect((await press(page, "left")).fk).toBe("play");
  await page.keyboard.press("Enter");
  expect(await (await played(page)).jsonValue(), "Play uses the 4K file").toBe(TWO_VERSIONS * 10);

  // Still chosen after leaving and coming back.
  await page.reload();
  await expect(version).toHaveText("Version: 4K Dolby Vision");
});

test("a TV showing HDR plays the 4K copy; a film with one copy has no Version button", async ({ page, openTv }) => {
  await page.addInitScript(app, "dv,hdr10");
  await openTv(`/item/${TWO_VERSIONS}`);
  await waitForFocus(page, "play");
  await expect(page.locator('[data-fk="version"]')).toHaveText("Version: 4K Dolby Vision");
  await page.keyboard.press("Enter");
  expect(await (await played(page)).jsonValue()).toBe(TWO_VERSIONS * 10);

  await openTv(`/item/${TWO_VERSIONS + 1}`);
  await waitForFocus(page, "play");
  await expect(page.locator('[data-fk="version"]')).toHaveCount(0);
});

test("phone title page: choose which version plays", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/item/${TWO_VERSIONS}?tv=0`);
  const picker = page.getByRole("radiogroup", { name: "Version to play" });
  await expect(picker.getByRole("radio")).toHaveText(["4K Dolby Vision", "1080p"]);
  await expect(picker.getByRole("radio", { name: "4K Dolby Vision" })).toHaveAttribute("aria-checked", "true");
  await picker.getByRole("radio", { name: "1080p" }).click();
  await expect(picker.getByRole("radio", { name: "1080p" })).toHaveAttribute("aria-checked", "true");
  await picker.scrollIntoViewIfNeeded();
  await page.screenshot({ path: "test-results/versions-phone.png" });
});
