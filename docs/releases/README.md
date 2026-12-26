# The notes of the versions

The [changelog](https://workngn.ai/changelog/) has only versions. A pull request doesn't add anything to it. When a version is prepared, someone picks its key changes from the pull requests since the version before, and writes one file here, named after the version, such as `0.1.0.md`:

```
---
date: 2027-06-01
summary: The first public version.
change: Search messages | Find an old message by its words.
change: Reset a password | If you forgot yours, we email you a link that works once.
picture: search | What the picture shows, for people who can't see it
---

What's in this version, in more words.
```

- **`change`** is a key change: a short title and one sentence, as plain text. Write one to seven, the most important first. Small repairs stay out.
- **`summary`** is one sentence. The list, search engines and the RSS feed show it.
- **`picture`** can be left out. The website has to have a picture of that name.
- **The text below** is only on the version's own page. Headings start with `##`. HTML isn't allowed.
- Say only what is true in this version. If the file is on `main` before that, [deploy/notes.md](../../deploy/notes.md) says what is still missing, and no version comes from it. [Brand](../brand.md) has our voice and our words.

The website shows a version only when it's public, so the file can be on `main` long before. `scripts/release.sh` makes the notes for GitHub from the same file, and stops without it. [Publishing a version](../release.md) has every step.
