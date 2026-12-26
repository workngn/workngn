import { expect, type Page } from "@playwright/test";

/** Hold a snapshot of the list while more changes arrive. Count even overlapping loads. */
export async function slowList(page: Page, address: RegExp) {
  let loads = 0;
  let release = () => {};
  let held = false;
  function pause() {
    held = false;
    return new Promise<void>((done) => {
      release = done;
    });
  }
  let gate = pause();
  await page.route(address, async (route) => {
    loads++;
    const waiting = gate;
    const response = await route.fetch();
    if (waiting === gate) held = true;
    await waiting;
    await route.fulfill({ response });
  });
  return {
    held: () => expect.poll(() => held).toBe(true),
    release: () => release(),
    next() {
      release();
      gate = pause();
    },
    reset() {
      loads = 0;
      gate = pause();
    },
    loads: () => loads,
  };
}
