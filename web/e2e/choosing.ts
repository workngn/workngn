import type { Person } from "./person";

type Chosen = { name: string; mimeType: string; buffer: Buffer };

export const text = (name: string, words = "hello"): Chosen => ({
  name,
  mimeType: "text/plain",
  buffer: Buffer.from(words),
});

/** Adds files with the button beside the box to write in. */
export async function choose({ page, button }: Person, files: Chosen[]) {
  const chooser = page.waitForEvent("filechooser");
  await button("Add files").click();
  await (await chooser).setFiles(files);
}
