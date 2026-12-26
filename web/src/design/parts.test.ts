import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import {
  AgentSign,
  AgentUse,
  BoardCard,
  BoardColumn,
  Button,
  ChannelName,
  ChoiceField,
  ConnectionState,
  Disclosure,
  EmptyState,
  ErrorState,
  Field,
  GroupSign,
  Icon,
  InboxRow,
  Label,
  LinesChanged,
  ListRow,
  LoadingState,
  Logo,
  Mention,
  MoveMenu,
  mentionAt,
  NeedsYouCard,
  NeedsYouCount,
  NewLine,
  Note,
  PeopleChoice,
  PersonSign,
  PhoneBar,
  Priority,
  Question,
  RunHead,
  RunLimit,
  RunLine,
  RunLog,
  RunState,
  type RunStateName,
  runStates,
  Scene,
  SendButton,
  SentPart,
  SidePanel,
  sceneNames,
} from "./index";
import { personColor } from "./signs";

test("a button is a real button, and does not send a form by accident", () => {
  expect(draw(make(Button, { kind: "main" }, "Save"))).toBe(
    '<button type="button" class="w-button w-button-main">Save</button>',
  );
  expect(draw(make(Button, { type: "submit" }, "Send"))).toContain(
    'type="submit"',
  );
});

test("a field's name, hint and problem belong to its input", () => {
  const html = draw(
    make(Field, { label: "Email", hint: "For signing in", problem: "Missing" }),
  );
  const id = /<input[^>]* id="([^"]+)"/.exec(html)?.[1];
  expect(id).toBeTruthy();
  expect(html).toContain(`<label class="w-field-label" for="${id}">Email`);
  expect(html).toContain(`aria-describedby="${id}-hint ${id}-problem"`);
  expect(html).toContain('aria-invalid="true"');
  expect(html).toMatch(/id="[^"]+-problem" role="alert"/);
});

test("a field without a problem is not marked as wrong", () => {
  const html = draw(make(Field, { label: "Name" }));
  expect(html).not.toContain("aria-invalid");
  expect(html).not.toContain("aria-describedby");
});

test("nothing corrects what somebody types to find something", () => {
  const off = [
    'autoCorrect="off"',
    'autoCapitalize="off"',
    'spellCheck="false"',
  ];
  const people = { people: [], chosen: [], onChange: () => {} };
  for (const html of [
    draw(make(Field, { label: "Search", type: "search" })),
    draw(make(PeopleChoice, { label: "Write to", ...people })),
  ])
    for (const one of off) expect(html).toContain(one);
  // Elsewhere the correction stays as the computer has it.
  expect(draw(make(Field, { label: "Title" }))).not.toMatch(/correct|spell/i);
});

test("each state of a run has its own word and its own shape", () => {
  const states = Object.keys(runStates) as RunStateName[];
  const shapes = states.map((state) => {
    const html = draw(make(RunState, { state }));
    expect(html).toContain(runStates[state].word);
    return /<svg[^>]*>(.*)<\/svg>/.exec(html)?.[1];
  });
  expect(states).toHaveLength(8);
  expect(new Set(shapes).size).toBe(8);
});

test("the count of 'needs you' shows nothing when nothing waits", () => {
  expect(draw(make(NeedsYouCount, { count: 0 }))).toBe("");
  expect(draw(make(NeedsYouCount, { count: 3 }))).toContain("waiting for you");
});

test("the title of a card that waits can take the focus, but only if the page asks", () => {
  const card = { title: "Use version 2?", actions: null, children: null };
  const html = draw(
    make(NeedsYouCard, { ...card, titleRef: { current: null } }),
  );
  expect(html).toMatch(/<h3[^>]*tabindex="-1"[^>]*>Use version 2\?<\/h3>/);
  expect(draw(make(NeedsYouCard, card))).not.toContain("tabindex");
});

test("a person, an agent and the logo differ by shape, not by color", () => {
  const person = draw(make(PersonSign, { name: "Sam" }));
  const agent = draw(make(AgentSign, { name: "Claude" }));
  const smallAgent = draw(make(AgentSign, { name: "Claude", small: true }));
  const logo = draw(make(Logo, {}));

  expect(person).not.toContain("<svg"); // a filled square with a letter
  expect(agent).toContain('fill="none"'); // an outline
  expect(agent.match(/[lvz]/g)?.length).toBeGreaterThanOrEqual(6); // six corners
  expect(agent).not.toContain("<rect");
  expect(logo).toContain("<rect"); // a filled square with the W

  // The W of the logo is nowhere in the agent's sign.
  const w = /<path d="([^"]+)"/.exec(logo)?.[1];
  expect(w).toBeTruthy();
  expect(agent).not.toContain(w);
  expect(smallAgent).not.toContain(w);

  expect(agent).toContain(">C</text>");
  expect(smallAgent).toContain("<circle"); // too small for a letter
  expect(smallAgent).not.toContain("<text");
});

test.each([
  ["🇦🇪Ana", "🇦🇪", 1],
  ["👩🏽‍💻Bo", "👩🏽‍💻", 4],
  ["e\u0301va", "E\u0301", 2],
  ["sam", "S", 2],
  ["", "", 1],
] as const)(
  "signs keep the first character of '%s' whole",
  (name, first, color) => {
    const person = draw(make(PersonSign, { name }));
    expect(person).toContain(`w-sign-${color}`);
    expect(person).toContain(`>${first}</span>`);
    expect(draw(make(AgentSign, { name }))).toContain(`>${first}</text>`);
  },
);

test("a person keeps their color", () => {
  expect(personColor("Ana")).toBe(personColor("Ana"));
  for (const name of ["Sam", "Ana", "Bo", "Zoë", ""]) {
    expect([1, 2, 3, 4]).toContain(personColor(name));
  }
});

test("a note about a problem is read out at once, other notes are not", () => {
  type Props = Parameters<typeof Note>[0];
  const note = (kind: Props["kind"]) =>
    draw(make(Note, { kind } as Props, "Some words"));
  expect(note("problem")).toContain('role="alert"');
  expect(note("plain")).not.toContain("role=");
  expect(note("good")).not.toContain("role=");
});

test("a list row is a plain link, or the link that the product passes", () => {
  type Props = Omit<Parameters<typeof ListRow>[0], "children">;
  const Row = ListRow as (props: Props) => ReturnType<typeof ListRow>;
  expect(draw(make(Row, { href: "/a", current: true }, "A"))).toBe(
    '<a class="w-row" href="/a" aria-current="page">A</a>',
  );
  const own = (props: { href: string; className: string }) =>
    make("span", { className: props.className, "data-to": props.href });
  expect(draw(make(Row, { href: "/a", link: own }, "A"))).toBe(
    '<span class="w-row" data-to="/a"></span>',
  );
});

test("a choice field is a real select, and its name and hint belong to it", () => {
  const html = draw(
    make(
      ChoiceField,
      { label: "Colors", hint: "For this browser", defaultValue: "dark" },
      make("option", { value: "light" }, "Light"),
      make("option", { value: "dark" }, "Dark"),
    ),
  );
  const id = /<select id="([^"]+)"/.exec(html)?.[1];
  expect(id).toBeTruthy();
  expect(html).toContain(`<label class="w-field-label" for="${id}">Colors`);
  expect(html).toContain(`class="w-field-input" aria-describedby="${id}-hint"`);
  expect(html).toContain('<option value="dark" selected="">Dark</option>');
});

test("an unread row says so with a heavier name, a sign and a word", () => {
  type Props = Omit<Parameters<typeof ListRow>[0], "children">;
  const Row = ListRow as (props: Props) => ReturnType<typeof ListRow>;
  const html = draw(make(Row, { href: "/a", unread: true }, "# app"));
  expect(html).toContain('class="w-row w-row-unread"');
  expect(html).toMatch(/<span class="w-row-new"><svg[^>]*aria-hidden="true"/);
  expect(html.replace(/<[^>]+>/g, "")).toBe("# appNew"); // the word is real text
  expect(draw(make(Row, { href: "/a" }, "# app"))).not.toContain("New");
  const mention = draw(
    make(Row, { href: "/a", unread: true, mention: true }, "# app"),
  );
  expect(mention).toContain('class="w-row w-row-unread"');
  const words = [...mention.matchAll(/>([^<]+)/g)].map(([, text]) => text);
  expect(words.join("")).toBe("# app@ Mentions you"); // in place of "New"
});

test("the line before new messages has a sign and a name for screen readers", () => {
  const html = draw(make(NewLine));
  expect(html).toContain('role="separator" aria-label="New messages"');
  expect(html).toContain("<svg");
  expect(html).toContain("New</div>");
});

test("a question names itself, and the safe button comes last", () => {
  const html = draw(
    make(
      Question as (
        props: Record<string, unknown>,
      ) => ReturnType<typeof Question>,
      { text: "Remove Bo?", keep: "Keep Bo", onKeep: () => {} },
      make(Button, null, "Remove Bo"),
    ),
  );
  const id = /<fieldset class="w-question" aria-labelledby="([^"]+)"/.exec(
    html,
  )?.[1];
  expect(html).toContain(`<p id="${id}">Remove Bo?</p>`);
  expect(html.indexOf(">Remove Bo<")).toBeLessThan(html.indexOf(">Keep Bo<"));
});

test("a send button is a form with a real submit button", () => {
  const html = draw(
    make(
      SendButton as (
        props: Record<string, unknown>,
      ) => ReturnType<typeof SendButton>,
      { send: async () => ({ ok: true }), onDone: () => {}, kind: "main" },
      "Join",
    ),
  );
  expect(html).toBe(
    '<form class="w-send"><button type="submit" aria-disabled="false" class="w-button w-button-main">Join</button></form>',
  );
});

test("each connection state has its own word and its own shape", () => {
  const states = ["online", "offline", "disconnected"] as const;
  const drawn = states.map((state) => draw(make(ConnectionState, { state })));
  expect(drawn.map((html) => html.replace(/<[^>]+>/g, ""))).toEqual([
    "Online",
    "Offline",
    "Disconnected",
  ]);
  const shapes = drawn.map((html) => /<svg[^>]*>(.*)<\/svg>/.exec(html)?.[1]);
  expect(new Set(shapes).size).toBe(3);
});

test("a plain label can stand without a sign", () => {
  const Plain = Label as (
    props: Record<string, unknown>,
  ) => ReturnType<typeof Label>;
  expect(draw(make(Plain, null, "Owner"))).toBe(
    '<span class="w-label">Owner</span>',
  );
});

test("a side panel can be always open, and its title can take the focus", () => {
  type Props = Omit<Parameters<typeof SidePanel>[0], "children">;
  const Panel = SidePanel as (props: Props) => ReturnType<typeof SidePanel>;
  const open = draw(
    make(Panel, { title: "Ticket", className: "mine" }, "Text"),
  );
  expect(open).toContain('<aside class="w-panel mine" aria-label="Ticket">');
  expect(open).toContain('<h2 class="w-panel-title" tabindex="-1">Ticket</h2>');
  expect(open).not.toContain("<button");
  expect(open).toContain('<div class="w-panel-body">Text</div>');
  const closes = draw(make(Panel, { title: "Thread", onClose: () => {} }, ""));
  expect(closes).toContain(">Close</button>");
});

test("the page chooses the level of an empty state's heading", () => {
  type Props = Omit<Parameters<typeof EmptyState>[0], "children">;
  const Empty = EmptyState as (props: Props) => ReturnType<typeof EmptyState>;
  const Broken = ErrorState as (props: Props) => ReturnType<typeof ErrorState>;
  expect(draw(make(Empty, { title: "Nothing yet" }, "Write."))).toContain(
    '<h3 class="w-state-title">Nothing yet</h3>',
  );
  expect(
    draw(make(Empty, { title: "Nothing yet", level: 2 }, "Write.")),
  ).toContain('<h2 class="w-state-title">Nothing yet</h2>');
  expect(
    draw(make(Broken, { title: "Not loaded", level: 2 }, "Try again.")),
  ).toContain('<h2 class="w-state-title">Not loaded</h2>');
});

test("empty, broken and loading can all stand on the left, below a page's title", () => {
  type Props = Omit<Parameters<typeof EmptyState>[0], "children">;
  const left = { title: "Skills", align: "left" as const };
  for (const part of [EmptyState, ErrorState, LoadingState]) {
    const Part = part as (props: Props) => ReturnType<typeof EmptyState>;
    expect(draw(make(Part, left, "Text"))).toContain("w-state w-state-left");
  }
});

test("the lock of a private channel is its own shape, with a closed body", () => {
  const lock = draw(make(Icon, { name: "private" }));
  expect(lock).not.toBe(draw(make(Icon, { name: "channel" })));
  expect(lock).toContain('fill="currentColor"');
  expect(lock).toContain('aria-hidden="true"');
});

test("a button that takes something away says so by its look", () => {
  expect(draw(make(Button, { kind: "danger" }, "Remove Bo"))).toBe(
    '<button type="button" class="w-button w-button-danger">Remove Bo</button>',
  );
});

test("a line that opens is a details, with its name as the summary", () => {
  const html = draw(
    make(Disclosure, { name: "Channel settings", open: true }, "x"),
  );
  expect(html).toMatch(
    /^<details open="" class="w-details"><summary class="w-details-name"><span class="w-details-sign"><svg.*<\/svg><\/span>Channel settings<\/summary><div class="w-details-body">x<\/div><\/details>$/,
  );
});

test("a side panel has a place under its title that stays in view", () => {
  type Props = Omit<Parameters<typeof SidePanel>[0], "children">;
  const Panel = SidePanel as (props: Props) => ReturnType<typeof SidePanel>;
  const html = draw(make(Panel, { title: "Thread", top: "Summary" }, "Text"));
  expect(html).toContain(
    '</header><div class="w-panel-top">Summary</div><div class="w-panel-body">',
  );
  expect(draw(make(Panel, { title: "Thread" }, "Text"))).not.toContain(
    "w-panel-top",
  );
});

test("a choice of people names its field, its list and every button", () => {
  const people = [
    { id: "1", name: "Ana" },
    { id: "2", name: "Bo" },
    { id: "3", name: "Claude", agent: true, note: "Agent" },
  ];
  const nothing = () => {};
  const html = draw(
    make(PeopleChoice, {
      label: "Write to",
      people,
      chosen: people.slice(0, 1),
      onChange: nothing,
      startText: "",
    }),
  );
  expect(html).toMatch(/<label class="w-field-label" for="([^"]+)">Write to/);
  expect(html).toContain('role="combobox"');
  expect(html).toContain('aria-expanded="false"');
  expect(html).toContain('aria-label="Write to: chosen"');
  expect(html).toContain('aria-label="Remove Ana"');
  expect(html).toContain('role="status">1 of 7 chosen.</p>');

  const open = draw(
    make(PeopleChoice, {
      label: "Write to",
      people,
      chosen: people.slice(0, 1),
      onChange: nothing,
      startText: "o",
    }),
  );
  // Ana is chosen already, and Claude has no "o".
  expect(open.match(/role="option"/g)).toHaveLength(1);
  expect(open).toContain('aria-expanded="true"');
  expect(open).toMatch(/aria-activedescendant="([^"]+)"/);
  expect(open).toContain('aria-selected="true"');
  expect(open).toContain("1 of 7 chosen. 1 to choose from.");

  const full = draw(
    make(PeopleChoice, {
      label: "Write to",
      people,
      chosen: people.slice(0, 2),
      onChange: nothing,
      most: 2,
      startText: "c",
    }),
  );
  expect(full).not.toContain('role="option"');
  expect(full).toContain("2 is the most. Remove somebody to choose another.");
});

test("a row in the inbox says who did what where, and when it is done", () => {
  type Props = Omit<Parameters<typeof InboxRow>[0], "children">;
  const Row = InboxRow as (props: Props) => ReturnType<typeof InboxRow>;
  const row = {
    sign: make(PersonSign, { name: "Bo" }),
    who: "Bo",
    what: "mentioned you",
    where: make("a", { href: "#general" }, "#general"),
    when: "09:31",
    action: make(Button, null, "Done"),
  };
  const html = draw(make(Row, row, "Lunch?"));
  expect(html).toContain('<li class="w-inbox-row">');
  expect(html).toContain(
    '<span class="w-inbox-who">Bo</span> mentioned you in <a href="#general">#general</a></span> <span class="w-inbox-when">09:31</span>',
  );
  expect(html).not.toContain("w-label");

  const done = draw(make(Row, { ...row, done: true }, "Lunch?"));
  expect(done).toContain('<li class="w-inbox-row w-inbox-done">');
  // The word and a sign say it, not the quieter color alone.
  expect(done).toMatch(/w-label w-label-good"><svg[^>]*>.*<\/svg>Done/);
});

test("a group has its own sign, and a closed direct message is a quiet row", () => {
  expect(draw(make(GroupSign, { count: 3, small: true }))).toBe(
    '<span class="w-sign w-sign-group w-sign-small" aria-hidden="true">3</span>',
  );
  expect(draw(make(GroupSign, { count: 12 }))).toContain(">9+<");
  type Props = Omit<Parameters<typeof ListRow>[0], "children">;
  const Row = ListRow as (props: Props) => ReturnType<typeof ListRow>;
  const html = draw(
    make(Row, { href: "#dana", quiet: true, end: "Closed" }, "Dana"),
  );
  expect(html).toContain('class="w-row w-row-quiet"');
  expect(html).toContain('<span class="w-row-end">Closed</span>');
});

test("a mention says by more than color whom it means", () => {
  type Props = Omit<Parameters<typeof Mention>[0], "children">;
  const Name = Mention as (props: Props) => ReturnType<typeof Mention>;
  expect(draw(make(Name, null, "@Bo"))).toBe(
    '<span class="w-mention">@Bo</span>',
  );
  expect(draw(make(Name, { kind: "me", href: "#ana" }, "@Ana"))).toBe(
    '<a class="w-mention w-mention-me" href="#ana">@Ana</a>',
  );
  expect(draw(make(Name, { kind: "gone" }, "@Dana"))).toBe(
    '<span class="w-mention w-mention-gone">@Dana<span class="w-hidden-text"> (left)</span></span>',
  );
});

test("a name starts after an @ that begins a word", () => {
  expect(mentionAt("hi @bo", 6)).toEqual({ start: 3, word: "bo" });
  expect(mentionAt("@", 1)).toEqual({ start: 0, word: "" });
  expect(mentionAt("hi @bo there", 6)).toEqual({ start: 3, word: "bo" });
  expect(mentionAt("line\n@c", 7)).toEqual({ start: 5, word: "c" });
  expect(mentionAt("ana@example.com", 15)).toBeUndefined();
  expect(mentionAt("hi @bo there", 12)).toBeUndefined();
  expect(mentionAt("hi @bo ", 7)).toBeUndefined();
});

test("the head of a run names the agent, the run and its state in words", () => {
  const html = draw(
    make(RunHead, {
      agent: "Claude",
      number: 2,
      state: "waiting",
      detail: "for 3 min",
      reason: "It waits because the computer is offline.",
    }),
  );
  expect(html).toContain('<span class="w-run-agent">Claude</span>');
  expect(html).toContain(">Agent<");
  expect(html).toContain('<span class="w-run-number">Run 2</span>');
  expect(html).toMatch(/Waiting<\/span><span class="w-run-detail">for 3 min/);
  expect(html).toContain(
    '<p class="w-run-reason">It waits because the computer is offline.</p>',
  );
  expect(html).not.toContain("w-run-actions");
});

test("a limit says in words what its bar shows", () => {
  type Props = Omit<Parameters<typeof RunLimit>[0], "children">;
  const Limit = RunLimit as (props: Props) => ReturnType<typeof RunLimit>;
  const html = draw(make(Limit, { name: "Time", share: 0.25 }, "15 of 60 min"));
  expect(html).toContain('<span class="w-limit-text">15 of 60 min</span>');
  expect(html).toContain(
    '<span class="w-limit-bar" aria-hidden="true"><span style="width:25%">',
  );
  const near = draw(make(Limit, { name: "Cost", share: 3 }, "US$12 of US$10"));
  expect(near).toContain("w-limit-near");
  expect(near).toContain("width:100%");
});

test("each kind of log line has its word, and a refused one its sign", () => {
  type Props = Omit<Parameters<typeof RunLine>[0], "children">;
  const Line = RunLine as (props: Props) => ReturnType<typeof RunLine>;
  const line = (props: Props, text: string) => draw(make(Line, props, text));
  expect(line({ kind: "ran", time: "14:04" }, "go test")).toBe(
    '<li class="w-log-line w-log-ran"><span class="w-log-time">14:04</span><span class="w-log-kind">Ran</span><span class="w-log-what"><code>go test</code></span></li>',
  );
  // What the agent said and our own notes are text, not code.
  expect(line({ kind: "said", time: "14:03" }, "I fix it")).toContain(
    'Said</span><span class="w-log-what">I fix it</span>',
  );
  expect(line({ kind: "note", time: "14:02" }, "Made a copy")).toContain(
    '<span class="w-log-kind"></span><span class="w-log-what">Made a copy',
  );
  expect(line({ kind: "refused", time: "14:05" }, "curl")).toMatch(
    /<span class="w-log-kind"><svg[^>]*>.*<\/svg>Refused<\/span>/,
  );
  const more = line({ kind: "ran", time: "14:04", more: "<b>FAIL</b>" }, "x");
  // The output is plain text, whatever it holds.
  expect(more).toContain(
    '<details class="w-log-more"><summary>Output</summary><pre class="w-log-output">&lt;b&gt;FAIL&lt;/b&gt;</pre></details>',
  );

  type LogProps = Omit<Parameters<typeof RunLog>[0], "children">;
  const Log = RunLog as (props: LogProps) => ReturnType<typeof RunLog>;
  expect(draw(make(Log, { name: "Log of run 1" }, null))).toBe(
    '<div class="w-log" role="log" aria-label="Log of run 1"><ol class="w-log-lines"></ol></div>',
  );
});

test("what an agent did in the workspace is plain text, with its result", () => {
  type Props = Omit<Parameters<typeof AgentUse>[0], "children">;
  const Use = AgentUse as (props: Props) => ReturnType<typeof AgentUse>;
  const use = (props: Props, text: string) => draw(make(Use, props, text));
  expect(
    use({ kind: "searched", time: "14:03", result: "8 found" }, "<b>login</b>"),
  ).toBe(
    '<li class="w-log-line w-log-searched"><span class="w-log-time">14:03</span><span class="w-log-kind">Searched</span><span class="w-log-what">&lt;b&gt;login&lt;/b&gt;<span class="w-log-result">8 found</span></span></li>',
  );
  expect(use({ kind: "refused", time: "14:05" }, "a search")).toMatch(
    /<svg[^>]*>.*<\/svg>Refused<\/span>/,
  );
});

test("changed lines are told apart by their signs, and read out in words", () => {
  const html = draw(make(LinesChanged, { added: 3, removed: 1 }));
  expect(html).toContain('aria-hidden="true">+3</span>');
  expect(html).toContain('aria-hidden="true">−1</span>');
  expect(html).toContain("3 lines added, 1 removed");
  const one = draw(make(LinesChanged, { added: 1, removed: 0 }));
  expect(one).toContain("1 line added, 0 removed");
});

test("a piece of the sent text is plain text, or says that it was removed", () => {
  const html = draw(
    make(
      SentPart,
      { title: "Message", by: "Ana, 09:12", level: 4 },
      "<i>Hi</i>",
    ),
  );
  expect(html).toContain('<h4 class="w-sent-title">Message</h4>');
  expect(html).toContain(
    '<pre class="w-sent-text">&lt;i&gt;Hi&lt;/i&gt;</pre>',
  );
  const gone = draw(
    make(SentPart, { title: "Message", removed: "This message was deleted." }),
  );
  expect(gone).toContain(
    '<p class="w-sent-removed">This message was deleted.</p>',
  );
  expect(gone).not.toContain("<pre");
});

test("a question can say what to know before answering", () => {
  type Props = Omit<Parameters<typeof Question>[0], "children">;
  const Ask = Question as (props: Props) => ReturnType<typeof Question>;
  const html = draw(
    make(
      Ask,
      {
        text: "Start?",
        detail: "It costs money.",
        keep: "Cancel",
        onKeep() {},
      },
      make(Button, { kind: "main" }, "Start"),
    ),
  );
  const detail = html.match(/aria-describedby="([^"]+)"/)?.[1];
  expect(html).toContain(
    `<div class="w-question-detail" id="${detail}">It costs money.</div><div class="w-buttons">`,
  );
  expect(html).toMatch(/Start<\/button><button[^>]*>Cancel<\/button>/);
});

test("the bar on a phone says where I am, and what its button opens", () => {
  const bar = { place: "general", menuId: "menu", onMenu() {} };
  const closed = draw(make(PhoneBar, { ...bar, open: false, waiting: 2 }));
  expect(closed).toContain('<span class="w-phone-place">general</span>');
  expect(closed).toMatch(
    /<button type="button" aria-expanded="false" aria-controls="menu" class="w-button">Menu<span class="w-needs-count">2<span class="w-hidden-text"> waiting for you<\/span><\/span><\/button>/,
  );
  const open = draw(make(PhoneBar, { ...bar, open: true, phoneOnly: true }));
  expect(open).toContain('class="w-phone-bar w-phone-only"');
  expect(open).toContain('aria-expanded="true"');
  expect(open).not.toContain("w-needs-count");
  const fresh = draw(make(PhoneBar, { ...bar, open: false, unread: true }));
  expect(fresh).toMatch(/<span class="w-row-new">.*New<\/span><\/button>/);
  expect(closed).not.toContain("w-row-new");
});

test("two people with the same name are told apart by their note", () => {
  const twins = [
    { id: "1", name: "Sam", note: "sam@example.com" },
    { id: "2", name: "Sam", note: "s@example.org" },
  ];
  const html = draw(
    make(PeopleChoice, {
      label: "Write to",
      people: twins,
      chosen: twins.slice(0, 1),
      onChange() {},
      startText: "s",
    }),
  );
  expect(html).toContain('aria-label="Remove Sam, sam@example.com"');
  expect(html).toContain(
    'Sam<span class="w-people-note">sam@example.com</span><button',
  );
  expect(html).toContain(
    'Sam<span class="w-people-note">s@example.org</span></li>',
  );
});

test("a column names itself, counts its cards, and says when it is empty", () => {
  const empty = draw(make(BoardColumn, { name: "Todo", count: 0 }));
  expect(empty).toMatch(/<section class="w-column" aria-labelledby="([^"]+)">/);
  expect(empty).toMatch(/<h3 class="w-column-name" id="[^"]+">Todo<\/h3>/);
  expect(empty).toContain('0<span class="w-hidden-text"> tickets</span>');
  expect(empty).toContain('<p class="w-column-empty">No tickets</p>');
  const one = draw(
    make(
      BoardColumn,
      { name: "Done", count: 1, shown: true, older: "More" },
      "x",
    ),
  );
  expect(one).toContain('class="w-column w-column-shown"');
  expect(one).toContain('1<span class="w-hidden-text"> ticket</span>');
  expect(one).toContain('<ol class="w-column-cards">x</ol>');
  expect(one).toContain('<div class="w-column-older">More</div>');
});

test("a card links to its ticket, and says in words what happens to it", () => {
  const card = { number: "APP-12", title: "Login fails", href: "/t/12" };
  const rest = draw(make(BoardCard, { ...card, draggable: true, tabIndex: 0 }));
  expect(rest).toContain('<li draggable="true" tabindex="0" class="w-ticket">');
  expect(rest).toContain(
    '<a class="w-ticket-title" href="/t/12">Login fails</a>',
  );
  expect(rest).toContain('<span class="w-ticket-nobody">Nobody</span>');
  expect(rest).not.toContain("w-ticket-state");

  expect(draw(make(BoardCard, { ...card, state: "picked" }))).toMatch(
    /class="w-ticket w-ticket-picked".*<\/svg>Picked up<\/p>/,
  );
  const saving = draw(make(BoardCard, { ...card, state: "saving" }));
  expect(saving).toContain('aria-busy="true"');
  expect(saving).toMatch(/<\/svg>Saving<\/p>/);
  const back = draw(
    make(BoardCard, { ...card, state: "back", problem: "Bo moved it." }),
  );
  expect(back).toMatch(/<\/svg>Not moved<\/p>/);
  expect(back).toContain(
    '<p class="w-ticket-problem" role="alert">Bo moved it.</p>',
  );
});

test("each priority has its word, and its own drawing", () => {
  const drawn = (["low", "medium", "high", "urgent"] as const).map((level) =>
    draw(make(Priority, { level })),
  );
  expect(
    new Set(drawn.map((html) => html.replace(/>[A-Za-z]+</, "><"))).size,
  ).toBe(4);
  expect(drawn[3]).toMatch(/<\/svg>Urgent<\/span>$/);
  expect(draw(make(Priority, { level: "none" }))).toBe(
    '<span class="w-priority w-priority-none">No priority</span>',
  );
});

test("the Move menu names its card, its groups, and what can't be chosen", () => {
  const groups = [
    { name: "To another column", choices: [{ id: "done", name: "Done" }] },
    {
      name: "In this column",
      choices: [{ id: "up", name: "Up", disabled: true }],
    },
  ];
  const menu = { card: "APP-12", groups, onMove() {} };
  const closed = draw(make(MoveMenu, menu));
  expect(closed).toMatch(
    /aria-expanded="false"[^>]*><span class="w-move-word">Move<span class="w-hidden-text"> APP-12<\/span><\/span><svg.*<\/svg><\/button>/,
  );
  expect(closed).not.toContain("w-move-list");
  const open = draw(make(MoveMenu, { ...menu, startOpen: true }));
  expect(open).toContain('aria-expanded="true"');
  expect(open).toContain('<div role="group" aria-label="To another column">');
  expect(open).toContain(
    '<button type="button" class="w-move-choice">Done</button>',
  );
  expect(open).toContain(
    '<button type="button" class="w-move-choice" aria-disabled="true">Up</button>',
  );
});

test("a painted scene has its size, a frame, and no text when it only decorates", () => {
  expect(sceneNames.length).toBeGreaterThan(0);
  for (const name of sceneNames) {
    const html = draw(make(Scene, { name }));
    expect(html).toMatch(
      /<img class="w-scene" src="[^"]+\.webp" width="\d+" height="\d+" alt="" decoding="async"\/>$/,
    );
  }
  expect(
    draw(make(Scene, { name: "room-at-dusk", size: "tall", wideOnly: true })),
  ).toContain('class="w-scene w-scene-tall w-scene-wide-only"');
});

test("a channel's name has a sign in front, and reads as before", () => {
  const open = draw(make(ChannelName, { name: "general" }));
  expect(open.replace(/<svg.*?<\/svg>/, "")).toBe(
    '<span class="w-channel-name"><span><span class="w-hidden-text"># </span>general</span></span>',
  );
  const closed = draw(make(ChannelName, { name: "plans", private: true }));
  expect(closed).toContain('<span class="w-hidden-text"> Private</span>');
  expect(open).not.toBe(closed.replace("plans", "general"));
});

test("a shared problem describes a field alongside its hint", () => {
  const html = draw(
    make(Field, {
      label: "Email",
      hint: "For signing in",
      problemId: "failed",
    }),
  );
  const id = /<input[^>]* id="([^"]+)"/.exec(html)?.[1];
  expect(html).toContain(`aria-describedby="${id}-hint failed"`);
  expect(html).toContain('aria-invalid="true"');
  type Props = Parameters<typeof Note>[0];
  const note = make(Note, { kind: "problem", id: "failed" } as Props, "Retry");
  expect(draw(note)).toContain('id="failed"');
});

test("columns directly under the page title have second-level headings", () => {
  const html = draw(make(BoardColumn, { name: "Todo", count: 0, level: 2 }));
  expect(html).toMatch(/<h2 class="w-column-name" id="[^"]+">Todo<\/h2>/);
});
