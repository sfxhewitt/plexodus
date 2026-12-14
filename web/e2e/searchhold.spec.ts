// Holding an arrow on the search page: along the films, never bouncing
// between a row and the keyboard beside it.
import { expect, test } from "./fixtures";
import { focused, press, waitForFocus } from "./focus";

test.skip(!!process.env.E2E_BASE_URL, "uses the mock library");

test.afterEach(({ unhandled }) => {
  expect(unhandled, "API calls the mock doesn't answer (add them to e2e/mock.ts)").toEqual([]);
});

/** Opens search with a long Movies row and walks `n` films along it. */
async function alongMovies(page: import("@playwright/test").Page, openTv: (p?: string) => Promise<void>, n: number) {
  await openTv("/search?q=e");
  await page.waitForSelector("[data-group=sr-movies] [data-f]");
  await waitForFocus(page);
  await press(page, "down");
  let f = await focused(page);
  for (let i = 0; i < 8 && !/^c\d+$/.test(f.fk); i++) {
    await page.waitForTimeout(120);
    f = await press(page, "right");
  }
  expect(f.fk, "Right from the keyboard reaches the films").toMatch(/^c\d+$/);
  const first = f.fk;
  for (let i = 0; i < n; i++) {
    await page.waitForTimeout(120);
    f = await press(page, "right");
  }
  expect(f.fk).toMatch(/^c\d+$/);
  expect(f.fk).not.toBe(first);
  // Scrolls animate from here on, as on a TV.
  await page.evaluate(() => ((window as unknown as { __plexodusInstantScroll?: boolean }).__plexodusInstantScroll = false));
  return first;
}

const inKeyboard = (fk: string) => fk === "input" || fk.startsWith("k-");

// Some remotes send a held arrow as separate presses, 30-50 ms apart, with
// no repeat flag: each one used to start a scroll animation, and the next
// press measured the card mid-slide, under the keyboard.
for (const [name, repeat] of [["separate presses", false], ["key repeat", true]] as const) {
  test(`held Left (${name}) runs back along the films and stops at the first`, async ({ page, openTv }) => {
    const first = await alongMovies(page, openTv, 12);
    const seen: string[] = [];
    for (let i = 0; i < 30; i++) {
      if (repeat) await page.keyboard.down("ArrowLeft");
      else await page.keyboard.press("ArrowLeft");
      await page.waitForTimeout(35);
      seen.push((await focused(page)).fk);
    }
    if (repeat) await page.keyboard.up("ArrowLeft");
    expect(seen.filter(inKeyboard), "the keyboard never takes focus during the hold").toEqual([]);
    expect(seen[seen.length - 1], "the hold ends on the first film").toBe(first);
    // No film is visited twice: steady progress, no going back and forth.
    const steps = seen.filter((fk, i) => fk !== seen[i - 1]);
    expect(new Set(steps).size).toBe(steps.length);
    // A fresh press then crosses to the keyboard.
    await page.waitForTimeout(250);
    expect(inKeyboard((await press(page, "left")).fk), "a new press of Left goes to the keyboard").toBe(true);
  });
}

test("unhurried presses of Left during the scroll animation go film by film", async ({ page, openTv }) => {
  const first = await alongMovies(page, openTv, 8);
  const seen: string[] = [];
  // Slower than a hold, faster than the 180 ms scroll: every press lands mid-animation.
  for (let i = 0; i < 8; i++) {
    await page.keyboard.press("ArrowLeft");
    await page.waitForTimeout(110);
    seen.push((await focused(page)).fk);
  }
  expect(seen.filter(inKeyboard)).toEqual([]);
  expect(new Set(seen).size, "eight presses, eight different films").toBe(8);
  expect(seen[7]).toBe(first);
});

test("Left from the keyboard's first column stays put when a row has scrolled along", async ({ page, openTv }) => {
  await alongMovies(page, openTv, 12);
  // The row's earlier films are now scrolled off, behind the keyboard.
  // Put focus on the keyboard's first column without walking the row back.
  await page.waitForTimeout(300);
  await page.evaluate(() => document.querySelector<HTMLElement>('[data-fk="k-g"]')!.focus());
  let f = await focused(page);
  expect(f.fk).toBe("k-g");
  for (let i = 0; i < 8; i++) {
    await page.waitForTimeout(250);
    f = await press(page, "left");
  }
  expect(inKeyboard(f.fk), `Left from the first column stays on the keyboard (was on ${f.fk})`).toBe(true);
});
