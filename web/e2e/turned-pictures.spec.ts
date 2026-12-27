import { expect } from "@playwright/test";
import { choose } from "./choosing";
import { startTeam, test } from "./journey";

// Black, 30 by 20, with a note in front of the picture that says to turn it by a quarter.
const picture =
  "iVBORw0KGgoAAAANSUhEUgAAAB4AAAAUCAIAAAAVyRqTAAAAGmVYSWZNTQAqAAAACAABARIAAwAAAAEABgAAAAAAANZnS2kAAAAXSURBVHicY2AYBaNgFIyCUTAKRgEyAAAHHAABeEaMCAAAAABJRU5ErkJggg==";

test("a turned PNG keeps the room free that the browser needs for it", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const name = "turned.png";
  await choose(ana, [
    { name, mimeType: "image/png", buffer: Buffer.from(picture, "base64") },
  ]);
  await expect(ana.page.getByText(`${name} is ready to send.`)).toBeAttached();
  await ana.say("From my phone");

  const image = bo.page.getByRole("img", { name });
  await image.scrollIntoViewIfNeeded();
  const { reserved, decoded } = await image.evaluate(
    async (img: HTMLImageElement) => {
      await img.decode();
      return {
        reserved: [
          Number(img.getAttribute("width")),
          Number(img.getAttribute("height")),
        ],
        decoded: [img.naturalWidth, img.naturalHeight],
      };
    },
  );
  expect(reserved).toEqual(decoded);
  expect(decoded).toEqual([20, 30]);
});
