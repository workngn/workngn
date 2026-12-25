import { drawing } from "../design.ts";
import { type Html, html } from "../html.ts";
import { site } from "../site.ts";
import type { Page } from "./layout.ts";
import { planned, worksToday } from "./states.ts";

// The pages for a visitor who wants to decide: what it does, how agents work,
// how to run it, and what is open. Every sentence says what is true today.
// "Works today" only stands where the changelog has told about it.

type Lines = readonly (readonly [name: string, text: string])[];

const list = (lines: Lines, icon: string) =>
  html`<dl>${lines.map(([name, text]) => html`<div><dt>${drawing(icon)}${name}</dt><dd>${text}</dd></div>`)}</dl>`;

const both = (now: Lines, later: Lines) =>
  html`<div class="states">
<div class="w-card now"><h3>Works today</h3>${list(now, "icon-finished")}</div>
${later.length ? html`<div class="w-card w-card-soft"><h3>Planned</h3>${list(later, "icon-waiting")}</div>` : ""}
</div>`;

const areas: {
  id: string;
  title: string;
  lead: string;
  now: Lines;
  later: Lines;
}[] = [
  {
    id: "chat",
    title: "Team chat",
    lead: "The place where the team talks every day, in the open or among a few.",
    now: [
      [
        "Channels",
        "Public ones for a topic, and private ones for a few people.",
      ],
      ["Direct messages", "Write to one person or a small group."],
      ["Threads and reactions", "Answer beside the channel, or with an emoji."],
      [
        "Formatting",
        "Bold text, lists, links, quotes and code, in messages and in a ticket's description.",
      ],
      [
        "Files and pictures",
        "Send them in a message. Only people who can see the message can open them.",
      ],
      [
        "Mentions, unread marks and the inbox",
        "See what is new and what waits for you, the same on every device.",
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
        "Summaries",
        "An AI service that an owner connects drafts a summary of a thread or of new messages, with links to its sources.",
      ],
      [
        "Summaries in private channels",
        "Only if an owner allows it and someone in the channel turns it on. Direct messages are never sent.",
      ],
    ],
    later: [],
  },
  {
    id: "tickets",
    title: "Tickets",
    lead: "Work that somebody has to do, written down where the team already talks.",
    now: [
      [
        "Projects",
        "Each has a short prefix, such as APP, and a channel where its tickets are talked about.",
      ],
      [
        "A ticket from a thread",
        "The ticket and the thread share one conversation, so nothing is copied.",
      ],
      [
        "Status, assignee and priority",
        "Change them on the ticket. On the board, moving a card changes its status.",
      ],
      [
        "Board and list",
        "Move tickets across the columns, also with the keyboard and on a phone.",
      ],
      ["Labels and filters", "Colored labels, and filters that you can clear."],
      [
        "Linked tickets",
        "Say that one ticket blocks another. A ticket that you can't see stays hidden.",
      ],
      [
        "Tickets in messages",
        "Write a name such as APP-12, and the message shows the ticket as it is now.",
      ],
      ["My work", "Everything that is assigned to you, in one place."],
      [
        "Drafted tickets",
        "An AI service that an owner connects drafts a ticket from a thread, and a person edits it before it's created.",
      ],
    ],
    later: [
      [
        "Planning",
        "Estimates, sprints and custom workflows come after the first release.",
      ],
    ],
  },
  {
    id: "agents",
    title: "Coding agents",
    lead: "An agent works on a ticket like a colleague would, on a computer that you own. It can't do real work yet.",
    now: [
      [
        "Connect a computer",
        "Pair your own computer with a short code, and see whether it's online.",
      ],
      [
        "Prepare an agent",
        "Give it a name and standing instructions, and choose who may use it.",
      ],
      [
        "Write skills",
        "Write down how your team does something, with every version, and give it to your agents. They can't work yet.",
      ],
    ],
    later: [
      [
        "Runs",
        "Assign a ticket to an agent. It works in its own copy of the project and reports in the ticket's thread.",
      ],
      [
        "Review",
        "Read what it changed, then accept the result or send it back with comments.",
      ],
      [
        "Questions and approvals",
        "The agent asks when it is unsure, and a person allows or refuses a risky action.",
      ],
      ["More coding tools", "Claude Code first, then Codex and OpenCode."],
      [
        "Connected tools",
        "A workspace owner adds other software once, such as Figma or Sentry. Each computer's owner chooses which of their agents get it.",
      ],
    ],
  },
  {
    id: "team",
    title: "Your team and your server",
    lead: "Who is in, who decides, and where the data lives.",
    now: [
      ["Accounts", "Sign up, sign in, and replace a forgotten password."],
      [
        "Workspaces and invite links",
        "One private space for each team. An invite link expires.",
      ],
      [
        "Members and owners",
        "See who is in the workspace, choose its owners and remove people.",
      ],
      [
        "Export",
        "An owner can download the public channels, tickets and files. Private conversations are left out.",
      ],
      [
        "Your own server",
        "One file for Docker Compose starts it, with guides for backups and upgrades. You build it from the code until there is a release.",
      ],
      [
        "Every screen",
        "Works on a phone, with a keyboard, and in light or dark.",
      ],
    ],
    later: [
      [
        "Desktop app",
        "One download for macOS, Windows and Linux, with the program for agents inside.",
      ],
    ],
  },
];

export function featuresPage(): Page {
  return {
    path: "/features/",
    title: "Features",
    description: `What ${site.name} does today and what is planned, by area: team chat, tickets, coding agents, and your team and server.`,
    main: html`<div class="wide opening">
<h1>Features</h1>
<p>Everything by area. Each part says whether it works today or is planned. There is no release yet, so don't use it for important data. The <a href="/changelog/">changelog</a> says when each part was finished.</p>
<p class="jump">${areas.map((area) => html`<a class="w-button" href="#${area.id}">${area.title}</a>`)}</p>
</div>
${areas.map(
  (area) => html`<section class="wide" aria-labelledby="${area.id}">
<h2 id="${area.id}">${area.title}</h2>
<p class="lead">${area.lead}</p>
${both(area.now, area.later)}
</section>`,
)}
<section class="wide" aria-labelledby="not">
<h2 id="not">What it won't do</h2>
<p class="lead">Voice and video calls, and documents or a wiki, aren't planned. Other tools do them well.</p>
</section>`,
  };
}

/** A page of plain text, as wide as a changelog entry. */
const textPage = (page: Omit<Page, "main">, state: Html, body: Html): Page => ({
  ...page,
  main: html`<article class="narrow">
<h1>${page.title}</h1>
<p class="about">${state}</p>
<div class="text">${body}</div>
</article>`,
});

export function agentsPage(): Page {
  return textPage(
    {
      path: "/agents/",
      title: "How agents work, and how they stay safe",
      description: `An agent in ${site.name} works on a ticket, on your own computer, inside limits that you set. A person accepts the result. Runs are planned.`,
    },
    planned,
    html`<p>An agent is a coding tool, such as Claude Code, that works on a ticket for your team. Today you can connect a computer and prepare an agent. It can't work on a ticket yet. This page says how it will work, so that you can decide whether it fits your team. We will change it when something works differently.</p>

<h2>What an agent is</h2>
<ul>
<li>It has a name, standing instructions and a computer that it works on.</li>
<li>It always carries the label <span class="w-label">Agent</span>. It has no photo, and nobody can mistake it for a person.</li>
<li>Everyone in the workspace can read its instructions and see who may use it.</li>
<li>It handles one ticket at a time. Further tickets wait in order.</li>
</ul>

<h2>From a ticket to a result</h2>
<ol>
<li><strong>A person assigns the ticket.</strong> Before anything starts, they are asked once: which agent, on whose computer, and for how long and how much money at most.</li>
<li><strong>The agent works in its own copy.</strong> Each run gets its own Git branch and folder. Your own files aren't touched.</li>
<li><strong>It reports in the ticket's thread</strong> when it starts, needs someone, finishes, fails or is stopped. The ticket shows each step as it happens.</li>
<li><strong>A person reads the result</strong> and accepts it or sends it back. Nothing counts as done until a person says so.</li>
</ol>

<h2>What it costs</h2>
<ul>
<li><strong>Agents need an API key, and every run costs money on it.</strong> For Claude Code, you create the key at <a href="https://platform.claude.com">platform.claude.com</a>. Being signed in to Claude Code, for example with a subscription, isn't enough.</li>
<li><strong>The computer's owner pays,</strong> also for a run that someone else starts with an agent they share.</li>
<li><strong>Use a key only for this, with a spending limit</strong> at the AI company. Our own limits count an estimate, and the company's bill is the real figure.</li>
</ul>

<h2>What keeps it safe</h2>
<ul>
<li><strong>Your computer, your key.</strong> The agent runs on a computer that you own, with the coding tool you already have there. Your API key stays on that computer and is never sent to the server.</li>
<li><strong>Only you, until you share.</strong> At first only the computer's owner can use its agents. They can add named people and remove them again.</li>
<li><strong>Only approved folders.</strong> The owner approves each project's folder on the computer itself. The page can only take an approval away.</li>
<li><strong>It never pushes or merges.</strong> Accepted work stays on a branch for a person to merge.</li>
<li><strong>Limits on time and money.</strong> Without a change, a run stops after 60 minutes of work or an estimated US$10, and all runs on one computer stop at an estimated US$50 a day. The computer's owner can change all three, up to 240 minutes, US$50 for a run and US$200 a day. Stopping keeps the work done so far.</li>
<li><strong>Anyone who may use it can stop it.</strong> A failed, stopped or interrupted run never starts again by itself.</li>
<li><strong>You see what it received.</strong> The ticket shows exactly which texts were sent to the agent.</li>
</ul>

<h2>What you should know before you use one</h2>
<ul>
<li>The coding tool sends what the agent reads to the AI company you chose, unless its model runs on your computer.</li>
<li>The log of a run can include source code, and it is sent to your server so that your team can follow along. The project's CLAUDE.md or AGENTS.md is sent there too.</li>
<li>A project's own scripts and settings may run on the computer. Approve a folder only if you trust the project.</li>
<li>Known formats of passwords and keys are hidden in the log. This can't catch everything.</li>
<li>Text in a ticket can try to trick an agent. The limits above are there for this reason, and an independent security review comes before the first release.</li>
</ul>

<p>The <a href="/features/#agents">features</a> say which parts work today.</p>`,
  );
}

export function serverPage(): Page {
  return textPage(
    {
      path: "/your-server/",
      title: "Run your own server",
      description: `${site.name} runs on a server that you own: one program and a Postgres database. You can build it from the public code today. There is no release yet.`,
    },
    worksToday,
    html`<p>${site.name} runs on a server that you own, and you need no account with us. <strong>There is no release yet, so don't use it for important data.</strong> You can build it from the <a href="${site.code}">public code</a> and try it.</p>

<h2>What it is made of</h2>
<ul>
<li><strong>One program.</strong> It holds the server and the pages that people open in the browser.</li>
<li><strong>One Postgres database.</strong> Your team's messages and tickets are stored there.</li>
<li><strong>One folder for files</strong> that people upload. You choose how much it may hold.</li>
</ul>

<h2>How you install it</h2>
<ol>
<li>Start it with one file for Docker Compose.</li>
<li>The server prints a code. The first person who signs up with it becomes the administrator.</li>
<li>Everyone else joins with an invite link.</li>
</ol>
<p>The <a href="/docs/install/">guide for installing</a> has every step, and another one says how to <a href="/docs/backup/">back up, restore and upgrade</a>.</p>

<h2>What you can set</h2>
<ul>
<li>The address where people open it.</li>
<li>Whether anyone may create an account, or only people with an invite link.</li>
<li>A mail server, so that people can replace a forgotten password by email. Without one, the administrator creates the link.</li>
<li>AI services in your own network that owners may connect.</li>
</ul>

<h2>Your data</h2>
<ul>
<li>The server sends no usage data to us.</li>
<li>A backup is the database and the folder of files together.</li>
<li>An owner can export the public channels, their tickets and the members as JSON, with the files. Private channels and direct messages are left out, and the export says so.</li>
</ul>

<h2>Guides</h2>
<p>The <a href="/docs/">docs</a> have first guides for installing and running the server, and for using what works today. They grow until the first release.</p>`,
  );
}

export function openSourcePage(): Page {
  return textPage(
    {
      path: "/open-source/",
      title: "Open source and license",
      description: `The core of ${site.name} is open source under the AGPL-3.0 license, and the code is public. Extras for larger companies will be sold separately.`,
    },
    html`<a href="${site.code}">The code on GitHub</a>`,
    html`<p>The core of ${site.name} is open source, and useful on its own. You can read, build and change it today. There is no release yet, so don't use it for important data.</p>

<h2>The license</h2>
<p>The core is under the GNU Affero General Public License, version 3 (AGPL-3.0). In short, and not as legal advice:</p>
<ul>
<li>You may use it, read it, change it and run it for your team, at no cost.</li>
<li>If you change it and let other people use your version over a network, you must offer them your changes under the same license.</li>
</ul>

<h2>What is in the core</h2>
<p>Everything on the <a href="/features/">features</a> page: team chat, tickets, coding agents, the desktop app and running your own server.</p>

<h2>What will cost money</h2>
<p>Extras that larger companies need, such as company sign-in, an audit log and rules for how long data is kept, will be sold separately. They pay for the work on the core. They come after the first release. Basic security, export and running your own server always stay in the free core.</p>

<h2>Taking part</h2>
<ul>
<li><strong>Questions and ideas</strong> are welcome in the <a href="${site.code}/discussions">discussions</a>, and problems as <a href="${site.code}/issues">issues</a>.</li>
<li><strong>We can't accept code from outside yet.</strong> An agreement about who may use your work has to be ready first.</li>
<li><strong>Found a security hole?</strong> Please don't write about it in public. Report it with GitHub's <a href="${site.code}/security/advisories/new">private form</a>.</li>
<li><strong>AI agents write most of the code,</strong> and a person directs them and answers for all of it. <a href="${site.code}/blob/main/docs/how-we-work.md">How we work</a> says more.</li>
</ul>`,
  );
}

export const morePages = (): Page[] => [
  featuresPage(),
  agentsPage(),
  serverPage(),
  openSourcePage(),
];
