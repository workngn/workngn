import { drawing } from "../design.ts";
import type { Entry } from "../entries.ts";
import { html } from "../html.ts";
import { site } from "../site.ts";
import { type Page, showDate } from "./layout.ts";
import { channelWindow, stepShots } from "./mocks.ts";
import { labelList, planned, worksToday } from "./states.ts";

const parts = [
  {
    works: true,
    art: "speech-bubbles",
    title: "Team chat",
    text: "Talk in channels. New messages appear at once.",
  },
  {
    works: true,
    art: "ticket-check",
    title: "Tickets",
    text: "Write down what needs doing, and talk about it in the ticket's own thread.",
  },
  {
    art: "agent-at-work",
    title: "Coding agents",
    text: "Programs such as Claude Code that write code. They take a ticket, work on your own computer and report back. A person accepts the result.",
  },
];

/** From a conversation to finished work. The first two steps work today. */
const steps = [
  {
    works: true,
    title: "Talk about it",
    text: "Sam writes in #app that login fails when an email has a capital letter.",
  },
  {
    works: true,
    title: "Make it a ticket",
    text: "Sam turns the thread into ticket APP-12. The two share one conversation.",
  },
  {
    title: "Give it to an agent",
    text: "Sam assigns APP-12 to the agent on Sam's computer, like to a colleague.",
  },
  {
    title: "Follow along",
    text: "The agent says in the thread when it starts, when it needs someone and when it finishes.",
  },
  {
    title: "Accept or send back",
    text: "Nothing counts as done until a person says so. The agent never pushes or merges.",
  },
];

const today = [
  ["Accounts", "Sign up, sign in, and replace a forgotten password."],
  [
    "Workspaces",
    "One private space for each team, with invite links that expire.",
  ],
  [
    "Channels",
    "Create, join, rename and archive them, or keep them private for a few people.",
  ],
  [
    "Messages",
    "Send, edit and delete them, with bold text, lists, links, quotes and code.",
  ],
  [
    "Direct messages",
    "Write to one person or a few. Only the people in it can read it.",
  ],
  ["Threads and reactions", "Answer beside the channel, or with an emoji."],
  [
    "Files and pictures",
    "Send them in a message. Only people who can see it can open them.",
  ],
  [
    "Projects and tickets",
    "Create them alone or from a thread, label, link and assign them, and move them across a board.",
  ],
  ["Mentions", "Type @ to tell one person, or everyone in the channel."],
  [
    "Unread marks and inbox",
    "Find what is new and what waits for you, on every device you use.",
  ],
  [
    "Search",
    "Find messages and tickets by their words, writer, place or date.",
  ],
  [
    "Quick switcher",
    "Jump to any channel, person, project or ticket with the keyboard.",
  ],
  [
    "Live updates",
    "New messages appear by themselves, also after a lost connection.",
  ],
  [
    "Members",
    "See who is in the workspace, choose its owners and remove people.",
  ],
  [
    "AI help",
    "Summaries and ticket drafts from an AI service that an owner connects. Off until then.",
  ],
  ["Computers", "Connect your own computer and see whether it's online."],
  [
    "Agents",
    "Prepare one with instructions, and choose who may use it. It can't work yet.",
  ],
  [
    "Skills",
    "Write down how your team does something, with every version, and give it to your agents. They can't work yet.",
  ],
  ["Every screen", "Works on a phone, with a keyboard, and in light or dark."],
] as const;

/** What somebody asks who has never heard of it. */
const questions = [
  [
    "Can I use it now?",
    html`To try it, yes: the <a href="${site.code}">code is public</a>, and you can build it yourself with Docker. Don't use it for important data yet. There is no release, and we don't promise a date for the first one, 0.1. The <a href="/changelog/">changelog</a> shows what is finished, and its <a href="/changelog/feed.xml">RSS feed</a> will announce the version.`,
  ],
  [
    "Who is it for?",
    html`Small software teams who want their chat and tickets on a server of their own. One person needs to know how to run a program with Docker. Everyone else only needs a browser.`,
  ],
  [
    "What will it cost?",
    html`Nothing for the core: chat, tickets, agents and your own server. You pay for the computer it runs on. If you use agents or AI help, you also pay the AI company, through an API key of your own. A subscription to Claude isn't enough for agents. Only <a href="/open-source/">extras for larger companies</a> will cost money.`,
  ],
  [
    "How will I start?",
    html`Start the server, create the first account and invite your team with a link. The <a href="/docs/install/">guide for installing</a> shows the steps.`,
  ],
  [
    "Is it safe?",
    html`Your messages are stored on your own server. Text only goes to an AI company if you connect one or use an agent. Private channels are closed even to the workspace's owners. An independent security review comes before the first version. Read <a href="/docs/security/">what is stored and who sees it</a>, and <a href="/agents/">what an agent may do</a>.`,
  ],
  [
    "Do I have to use agents?",
    html`No. Chat and tickets are useful without them, and nobody's computer runs an agent unless that person connects it.`,
  ],
] as const;

const later = [
  [
    "Agent runs",
    "Assign a ticket to Claude Code on your own computer and watch it work.",
  ],
  [
    "Review",
    "Read the changes, comment on lines, and answer an agent's questions.",
  ],
  [
    "More AI choices",
    "Codex and OpenCode as coding tools, and connected tools for your agents.",
  ],
  ["Desktop app", "Everything in one download for macOS, Windows and Linux."],
] as const;

export function homePage(entries: Entry[]): Page {
  return {
    path: "/",
    title: site.name,
    description: site.summary,
    main: html`<div class="wide hero">
<div>
<h1 class="w-display">${site.tagline.split(" ").map((word) => html`<span class="word">${word}</span> `)}</h1>
<p class="lead">Team chat, tickets and coding agents in one place, for small software teams that run their own server. Chat and tickets work today, and agents come next. It's early: there is no release yet, so don't use it for important data.</p>
<div class="w-buttons"><a class="w-button w-button-main w-button-large" href="#today">See what works today</a><a class="w-button w-button-large" href="#questions">Can I use it?</a></div>
</div>
<div class="ground">${drawing("talk-to-result")}</div>
</div>
<ul class="wide parts">${parts.map(
      (part) =>
        html`<li class="w-card"><div class="art">${drawing(part.art)}</div><div><h2>${part.title}</h2>${part.works ? worksToday : planned}</div><p>${part.text}</p></li>`,
    )}</ul>

<section class="wide real" aria-labelledby="real">
<h2 id="real">Your team can already talk here</h2>
<p class="lead">Open a channel for each topic. Write with bold text, lists and code. New messages appear by themselves, on a computer and on a phone.</p>
${channelWindow}
<p class="note">${worksToday} This is a drawing. The <a href="/changelog/">changelog</a> has pictures of the product itself.</p>
</section>

<section class="wide way" aria-labelledby="together">
<h2 id="together">From a conversation to finished work</h2>
<p class="lead">When chat, tickets and agents are separate tools, someone has to copy text between them. Here, work starts in a conversation and comes back to it. This is the way of a small bug:</p>
<ol class="steps">${steps.map(
      (step, place) =>
        html`<li><div class="about"><h3>${step.title}</h3>${step.works ? worksToday : planned}<p>${step.text}</p></div>${stepShots[place]}</li>`,
    )}</ol>
<p class="note">The pictures of steps 2 to 5 are drawings, not the product. Steps 3 to 5 are planned.</p>
</section>

<section class="wide" aria-labelledby="questions">
<h2 id="questions">Questions you may have</h2>
<dl class="questions">${questions.map(([question, answer]) => html`<div><dt>${question}</dt><dd>${answer}</dd></div>`)}</dl>
</section>

<section class="band" aria-labelledby="yours">
<div class="wide reasons">
<h2 id="yours">You run it, and you can read it</h2>
<div><div class="art">${drawing("own-server")}</div><h3>Your server</h3><p>Your team's messages are stored in a database that you run. You need no account with us, and the server sends us no usage data. One file for Docker starts everything.</p></div>
<div><div class="art">${drawing("code-page")}</div><h3>Your code to read</h3><p>The core is open source under the AGPL-3.0 license, and useful on its own. You can <a href="${site.code}">read all of it on GitHub</a>. Extras for larger companies, such as company sign-in, will be sold separately to pay for the work.</p></div>
<div><div class="art">${drawing("own-computer")}</div><h3>Your computer</h3><p>Agents will run on your own computers, with the coding tool you already have there and an API key of yours, which costs money for each use. The key is never sent to the server, and only you can start an agent on your computer until you share it. The tool sends what the agent reads to the AI company you chose, unless its model runs on your computer. ${planned}</p></div>
</div>
</section>

<section class="wide" aria-labelledby="today">
<h2 id="today">What works today, and what comes next</h2>
<p class="lead">"Works today" means that it's built and tested. There is no release yet, so don't use it for important data.</p>
<img class="w-scene scene" src="/scenes/desk-by-window-strip.webp" width="1672" height="523" alt="" loading="lazy" decoding="async">
<div class="states">
<div class="w-card now"><h3>Works today</h3>${list(today, "icon-finished")}</div>
<div class="w-card w-card-soft"><h3>Planned</h3>${list(later, "icon-waiting")}<p>In this order. We don't promise dates.</p></div>
</div>
<p class="more">The <a href="/features/">features</a> have everything by area. Read <a href="/agents/">how agents work and stay safe</a>, how you <a href="/your-server/">run your own server</a>, and what is <a href="/open-source/">open source</a>.</p>
</section>

<section class="wide" aria-labelledby="latest">
<h2 id="latest">Latest changes</h2>
<ul class="latest">${entries
      .slice(0, 3)
      .map(
        (entry) =>
          html`<li><p>${showDate(entry.date)}${labelList(entry.labels)}</p><h3><a href="/changelog/${entry.slug}/">${entry.title}</a></h3><p>${entry.summary}</p></li>`,
      )}</ul>
<p><a href="/changelog/">See all changes</a></p>
</section>`,
  };
}

const list = (lines: readonly (readonly [string, string])[], icon: string) =>
  html`<dl>${lines.map(([name, text]) => html`<div><dt>${drawing(icon)}${name}</dt><dd>${text}</dd></div>`)}</dl>`;
