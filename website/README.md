# The website

The public website: the home page, the features, the guides and the changelog. It's separate from the product in `web/`. The finished site is plain files, without scripts, cookies or tracking.

## Look at it

```bash
cd website && pnpm install && pnpm start
```

Then open <http://127.0.0.1:4321>. After a change, load the page again.

| Command                      | What it does                                                                                                                 |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `pnpm start`                 | Shows the site on this computer                                                                                              |
| `pnpm build`                 | Writes the finished site to `dist/`. Stops if a text is wrong or a link is broken                                            |
| `pnpm check`                 | Every check of the website. `make check` runs it too. It needs the libraries of `web/`                                       |
| `pnpm biome check --write .` | Puts the code in the standard style                                                                                          |
| `pnpm drawings`              | Draws the sharing picture and the touch icon again. The first time, run `pnpm exec playwright install --only-shell chromium` |
| `pnpm pictures`              | Takes every picture of the product again                                                                                     |

## Add a picture

Use few pictures: each one must be taken again when the product changes. Today the pages show none, because there is no release yet. The home page also has drawings of the product, in `src/pages/mocks.ts`: change them by hand when the menu or a page changes.

`pnpm pictures` takes `channel` and `members`, in light and dark, wide and on a phone. It starts the real product with an empty database of its own, creates made-up people, and removes everything afterwards. It uses the tools of the product's browser tests, `scripts/e2e.sh` and `web/e2e/`. **Run it when the product has its new look**, then look at the pictures, and commit only those that a release or a guide shows.

`pnpm pictures readme` takes only the picture for the front page of the project, light and dark. It goes to `docs/pictures/`.

To add a picture, open the right page in `pictures/take.ts` and call `take` with a new name. This makes four files in `content/pictures/`:

| File                                              | When it's shown                                  | Width shown |
| ------------------------------------------------- | ------------------------------------------------ | ----------- |
| `search-light.png`, `search-dark.png`             | Always needed                                    | Up to 720   |
| `search-phone-light.png`, `search-phone-dark.png` | On narrow screens. Optional, but needed together | 390         |

Show only made-up people at `example.com`, and leave out the older name Workbench.

## Add a release

The changelog has only releases. A pull request doesn't add anything to it. When a version is prepared, someone picks its key changes from the pull requests since the version before, and writes one file in `content/releases/`, named after the version, such as `0.1.0.md`:

```markdown
---

date: 2027-06-01
summary: The first public version.
change: Search messages | Find an old message by its words.
change: Reset a password | If you forgot yours, we email you a link that works once.
picture: search | What the picture shows, for people who can't see it
download: macOS | https://example.com/app.dmg
---

What's in this version, in more words.
```

- **`change`** is a key change: a short title and one sentence, as plain text. Write one to seven, the most important first. Small repairs stay out.
- **`summary`** is one sentence. The list, search engines and the RSS feed show it.
- **`picture` and `download`** can be left out. [Add a picture](#add-a-picture) says how to take one.
- **The text below** is only on the release's own page, here `/changelog/0.1.0/`. Headings start with `##`. HTML isn't allowed.
- Say only what is true in this version. `docs/brand.md` has our voice and our words.

`scripts/release.sh` makes the notes for GitHub from the same file, and stops without it. [Publishing a version](../docs/release.md) has every step.

The first file replaces the text "There is no release yet". Then also update the other sentences that say so: search `src/` and `content/docs/` for "release", and the README of the project.

When a planned feature starts to work, move it from "Planned" to "Works today" in `src/pages/home.ts` and `src/pages/more.ts`. That needs no release.

## Add a guide

Create one file in `content/docs/`. Its name is its address: `chat.md` becomes `/docs/chat/`.

```
---
title: Chat
summary: Channels, direct messages, threads, files and search.
group: workspace
order: 1
---

## Channels

A channel is for one topic.
```

- `group` is `start`, `workspace` or `server`. The page "Docs" lists the guides by group, and `order` sorts them inside one.
- Write only what works today, in the words that the pages themselves use. If nobody has tried something, say so at the top.

## Change the look

The look belongs to the product and is in [`web/src/design/`](../web/src/design/README.md). The build reads the colors, fonts, parts, icons and drawings from there, so there is no copy to keep the same. A change there changes the website too. Run `pnpm drawings` afterwards.

- `src/design.ts` is the only file that knows where the look is.
- `public/style.css` only arranges the pages. The few sizes that the product doesn't have, such as the headline, are at its top.
- `src/pages/mocks.ts` holds the drawings of the product on the home page: the channel and the five steps. They are made of the shared parts, so they follow the look by themselves. A drawing of a planned feature always stands beside the word "Planned".
- The six small drawings (speech bubbles, ticket, agent, server, code, computer) come from `web/src/design/svg/`, like every other drawing.
- `src/pages/states.ts` makes "Works today" and "Planned". Each has a sign and a word.
- Amber means "needs you" in the product. The website uses it once, in the drawing of an agent's question, and a test keeps it that way.

## Change the name

The name, the address, the first sentence and the short description are in `src/site.ts`. Change them there and run `pnpm drawings`. The names of the host's project and site are in `src/host.ts`.

## Put it online

The site is on Firebase Hosting, at <https://workngn.ai>. A change on `main` doesn't go online by itself. A maintainer with access publishes it from `main`:

| Command                                            | What it does                                                                                 |
| -------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `pnpm online preview`                              | Builds the site and prints an address that ends after 7 days. The real address isn't touched |
| `pnpm online live`                                 | Puts it at the real address                                                                  |
| `pnpm online releases`, `pnpm online back VERSION` | Lists what was online, and puts an earlier version back                                      |

The commands use `gcloud` and Firebase's REST API, and never show or save the sign-in. The tests use a small server of their own and never call Google. The finished site is plain files in `dist/`, so any other host can take a copy of it too.

## Where things are

| Place                          | What's in it                                                                     |
| ------------------------------ | -------------------------------------------------------------------------------- |
| `content/`                     | Releases, guides and pictures                                                    |
| `src/pages/`                   | The words and structure of each page                                             |
| `src/makeSite.ts`              | Turns everything into finished files                                             |
| `pictures/`                    | Takes the pictures of the product                                                |
| `public/`                      | The page layout, the sharing picture and the touch icon                          |
| `src/headers.ts`               | What the host sends along with each file                                         |
| `src/host.ts`, `firebase.json` | The host's settings, and addresses that moved. `pnpm host` writes the file again |
| `src/publish.ts`               | `pnpm online`: puts the site online, or takes it back                            |

The fonts are Inter and Source Code Pro, under the SIL Open Font License 1.1. They are sent from our own site, with their licenses beside them in `/fonts/`.
