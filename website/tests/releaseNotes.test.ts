import { expect, test } from "vitest";
import { readRelease } from "../src/content.ts";
import { releaseNotes } from "../src/releaseNotes.ts";

test("the notes for GitHub come from the release's own file", () => {
  const release = readRelease(
    "0.1.0.md",
    `---
date: 2027-06-01
summary: The first version.
change: Chat | Talk in channels.
change: Files | Send them in a message.
picture: channel | A channel
---

## Chat

![A channel](channel)

Read the [guide](/docs/chat/).
`,
  );
  expect(releaseNotes(release, "## Get it\n\nGet VERSION.\n")).toBe(`---
date: 2027-06-01
summary: The first version.
---

The first version.

## Key changes

- **Chat.** Talk in channels.
- **Files.** Send them in a message.

## Chat

Read the [guide](https://workngn.ai/docs/chat/).

## Get it

Get 0.1.0.
`);
});
