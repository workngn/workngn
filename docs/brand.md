# Brand

What Workngn stands for, how it speaks, and what every screen must do. Anyone who writes a text or changes a page follows this. The look itself, as code, is in [web/src/design](../web/src/design/README.md).

Write the name "Workngn": one word, with only the first letter as a capital. The command for a computer is `workngn-runner`. Names in the code, of folders and of the database stay `workbench`, the project's older name, and so does the folder with the runner's settings, `workbench-runner`.

## What we stand for

> **The all-in-one workspace for people and agents.** Work starts in a conversation and comes back to it, whether a person or an agent does it. People decide what agents may do and when work is done. You run it on your own server, and you can read and understand how it works.

**What "all in one" means:** team chat, tickets and coding agents in one place, later also as a desktop app. It doesn't mean everything: calls, documents and a wiki are [not planned](features.md#13-not-planned). We don't say "agentic", because many people don't know the word.

**Five beliefs:** one line from talk to result. You decide. Always honest. Calm all day. Plain words.

## The promise

**You can follow every piece of work from the first message to the result, and nothing counts as done until a person says so.**

Agents work with Claude Code on a Mac so far, and we say so wherever we mention them. What doesn't work yet is always marked as planned.

**Never say "your data never leaves your server".** Agents and AI help send text to the AI company that the team chose, unless its model runs locally.

## Character

| We are | We are not | On a screen |
|---|---|---|
| **Plain** | Clever, technical or childish | Every button says what happens. No label needs a tooltip to be understood |
| **Honest** | Overconfident, or full of excuses | An agent always has its label. Failed, unsure and untested are written out, next to the result |
| **Calm** | Sleepy, or hiding problems | Most of the screen is quiet. When nothing needs you, nothing is highlighted |
| **Respectful** | Pushy, or asking about everything | A decision shows what will happen first. The safe choice is always there and never shamed |

## Voice

1. Use short sentences and common words. Say "you", and name who does what: "Ana removed Bo", not "Bo was removed".
2. Say what happened, then what the person can do. Never blame them.
3. A button starts with a verb and names the thing. In a question, both answers do.
4. Say what is true. If we don't know, say that. Never promise a time we can't keep.
5. An agent speaks about its work, not about feelings. No "I'm excited" and no "Oops".
6. No exclamation marks, no jokes in errors, and no emoji in the product's own texts.
7. Use the same words in the product, the website and the changelog.

| Text | Before | After |
|---|---|---|
| Button, when deleting a message | "Keep it" | "Keep message" |
| Error | "Something went wrong on the server." | "The server had a problem. Your change may not be saved. Check it, then try again." |
| Empty page | "No messages yet." | "No messages yet. The first one can be a question, a problem or a plan." |
| Agent asks for an OK | "Needs you" | "Claude wants to run `npm install` on Ana's computer. Ana decides. Without an answer by 14:30, it's refused." Buttons: "Allow once", "Allow for this run", "Refuse" |
| Failed run | "Failed" | "Claude couldn't finish APP-12: 2 of 14 tests still fail. Its changes are kept. Nothing was merged." Buttons: "Continue run", "Retry run" |
| Key change of a release | "Let people reset a forgotten password" | "**Choose a new password.** If you forgot yours, we email you a link that works once, for 1 hour." |

## Words

[Section 1 of the features](features.md#1-words-we-use) is the only list of names: workspace, channel, thread, project, ticket, agent, computer, coding tool, AI service and run. The state names are in section 7.

| We say | We avoid |
|---|---|
| Ticket | Issue, task, card |
| Run | Job, session, execution |
| Computer | Runtime, node, machine. "Runner" is only the program on it |
| Agent, or its name | Bot, copilot, AI employee, digital worker |
| Needs you | Blocked, pending, action required |
| Accept, send back | Approve or reject a result. "Allow" and "refuse" are for risky actions |
| Sign in, invite link | Log in, onboarding |
| "It drafts a summary" | Magic, smart, supercharge, seamless, effortless, revolutionary, 10x |

An agent is "it", never "he" or "she", and has no human photo.

## Design principles

For every screen, each question can be answered with yes or no.

1. **Show the line.** Every ticket, run and result shows where it came from and what comes next. *Can I reach the first message from here in one step?*
2. **Strong color means "you".** One color is kept for things that wait for this person, and nothing else uses it. *If nothing waits for me, is that color absent?*
3. **Decide with the facts in view.** Who asks, the exact action, where it happens and what follows all stand above the buttons. *Can I decide without opening anything else?*
4. **Never only by color.** An agent and every state have a word, and a shape or place of their own. *In grey, can I still tell an agent from a person, and failed from finished?*
5. **Hold still.** New messages and progress never move what I'm reading or take the keyboard. *Can an agent work for an hour while my page stays where it was?*

## Clichés we avoid

- Purple-to-blue gradients, glowing edges, frosted glass and dark pages with neon green
- Sparkles as the sign for AI, and robots, brains, magic wands or cartoon faces for agents
- Dots and lines as a "network". Where we draw the line from talk to result, it shows a real path
- Text that pretends to be typed, "thinking" animations without information, and confetti
- A rainbow of status labels, and a dashboard of big numbers that nobody needs
- Smiling people around a laptop, invented customer quotes, and screens of features that don't exist
- Gears and engines

## Painted scenes

Larger pictures are whole scenes with light and shadow: a quiet place where work happens, seen as if you had just walked in. The small drawings in `web/src/design/pictures.tsx`, the icons and the logo stay code.

- **What they show:** everyday places and things, such as a desk by a window, a room at dusk, an empty pin board. Never people, faces, screens with content or text, and nothing from the list of clichés above.
- **How they look:** drawn by hand in ink, with flat washes and fine hatching. Deep ink blue on off-white paper. Exactly one small coral object, which is the only accent. Light comes from a window, in the morning or at dusk, and throws long shadows.
- **The words that worked:** say what the scene shows and which one thing is coral, then add: "Hand-drawn ink illustration with flat washes and fine hatching, calm and professional, soft off-white paper background, deep ink blue lines and washes, exactly one small coral red object as the only accent. No people, no faces, no robots, no text, no letters, no logos, no sparkles, no gradients, no glow." For a second scene of the same family, give the first one as a reference and ask for "the same hand and the same light".
- **Where they stand:** beside the sign-in form, on a first or empty page, and on the website where a page is only text. One per page. On a phone a scene never pushes down what people came for: leave it out or show a low strip.
- **In the product:** a WebP file of at most 150 KB in `web/src/design/scenes/`, shown with the part `Scene`. The paper stays light in dark colors, so the part gives it a frame with our corner. A scene that only decorates has an empty text for screen readers.
- **Before use:** look at every picture for small marks, letters, crooked things and a second accent color. A new kind of picture needs a maintainer's yes first.
