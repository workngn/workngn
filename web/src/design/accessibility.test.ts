import { createElement, Fragment, type ReactElement } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test, vi } from "vitest";
import * as parts from "./index";

// Server rendering never runs timers or submits a form. Start those examples
// in the state they reach while waiting for a slow reply.
let waiting = false;
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState: (initial: unknown) =>
      react.useState(waiting && initial === false ? true : initial),
  };
});

// The types of many parts ask for their children, so they are given as a property.
const make: typeof createElement = createElement;
const examples = new Map<unknown, number>();
const nothing = () => {};
const hidden = /^(?:<svg|<span)[^>]*aria-hidden="true"/;

function check(
  example: ReactElement | ((id: string) => ReactElement),
  ...checks: (RegExp | string)[]
) {
  const element = typeof example === "function" ? example("first") : example;
  const other = typeof example === "function" ? example("second") : example;
  const number = (examples.get(element.type) ?? 0) + 1;
  examples.set(element.type, number);
  const name =
    typeof element.type === "string" ? element.type : element.type.name;
  test(`${name} example ${number}`, () => {
    const html = draw(element);
    for (const check of checks) expect(html).toMatch(check);

    const twice = draw(make(Fragment, null, element, other));
    const ids = [...twice.matchAll(/ id="([^"]+)"/g)].map((one) => one[1]);
    expect(new Set(ids).size).toBe(ids.length);
    const links =
      / (?:for|aria-(?:labelledby|describedby|controls|activedescendant))="([^"]*)"/g;
    for (const [, references] of html.matchAll(links)) {
      for (const id of (references ?? "").split(" ")) {
        // The page supplies the menu outside PhoneBar.
        if (element.type === parts.PhoneBar && id === "menu") continue;
        expect(html).toContain(` id="${id}"`);
      }
    }
    const decoration =
      /<svg.*?<\/svg>|<span [^>]*aria-hidden="true".*?<\/span>/gs;
    const controls = /<(button|a|summary)\b([^>]*)>(.*?)<\/\1>/gs;
    for (const [control, tag, attrs, body] of html.matchAll(controls)) {
      const words = body
        ?.replace(decoration, "")
        .split(/<[^>]*>/)
        .join("")
        .trim();
      const named = /aria-label="\S/.test(attrs ?? "");
      const image = /<img [^>]*alt="\S/.test(body ?? "");
      expect(Boolean(words || named || image), control).toBe(true);
      expect(attrs).not.toContain('aria-hidden="true"');
      if (tag === "a") expect(attrs).toContain('href="');
    }
    const fields = /<(input|select|textarea)\b[^>]*>/g;
    for (const [field] of html.matchAll(fields)) {
      if (/type="(radio|checkbox)"/.test(field)) {
        const labels = html.matchAll(/<label[^>]*>(.*?)<\/label>/gs);
        const label = [...labels].find(([one]) => one.includes(field));
        expect(label?.[1]?.split(/<[^>]*>/).join("")).toMatch(/\S/);
      } else {
        const id = / id="([^"]+)"/.exec(field)?.[1];
        const labels = html.matchAll(/<label [^>]*for="([^"]+)">([^<]*)/g);
        const label = [...labels].find((one) => one[1] === id);
        expect(label?.[2]).toMatch(/\S/);
      }
    }
    // A numbered list can give its count through native list items.
    for (const [list] of html.matchAll(/<(?:ul|ol|dl|dialog|nav)\b[^>]*>/g)) {
      if (list.startsWith("<ol") && html.includes(`${list}<li`)) continue;
      expect(list).toMatch(/aria-(?:label|labelledby)="\S/);
    }
    for (const [image] of html.matchAll(/<svg [^>]*>/g)) {
      expect(image).toMatch(/aria-hidden="true"|role="img" aria-label="\S/);
    }
    for (const [image] of html.matchAll(/<img [^>]*>/g)) {
      expect(image).toContain('alt="');
    }
  });
}

test("every public part has an example", () => {
  // The first two are React contexts, and Help shows what the page gave to the second. No markup of their own.
  const missing = Object.entries(parts)
    .filter(
      ([name, part]) =>
        /^[A-Z]/.test(name) &&
        !["PictureConnection", "ProblemHelp", "Help"].includes(name) &&
        !examples.has(part),
    )
    .map(([name]) => name);
  expect(missing).toEqual([]);
});

const ana = { id: "1", name: "Ana" };
const bo = { id: "2", name: "Bo" };
const people = {
  label: "Write to",
  people: [ana, bo],
  chosen: [],
  onChange: nothing,
};
check(make(parts.PeopleChoice, people), 'aria-expanded="false"');
check(
  make(parts.PeopleChoice, { ...people, startText: "z" }),
  "Nobody found.",
  'aria-expanded="false"',
);
check(
  make(parts.PeopleChoice, { ...people, startText: "a", chosen: [bo] }),
  'aria-expanded="true"',
  'aria-label="Write to: chosen"',
  'aria-label="Remove Bo"',
  'aria-label="Write to"',
  "1 to choose from.",
  /aria-controls="([^"]+)".*aria-activedescendant="([^"]+)".*id="\1" role="listbox".*id="\2"[^>]*aria-selected="true"/,
);
check(
  make(parts.PeopleChoice, {
    ...people,
    chosen: [bo],
    most: 1,
    readOnly: true,
  }),
  "1 of 1 chosen.",
  /<button[^>]*disabled=""/,
  /<input[^>]*readonly=""/i,
);
check(
  make(parts.LinkedTickets, {
    name: "Blocked by",
    children: make(parts.HiddenBlocker),
  }),
  /<h3 id="([^"]+)"[^>]*>Blocked by<\/h3><ul [^>]*aria-labelledby="\1"/,
);
const file = {
  id: "1",
  name: "plan.png",
  size: 100,
  type: "image/png",
  href: "/plan",
  picture: { src: "/small", width: 20, height: 10, text: "Floor plan" },
};
const pdf = {
  id: "3",
  name: "plan.pdf",
  size: 100,
  type: "application/pdf",
  href: "/pdf",
};
check(
  make(parts.MessageFiles, { files: [file, { ...file, id: "2" }, pdf] }),
  /<ul [^>]*aria-label="Pictures in this message"/,
  /<ul [^>]*aria-label="Files in this message"/,
  'alt="Floor plan"',
  "Open",
);
check(
  make(parts.RunSummary, {
    name: "Sam says",
    said: "Done",
    seen: "Two commands",
    commands: [
      { text: "build", failed: false },
      { text: "check", failed: true },
    ],
  }),
  'aria-label="Sam says"',
  'aria-label="From the log"',
  '<ul aria-label="Commands run">',
  "ended with an error",
  "ended without an error",
);
check(
  make(parts.RunResult, {
    facts: [{ name: "Branch", value: "work", copy: true }],
    warning: "Check first",
  }),
  /<dl [^>]*aria-label="Run details"/,
  " the branch",
  "Check first",
);
const send = make(parts.SendButton, {
  send: async () => ({ ok: true as const }),
  onDone: nothing,
  children: "Join",
});
check(send, /<button [^>]*aria-disabled="false"[^>]*>Join/);
test("A slow request says it is busy and announces the wait", () => {
  waiting = true;
  try {
    const html = draw(send);
    expect(html).toMatch(/<button [^>]*aria-busy="true"/);
    expect(html).toContain('aria-disabled="true"');
    expect(html).toContain('role="status">Waiting for a reply…');
    const loading = make(parts.LoadingState, { children: "Loading tickets" });
    expect(draw(loading)).toMatch(/role="status".*Loading tickets/);
    expect(draw(make(parts.LoadingLines))).toContain('aria-hidden="true"');
  } finally {
    waiting = false;
  }
});
for (const Picture of [
  parts.AgentAtWork,
  parts.BrokenLine,
  parts.CodePage,
  parts.NothingWaits,
  parts.OwnComputer,
  parts.OwnServer,
  parts.SpeechBubbles,
  parts.TalkToResult,
  parts.TicketCheck,
]) {
  check(make(Picture, {}), /role="img" aria-label="\S/);
  check(make(Picture, { title: "" }), hidden);
}

const action = make(parts.Button, { children: "Save" });
check(action, /<button [^>]*>Save<\/button>/);
check(
  make(parts.Button, { "aria-disabled": true, children: "Save" }),
  'aria-disabled="true"',
);
check(make(parts.Buttons, { children: action }), ">Save</button>");
check(make(parts.Waiting, { children: "Saving" }), 'role="status"></span>');
check(
  make(parts.LoadingState, { children: "Loading" }),
  'role="status"></div>',
);
check(make(parts.LoadingLines), /^$/);
for (const open of [false, true]) {
  const details = open ? /<details [^>]*open=""/ : /<details(?![^>]*open=)/;
  check(
    make(parts.Disclosure, { name: "Settings", open }),
    details,
    /<summary.*Settings<\/summary>/,
  );
  check(
    make(parts.RunFold, { agent: "Sam", number: 2, state: "finished", open }),
    details,
    /<summary.*Sam.*Run 2.*Finished.*<\/summary>/,
  );
  check(
    make(parts.PhoneBar, {
      place: "Home",
      menuId: "menu",
      onMenu: nothing,
      open,
      waiting: open ? 2 : 0,
      unread: true,
    }),
    `aria-expanded="${open}"`,
    'aria-controls="menu"',
    ">Menu",
    open ? " waiting for you" : "New",
  );
}
check(
  make(parts.Question, {
    title: "Leave team",
    text: "Leave now?",
    detail: "You will lose access.",
    keep: "Stay",
    onKeep: nothing,
    children: make(parts.Button, { children: "Leave" }),
  }),
  /aria-labelledby="([^"]+)" aria-describedby="([^"]+) ([^"]+)".*id="\1">Leave team.*id="\2"[^>]*>Leave now.*id="\3">You will lose access/,
  /Leave<\/button>.*Stay<\/button>/,
);
check(
  make(parts.SidePanel, {
    title: "Thread",
    onClose: nothing,
    children: "Reply",
  }),
  /<aside [^>]*aria-label="Thread"/,
  ">Close</button>",
);
check(
  make(parts.SidePanel, { title: "Thread", children: "Reply" }),
  /^(?!.*<button).*aria-label="Thread"/,
);

const feedback = { label: "Team", hint: "Choose one", problem: "Try again" };
const linked =
  /for="([^"]+)">Team<\/label>.*?id="\1"[^>]*aria-describedby="\1-hint \1-problem"[^>]*aria-invalid="true".*id="\1-hint">Choose one.*id="\1-problem" role="alert".*Try again/;
check(make(parts.Field, feedback), linked, "<input");
check(make(parts.LongField, feedback), linked, "<textarea");
check(
  make(parts.ChoiceField, {
    ...feedback,
    children: make("option", null, "Shop"),
  }),
  linked,
  "<select",
);
check(make(parts.PeopleChoice, { ...people, ...feedback }), linked);
check(
  make(parts.Field, { label: "Team", hint: "Choose one", disabled: true }),
  /aria-describedby="([^"]+)"[^>]*>.*id="\1">Choose one/,
  /<input [^>]*disabled=""/,
);
check(
  make(parts.ChoiceField, {
    label: "Team",
    defaultValue: "shop",
    children: make("option", { value: "shop" }, "Shop"),
  }),
  /<option [^>]*selected="">Shop/,
);
for (const field of [
  make(parts.Field, { label: "Team" }),
  make(parts.LongField, { label: "Team" }),
  make(parts.ChoiceField, { label: "Team" }),
]) {
  check(field, /^(?!.*aria-invalid).*for="([^"]+)">Team<\/label>.*id="\1"/);
}
const options = [
  { value: "1", words: "Yes" },
  { value: "2", words: "No" },
];
check(
  make(parts.OneOf, {
    name: "Continue?",
    options,
    value: "",
    problem: "Choose",
    onChange: nothing,
  }),
  /aria-describedby="([^"]+)" aria-invalid="true".*<legend[^>]*>Continue\?.*id="\1".*role="alert".*Choose/,
);
check(
  make(parts.OneOf, {
    name: "Continue?",
    options,
    value: "1",
    onChange: nothing,
  }),
  /<label[^>]*><input type="radio"[^>]*checked="".*?>Yes<.*<label[^>]*><input (?![^>]*checked).*?>No</,
);
check(
  (id) =>
    make(parts.NameList, {
      id,
      label: "Team",
      people: [ana, bo],
      active: ana,
      onPick: nothing,
    }),
  'role="listbox" aria-label="Team"',
  /role="option"[^>]*aria-selected="true".*Ana.*role="option"[^>]*aria-selected="false".*Bo/,
);
for (const [count, result] of [
  [0, "No people found."],
  [1, "1 of 3 people"],
  [3, "3 people"],
] as const) {
  check(
    make(parts.FindRows, {
      label: "Find people",
      value: count === 3 ? "" : "Ana",
      onType: nothing,
      count,
      all: 3,
      words: ["person", "people"],
      onClear: count === 3 ? undefined : nothing,
    }),
    `role="status">${result}`,
    /for="([^"]+)">Find people.*<input [^>]*id="\1"/,
    count === 3 ? /^(?!.*Clear filters)/ : ">Clear filters</button>",
  );
}

const ticket = { number: "A-1", href: "/1", title: "Fix search" };
check(
  make(parts.Board, { name: "Tickets", children: "Todo" }),
  'role="group" aria-label="Tickets"',
);
check(
  make(parts.BoardColumn, { name: "Todo", count: 0 }),
  /aria-labelledby="([^"]+)".*id="\1">Todo.*0<span[^>]*> tickets.*No tickets/,
);
const card = make(parts.BoardCard, ticket);
check(card, /<a [^>]*href="\/1">Fix search/);
check(
  make(parts.BoardColumn, { name: "Done", count: 1, children: card }),
  /1<span[^>]*> ticket<.*<ol.*<li/,
);
check(
  make(parts.BoardCard, { ...ticket, state: "moving" }),
  /^(?!.*<a )<li [^>]*aria-hidden="true"/,
);
check(make(parts.BoardCard, { ...ticket, state: "picked" }), "Picked up");
check(
  make(parts.BoardCard, { ...ticket, state: "saving" }),
  'aria-busy="true"',
  "Saving",
);
check(
  make(parts.BoardCard, { ...ticket, state: "back", problem: "Moved" }),
  "Not moved",
  'role="alert">Moved',
);
check(make(parts.DropLine), /<li [^>]*aria-hidden="true"/);
check(make(parts.Blocked), ">Blocked<");
check(make(parts.HiddenBlocker), "A ticket you can&#x27;t see");
for (const stage of ["waiting", "going", "done", "cancelled"] as const) {
  const link = { ...ticket, stage, status: stage };
  check(
    make(parts.TicketLink, link),
    `>${stage}</span>`,
    /<a [^>]*href="\/1".*A-1.*Fix search/,
  );
  check(
    make(parts.LinkedTicket, { ...link, onRemove: nothing }),
    `>${stage}</span>`,
    /<a [^>]*href="\/1".*A-1.*Fix search/,
    "Remove the link to A-1",
  );
}
check(
  make(parts.MessageLink, { name: "Message in shop", href: "/shop" }),
  /<a [^>]*href="\/shop".*Message in shop/,
);
const move = {
  card: "A-1",
  groups: [
    {
      name: "Move within Todo",
      choices: [{ id: "up", name: "Up", disabled: true }],
    },
  ],
  onMove: nothing,
};
check(
  make(parts.ChoiceMenu, {
    label: "Copy…",
    groups: move.groups,
    onChoose: nothing,
  }),
  'aria-expanded="false"',
  ">Copy…<",
);
check(
  make(parts.MoveMenu, move),
  'aria-expanded="false"',
  /Move<span[^>]*> A-1/,
);
check(
  make(parts.MoveMenu, { ...move, startOpen: true }),
  /aria-expanded="true" aria-controls="([^"]+)".*id="\1".*role="group" aria-label="Move within Todo".*aria-disabled="true">Up/,
);

const tag = make(parts.Tag, { name: "Bug", color: "pink" });
check(tag, ">Bug<");
check(make(parts.Tags, { children: tag }), ">Bug<");
const all: parts.TagOne[] = [
  { ...ana, color: "pink" },
  { ...bo, color: "blue" },
];
const tags = { name: "Labels", all, chosen: [], onChange: nothing };
check(
  make(parts.TagChoice, tags),
  /<details(?![^>]*open=).*<summary[^>]*>Labels/,
);
check(
  make(parts.TagChoice, { ...tags, startOpen: true, all: [] }),
  "No labels yet.",
);
check(
  make(parts.TagChoice, {
    ...tags,
    startOpen: true,
    all: Array.from({ length: parts.rowsToSearch }, (_, index) => ({
      id: String(index),
      name: `Team ${index}`,
      color: "blue" as const,
    })),
  }),
  /for="([^"]+)">Find a label.*<input [^>]*id="\1"/,
  'role="status"',
);
check(
  make(parts.TagChoice, {
    ...tags,
    startOpen: true,
    chosen: ["1"],
    onClear: nothing,
  }),
  /<details [^>]*open="".*<summary[^>]*>Labels.*1<span[^>]*> chosen/,
  /<label[^>]*><input type="checkbox"[^>]*checked="".*Ana.*<label[^>]*><input (?![^>]*checked).*Bo/,
  "Remove the label Ana",
  ">Clear</button>",
);
for (const disabled of [true, false]) {
  check(
    make(parts.TagColorChoice, {
      name: "Color",
      value: "blue",
      disabled,
      onChange: nothing,
    }),
    disabled ? /<fieldset disabled/ : /<fieldset(?![^>]*disabled)/,
    /<legend[^>]*>Color.*aria-pressed="false".*Gray.*aria-pressed="true".*Blue/,
  );
}

check(
  make(parts.MessageFiles, { files: [file] }),
  /<a [^>]*href="\/plan".*alt="Floor plan"/,
);
check(
  make(parts.MessageFiles, { files: [{ ...pdf, gone: true }] }),
  /^(?!.*<a ).*This file is no longer here/,
);
check(
  make(parts.MessageFiles, {
    files: [{ ...pdf, type: "text/plain", name: "plan.txt" }],
  }),
  "Download",
  "plan.txt",
);
const view = { file, large: "/full", onClose: nothing };
check(
  make(parts.PictureView, view),
  /<dialog [^>]*aria-label="plan.png"/,
  "Open in a new tab",
  " Close</button>",
  'alt="Floor plan"',
);
check(
  make(parts.PictureView, { ...view, onNext: nothing }),
  /aria-disabled="true">Previous.*aria-disabled="false">Next/,
);
check(
  make(parts.PictureView, { ...view, onPrevious: nothing }),
  /aria-disabled="false">Previous.*aria-disabled="true">Next/,
);
const upload = { ...file, onRemove: nothing };
const ready = make(parts.WaitingFile, {
  ...upload,
  state: "ready",
  preview: "/small",
});
check(ready, /<img [^>]*alt=""/, "Remove plan.png");
check(
  make(parts.WaitingFiles, { children: ready }),
  '<ul class="w-waiting" aria-label="Files of this message"',
);
check(
  make(parts.WaitingFile, { ...upload, state: "uploading", done: 0.5 }),
  /<progress [^>]*aria-label="Uploading plan.png"/,
  "50%",
);
check(
  make(parts.WaitingFile, { ...upload, state: "failed", onRetry: nothing }),
  /role="alert">.*plan.png: .*The upload failed.*Try again.* with plan.png/,
);
const add = make(parts.AddFiles, { onFiles: nothing });
check(add, 'aria-label="Add files"');
check(
  make(parts.AddFiles, { onFiles: nothing, disabled: true }),
  /<button [^>]*aria-label="Add files"[^>]*disabled=""/,
);
check(make(parts.DropPlace, { children: add }), 'aria-label="Add files"');
check(
  make(parts.DropPlace, { onFiles: nothing, showDrop: true, children: add }),
  "Drop files here to add them",
  'aria-label="Add files"',
);

const keys = <T extends object>(values: T) =>
  Object.keys(values) as (keyof T)[];
for (const level of keys(parts.priorities)) {
  check(make(parts.Priority, { level }), `>${parts.priorities[level]}<`);
}
for (const state of keys(parts.runStates)) {
  const word = parts.runStates[state].word;
  check(make(parts.RunState, { state }), `>${word}<`);
  check(
    make(parts.RunHead, { agent: "Sam", number: 1, state }),
    word,
    "Sam",
    "Run 1",
  );
}
for (const state of keys(parts.connectionStates)) {
  check(
    make(parts.ConnectionState, { state }),
    `>${parts.connectionStates[state].word}<`,
  );
}
check(
  make(parts.RunFold, {
    agent: "Sam",
    number: 1,
    state: "working",
    fixed: true,
  }),
  /^(?!.*<summary).*Working/,
);
check(
  make(parts.RunResult, { facts: [], children: "Nothing changed" }),
  "Nothing changed",
);
check(
  make(parts.RunSummary, {
    name: "Sam",
    said: "",
    seen: "Stopped",
    commands: [],
  }),
  /aria-label="From the log".*Stopped/,
);
check(
  make(parts.CopyButton, { name: "Command", text: "check" }),
  /Copy<span[^>]*> the command.*role="status"/,
);
check(
  make(parts.LinesChanged, { added: 1, removed: 2 }),
  "1 line added, 2 removed",
);
for (const share of [0.1, 0.9]) {
  check(
    make(parts.RunLimit, {
      name: "Time",
      share,
      children: `${share * 10} minutes`,
    }),
    `${share * 10} minutes`,
    'aria-hidden="true"',
  );
}
check(
  make(parts.SentPart, { title: "Message", children: "Hello" }),
  /Message.*<pre[^>]*>Hello/,
);
check(
  make(parts.SentPart, {
    title: "Message",
    removed: "Removed",
    children: "Hello",
  }),
  /^(?!.*Hello).*Removed/,
);
const line = { time: "Today", children: "Check files" };
for (const kind of [
  "said",
  "ran",
  "output",
  "read",
  "changed",
  "refused",
  "note",
] as const) {
  check(
    make(parts.RunLine, { ...line, kind }),
    kind === "note" ? "Today" : new RegExp(`>${kind}<`, "i"),
    "Check files",
  );
}
const command = make(parts.RunLine, { ...line, kind: "ran", more: "Done" });
check(command, /<details.*<summary>Output<\/summary>/);
check(
  make(parts.RunLog, { name: "Run 1", children: command }),
  /role="log" aria-label="Run 1"><ol/,
);
check(
  make(parts.RunLog, { name: "Run 1", quiet: true, children: command }),
  'aria-live="off"',
);
for (const kind of [
  "searched",
  "read",
  "commented",
  "created",
  "suggested",
  "asked",
  "called",
  "refused",
] as const) {
  check(
    make(parts.AgentUse, { ...line, kind }),
    new RegExp(`>${kind}<`, "i"),
    "Check files",
  );
}
check(
  make(parts.AgentUses, {
    name: "Requests",
    children: make(parts.AgentUse, { ...line, kind: "asked" }),
  }),
  /<ul [^>]*aria-label="Requests".*<li/,
);

check(make(parts.Label, { children: "Owner" }), ">Owner<");
for (const kind of ["active", "good", "problem", "needs-you"] as const) {
  check(
    make(parts.Label, { kind, icon: "ticket", children: kind }),
    `>${kind}<`,
  );
}
check(make(parts.NeedsYouCount, { count: 0 }), /^$/);
check(make(parts.NeedsYouCount, { count: 2 }), /2<span[^>]*> waiting for you/);
const fact = make(parts.Fact, { name: "Where", children: "Shop" });
check(fact, /Where.*Shop/);
check(make(parts.Card, { children: fact }), /Where.*Shop/);
check(
  make(parts.NeedsYouCard, {
    title: "Approve",
    actions: action,
    children: fact,
  }),
  /aria-labelledby="([^"]+)".*id="\1">Approve.*Save/,
);
check(make(parts.Step, { state: "done", name: "Join" }), /Done: .*Join/);
check(make(parts.Step, { state: "later", name: "Send" }), /Later: .*Send/);
const next = make(parts.Step, { state: "next", name: "Write" });
check(next, /aria-current="step".*Next: .*Write/);
check(
  make(parts.Steps, { children: next }),
  /<ol [^>]*><li [^>]*data-number="1".*Write/,
);
const row = { href: "/shop", children: "Shop" };
check(make(parts.ListRow, row), /<a [^>]*href="\/shop">Shop/);
check(make(parts.ListRow, { ...row, current: true }), 'aria-current="page"');
check(make(parts.ListRow, { ...row, unread: true }), /Shop.*New/);
check(
  make(parts.ListRow, { ...row, unread: true, mention: true }),
  /Shop.* Mentions you/,
);
check(
  make(parts.ListRow, { ...row, quiet: true, end: "Closed" }),
  /Shop.*Closed/,
);
check(
  make(parts.SideList, { name: "Places", children: make(parts.ListRow, row) }),
  /<nav [^>]*aria-label="Places"/,
);
check(make(parts.SideHeading, { children: "Channels" }), /<h2 [^>]*>Channels/);
check(make(parts.ChannelName, { name: "shop" }), /# .*shop/);
check(
  make(parts.ChannelName, { name: "shop", private: true }),
  /shop.* Private/,
);
check(make(parts.NewLine), 'role="separator" aria-label="New messages"');
check(make(parts.MentionSign), /aria-hidden="true">@.* Mentions you/);
check(
  make(parts.Mention, { href: "/ana", children: "@Ana" }),
  /<a [^>]*href="\/ana">@Ana/,
);
for (const kind of ["me", "agent", "everyone", "gone"] as const) {
  check(
    make(parts.Mention, { kind, children: "@Sam" }),
    kind === "gone" ? /@Sam.*\(left\)/ : ">@Sam<",
  );
}
const inbox = {
  sign: make(parts.PersonSign, ana),
  who: "Ana",
  what: "wrote",
  when: "Today",
  action,
  children: "Hello",
};
const message = make(parts.InboxRow, inbox);
check(message, /Ana.*wrote.*Today.*Hello/);
check(make(parts.InboxRow, { ...inbox, done: true }), /Hello.*Done/);
check(
  make(parts.InboxList, { name: "Inbox", children: message }),
  /<ul [^>]*aria-label="Inbox".*<li/,
);
for (const kind of ["plain", "good", "problem", "warning"] as const) {
  check(
    make(parts.Note, { kind, children: "Notice" }),
    kind === "problem" ? /role="alert".*Notice/ : /^(?!.*role="alert").*Notice/,
  );
}
check(
  make(parts.EmptyState, { title: "No tickets", children: "Create one" }),
  /<h3 [^>]*>No tickets.*Create one/,
);
check(
  make(parts.ErrorState, { title: "Failed", children: "Try again" }),
  /role="alert".*Failed.*Try again/,
);
check(make(parts.Logo), hidden);
check(make(parts.Wordmark), /aria-hidden="true".*Workngn/);
check(make(parts.PersonSign, ana), hidden);
check(make(parts.AgentSign, ana), hidden);
check(make(parts.GroupSign, { count: 3 }), hidden);
check(make(parts.AgentWord), ">Agent<");
for (const name of parts.iconNames) check(make(parts.Icon, { name }), hidden);
for (const name of parts.sceneNames) {
  check(make(parts.Scene, { name }), /<img [^>]*alt=""/);
}
check(
  make(parts.Scene, { name: "empty-board", text: "No tickets" }),
  'alt="No tickets"',
);
