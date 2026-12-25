# The guides

Each file here is a page of <https://workngn.ai/docs/>. Its name is its address: `chat.md` becomes `/docs/chat/`.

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

- `group` is `start`, `workspace` or `server`. The website lists the guides by group, and `order` sorts them inside one.
- Write only what works today, in the words that the pages themselves use. If nobody has tried something, say so at the top.
- A link to a page of the website starts with `/`, such as `/docs/chat/`. A link to a file of this project is complete: `https://github.com/workngn/workngn/blob/main/docs/desktop.md`
- Headings start with `##`. HTML isn't allowed.

A guide can have parts that depend on the newest version. GitHub shows the marks, the website doesn't:

```
::: without mac
You can't download the app yet.
::: with mac
Download the app of version VERSION.
:::
```

It can ask for `release`, `mac`, `windows`, `linux` and `runner`: whether there is a version, and whether it has such a file.

**When a change goes online:** once a version is public, the website shows the guides of the newest version. Until then, a maintainer puts them online. `make check-links` finds mistakes in them.
