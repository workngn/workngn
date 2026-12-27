// The app's own window. It asks the app, and the app answers by calling show().
const ask = (request, content) =>
  window.__TAURI_INTERNALS__.invoke(request, content);
const one = (id) => document.getElementById(id);

function say(problem) {
  tell("problem", problem ?? "");
  one("address").setAttribute("aria-invalid", problem ? "true" : "false");
}

// Each view owns its requests. An answer from a previous visit must not
// clear a pending request or show an error on the new page.
let pending = new Set();
let revision = 0;
function once(request, content, problem, action = content?.what ?? request) {
  const current = pending;
  const sent = revision;
  if (current.has(action)) return;
  current.add(action);
  ask(request, content).then(
    () => current.delete(action),
    (message) => {
      current.delete(action);
      if (sent === revision && problem) problem(message);
    },
  );
}

let shown = "";
function enter(part) {
  one("menu-problem").hidden = true;
  revision++;
  if (shown !== part) pending = new Set();
  shown = part;
}

// Replacing even identical text in a live region can make it speak again.
function tell(id, text) {
  const part = one(id);
  if (part.textContent === (text ?? "")) return;
  part.textContent = text ?? "";
  moved = performance.now();
}

// Whoever aimed at one row must not press another that has just come to its place. So right after something
// moved, a click in a list does nothing. The keyboard stays on its row, unless that row is gone.
const settles = 600; // milliseconds
let moved = -settles;
let jumped = -settles;
for (const id of [
  "s-servers",
  "f-list",
  "s-lines",
  "o-list",
  "b-mine",
  "b-others",
]) {
  let early = false;
  one(id).addEventListener("pointerdown", () => {
    early = performance.now() - moved < settles;
  });
  one(id).addEventListener(
    "click",
    (event) => {
      const byKey = event.detail === 0;
      if (byKey ? performance.now() - jumped < settles : early) {
        event.preventDefault();
        event.stopPropagation();
      }
    },
    true,
  );
  // A key that is still held would press the button in the next row too.
  one(id).addEventListener("keydown", (event) => {
    if (event.repeat && event.key === "Enter") event.preventDefault();
  });
}

function replaceIfChanged(list, rows) {
  if (
    rows.length !== list.children.length ||
    rows.some(
      (row, i) =>
        row.place !== list.children[i].place ||
        !row.isEqualNode(list.children[i]),
    )
  ) {
    list.replaceChildren(...rows);
    moved = performance.now();
  }
}

// Keep actions bound to their original rows. Never give a pressed button
// another target just because a different item now occupies its place.
function refresh(page, ...groups) {
  const focused = document.activeElement;
  const old = groups.flatMap(([list]) => [...list.children]);
  const buttons = (row) => [...row.querySelectorAll("button")];
  const index = old.findIndex((row) => buttons(row).includes(focused));
  const next = [];
  for (const [list, rows] of groups) {
    replaceIfChanged(list, rows);
    next.push(...list.children);
  }
  if (index < 0 || shown !== page || next.includes(old[index])) return;
  const match = (row) => next.find((item) => item.place === row.place);
  const current = match(old[index]);
  const action = (button) =>
    (button.place ?? button.textContent) ===
    (focused.place ?? focused.textContent);
  let target = current && buttons(current).find(action);
  if (!target) jumped = performance.now();
  // If several rows vanished together, follow the next surviving one.
  const following = current
    ? next.slice(next.indexOf(current) + 1)
    : old
        .slice(index + 1)
        .map(match)
        .filter(Boolean);
  for (const row of following) {
    if (target) break;
    const choices = buttons(row);
    target = choices.find(action) ?? choices[0];
  }
  if (target) target.focus({ preventScroll: true });
  else document.querySelector(`#${page} h1`).focus();
}

function show(view) {
  // Refresh the list behind a local question without changing its target.
  if (shown === "restore" && view.page === "backups")
    return backups(view.backups);
  if (
    shown === "untool" &&
    view.page === "coding" &&
    !["working", "question"].includes(view.coding?.state)
  )
    return coding(view.coding);
  // Asking is a part of its own, so that its buttons never appear where others were.
  const asks = view.page === "computer" && view.computer.state === "question";
  const allows = view.page === "folders" && view.folders.state === "question";
  const rule =
    view.page === "folders" &&
    ["rules", "risks", "limits"].includes(view.folders.state);
  const part = asks
    ? "question"
    : allows
      ? "allow"
      : rule
        ? view.folders.state
        : view.page === "key" && view.key.state !== "form"
          ? "working"
          : view.page === "service"
            ? { form: "service", question: "trust" }[view.service.state] ||
              "working"
            : view.page === "coding"
              ? { question: "tool", working: "working" }[view.coding?.state] ||
                "coding"
              : view.page === "local"
                ? view.local.step
                : view.page;
  const before = shown;
  const entering = before !== part || one(part).hidden;
  const focused = document.activeElement;
  if (entering) moved = performance.now();
  enter(part);
  // Another question or form is on the page now, so a press on the one before doesn't count.
  if (
    (part === "tool" && asked.number !== view.coding.number) ||
    (allows && view.folders.number !== asked.number) ||
    (rule && view.folders.number !== (part === "risks" ? asked.number : form))
  )
    pending = new Set();

  for (const page of [
    "places",
    "servers",
    "name",
    "starting",
    "fault",
    "choose",
    "looking",
    "unreachable",
    "shortcut",
    "question",
    "computer",
    "folders",
    "allow",
    "forbid",
    "rules",
    "risks",
    "limits",
    "quit",
    "setup",
    "key",
    "working",
    "unkey",
    "updates",
    "backups",
    "restore",
    "forgotten",
    "service",
    "trust",
    "unservice",
    "coding",
    "tool",
    "untool",
  ])
    one(page).hidden = page !== part;
  if (part !== "key") one("y-key").value = "";
  for (const place of document.querySelectorAll(".address"))
    place.textContent = view.address;
  if (part === "places") places(view);
  if (part === "servers") servers(view);
  if (view.page === "local") local(view.local, before);
  if (view.page === "choose") {
    one("back").hidden = !view.back;
    say(view.problem);
    if (before !== "choose") {
      one("address").value = view.address;
      one("address").focus();
      one("address").select();
    }
  }
  if (part === "looking") document.querySelector("#looking h1").focus();
  if (view.page === "shortcut") {
    write(view.shortcut);
    one("off").hidden = !view.shortcut;
    one("keys").focus();
  }
  if (asks) question(view.computer);
  else if (part === "computer") computer(view.computer);
  if (part !== "rules" && part !== "risks") currentRules = undefined;
  if (part !== "limits") currentLimits = undefined;
  if (allows) allow(view.folders);
  else if (part === "folders") folders(view.folders);
  if (part === "rules") rules(view.folders);
  if (part === "risks") risks(view.folders);
  if (part === "limits") limits(view.folders);
  if (part === "setup") setup(view.setup);
  if (part === "key") key(view.key);
  if (part === "service") service(view.service);
  if (part === "trust") trust(view.service);
  if (part === "coding") coding(view.coding);
  else if (before === "coding" || before === "untool") codexControls();
  if (part === "tool") tool(view.coding);
  if (part === "working")
    toolProgress(view.page === "coding" ? view.coding : undefined);
  if (part === "quit") quit(view.computer, before);
  if (part === "updates") updates(view.updates, before);
  if (view.page === "backups") backups(view.backups);
  if (
    ["servers", "folders", "setup", "coding", "backups"].includes(part) &&
    (entering || focused?.hidden)
  )
    document.querySelector(`#${part} h1`).focus();
  if (view.page === "forgotten") forgotten(view.forgotten, before);
  if (view.page === "unreachable") {
    one("reason").textContent = view.problem ?? "";
    // Only a click leads there. Otherwise, it would look as if all messages were gone.
    one("use-here").hidden = view.here !== "yes";
    one("use-here").textContent = view.opens
      ? "Open the one on this computer"
      : "Use Workngn on this computer";
    document.querySelector("#unreachable h1").focus();
  }
}

one("choose").addEventListener("submit", (event) => {
  event.preventDefault();
  say();
  once("own_open", { address: one("address").value }, say);
});
for (const id of ["again", "p-again"])
  one(id).addEventListener("click", () => once("own_again"));

// Where the person wants to use Workngn. One click on the first button is enough. The app sets "opens" if a workspace on
// this computer was open before, and an address if nothing answers there any more.
function places({ here, opens, apart, address }) {
  const possible = here === "yes";
  one("p-first").hidden = !possible;
  one("p-later").hidden = possible;
  one("p-here").textContent = opens
    ? "Open your workspace on this computer"
    : "Use it on this computer";
  one("p-what").textContent = opens
    ? "It keeps everything on this computer, for you alone."
    : `For you alone, to try it or to stay. Everything is kept here. No account anywhere else.${apart ? ` ${apart} keeps its own data, and an older version may not be able to open what a newer one has saved.` : ""}`;
  one("p-team").classList.toggle("w-button-main", !possible);
  one("p-gone").hidden = !address;
  one("p-title").focus();
}
const useHere = () => once("own_place", { here: true });
one("p-here").addEventListener("click", useHere);
one("use-here").addEventListener("click", useHere);
one("p-team").addEventListener("click", () =>
  once("own_place", { here: false }),
);
// The servers that this person has opened, and Workngn on this computer. The buttons say the address too, for those who
// hear them.
function servers({ servers: known, here, opens, uses_here: usesHere }) {
  tell("s-wrong", "");
  const fails = (problem) => tell("s-wrong", problem);
  const row = (name, note, open, forget) => {
    const item = document.createElement("li");
    item.place = name;
    const about = document.createElement("div");
    const title = line("address", name);
    title.dir = "auto";
    about.append(title);
    if (note) about.append(line("w-quiet", note));
    const buttons = line("w-buttons", "", "div");
    const add = (words, act, quiet) => {
      const button = line(
        quiet ? "w-button w-button-quiet" : "w-button",
        words,
        "button",
      );
      button.type = "button";
      button.setAttribute("aria-label", `${words} ${name}`);
      button.addEventListener("click", act);
      buttons.append(button);
    };
    if (forget) add("Remove", forget, true);
    add("Open", open);
    item.append(about, buttons);
    return item;
  };
  const now = "You use this one now.";
  const rows = known.map(({ address, current }) =>
    row(
      address,
      current && now,
      () => once("own_open", { address }, fails),
      current ? undefined : () => once("own_forget_server", { address }, fails),
    ),
  );
  const alone = opens ? "For you alone." : "For you alone. Not set up yet.";
  if (here === "yes")
    rows.unshift(row("This computer", usesHere ? now : alone, useHere));
  refresh("servers", [one("s-servers"), rows]);
  one("s-stays").hidden = !known.some(({ current }) => !current);
}
one("s-other").addEventListener("click", () =>
  once("own_place", { here: false }),
);
const faults = {
  diskFull: [
    "Not enough space on this computer",
    "Workngn can't save anything now. Free some space, then try again.",
  ],
  noRights: [
    "Workngn can't open its folder",
    "Your account on this computer may not read or change something in the folder where Workngn keeps your data. Allow both in Finder, with Get Info under Sharing & Permissions, then try again.",
  ],
  portsTaken: [
    "Another program is in the way",
    "Workngn may be open in another account on this Mac. If so, ask that person to quit Workngn there before you try again. Another program may also be using the address Workngn needs. Quit programs you don't need, then try again.",
  ],
  agentsWork: [
    "A runner is connected on this computer",
    "The first start has to wait until it has stopped. Quit other Workngn apps, and stop a runner in a terminal with Ctrl+C. Then try again.",
  ],
  tooNew: [
    "This app is too old for your data",
    "A newer version has saved it. Update this app to open it again.",
  ],
  broken: [
    "Workngn can't open your data",
    "Something in its folder is damaged. Leave the folder as it is, so that it can still be repaired.",
  ],
  busy: [
    "Workngn is still saving",
    "This takes longer than usual. Wait a moment, then try again.",
  ],
  signIn: [
    "Your workspace didn't let you in",
    "It runs on this computer, but opening it for you didn't work. Try again.",
  ],
  notOpened: [
    "The backup wasn't opened",
    "Your workspace is as it was before.",
  ],
  noAnswer: [
    "Your workspace doesn't answer",
    "It runs on this computer, but the page didn't open. Try again. If that doesn't help, quit Workngn and open it again.",
  ],
  ended: [
    "Your workspace has stopped",
    "The part of Workngn that keeps your data ended by itself. Try again to start it.",
  ],
};
function local(now, before) {
  const { step, first, updating, opening, problem, reason, text } = now;
  if (step === "name") {
    named(problem);
    // The same view can come twice, and must not disturb whoever is typing.
    if (before !== "name") one("n-name").focus();
  }
  if (step === "starting") {
    const [title, how] = opening
      ? [
          "Opening the backup…",
          "Workngn saves what is there now first. With a lot of data, this can take 10 minutes. Leave Workngn open.",
        ]
      : updating
        ? [
            "Updating your data…",
            "This version of Workngn saves some things in a new way. With a lot of data, this can take 10 minutes. Leave Workngn open.",
          ]
        : first
          ? [
              "Getting your workspace ready…",
              "The first time can take half a minute. You can change your name later: click it in the menu.",
            ]
          : ["Opening your workspace…", ""];
    one("g-title").textContent = title;
    one("g-text").textContent = how;
    one("g-text").hidden = !how;
    one("g-title").focus();
  }
  if (step === "fault") {
    const [title, what] = faults[reason] ?? [
      "Your workspace didn't start",
      "Try again. If that doesn't help, restart this computer.",
    ];
    one("t-title").textContent = title;
    one("t-text").textContent = what;
    one("t-more").textContent = text;
    one("t-more").hidden = !text;
    one("t-update").hidden = reason !== "tooNew";
    one("t-again").hidden = reason === "tooNew";
    one("t-again").textContent =
      reason === "notOpened" ? "Open your workspace" : "Try again";
    one("t-back").hidden = reason === "notOpened";
    one("t-title").focus();
  }
}
function named(problem) {
  tell("n-problem", problem ?? "");
  one("n-name").setAttribute("aria-invalid", problem ? "true" : "false");
}
one("name").addEventListener("submit", (event) => {
  event.preventDefault();
  named();
  once("own_name", { name: one("n-name").value }, named);
});
for (const id of ["back", "n-back", "t-back"])
  one(id).addEventListener("click", () => once("own_places"));
one("t-again").addEventListener("click", useHere);
one("t-update").addEventListener("click", () =>
  once("own_updates", { what: "show" }),
);
one("change").addEventListener("click", () => once("own_change"));

// The shortcut. The page only writes down the keys, and the app decides whether they are allowed.
let keys = null;
const held = {
  ctrlKey: "Control",
  altKey: "Alt",
  shiftKey: "Shift",
  metaKey: "Super",
};
const mac = navigator.platform.startsWith("Mac");
const pc = navigator.platform.startsWith("Win");
if (!mac)
  one("keys-hint").textContent =
    `These keys bring Workngn to the front, whatever program you are in. Hold at least two of Control, Alt, Shift and ${pc ? "the Windows key" : "Super"}.`;
const names = {
  ...(mac && { Alt: "Option", Super: "Command" }),
  ...(pc && { Super: "Windows" }),
  ArrowUp: "Up",
  ArrowDown: "Down",
  ArrowLeft: "Left",
  ArrowRight: "Right",
};
const readable = (keys) =>
  keys
    .split("+")
    .map((key) => names[key] ?? key.replace(/^(Key|Digit)/, ""))
    .join(" + ");

function write(chosen, problem) {
  keys = chosen;
  one("keys").value = chosen ? readable(chosen) : "";
  one("keys-problem").textContent = problem ?? "";
  one("keys").setAttribute("aria-invalid", problem ? "true" : "false");
}
one("keys").addEventListener("keydown", (event) => {
  const modifiers = Object.keys(held).filter((name) => event[name]);
  // Tab and Enter alone keep their usual meaning.
  if (
    modifiers.length === 0 ||
    event.key === "Tab" ||
    /^(Control|Alt|Shift|Meta)/.test(event.code)
  )
    return;
  event.preventDefault();
  write([...modifiers.map((name) => held[name]), event.code].join("+"));
});
one("shortcut").addEventListener("submit", (event) => {
  event.preventDefault();
  if (keys) saveShortcut(keys);
  else write(null, "Press the keys that you want to use.");
});
function saveShortcut(chosen) {
  const sent = keys;
  once("own_shortcut", { keys: chosen }, (problem) => {
    if (keys === sent) write(keys, problem);
  });
}
one("off").addEventListener("click", () => saveShortcut(null));

// This computer. Names come from other people, so they are only ever set as text.
const states = {
  "": ["Looking at this computer…", ""],
  none: [
    "This computer isn't connected",
    "To connect it, open Computers in your workspace. Agents can then work here, in folders that you allow.",
  ],
  connecting: ["Connecting this computer…", ""],
  online: [
    "This computer is online",
    "It stays online while the app is open, also when you close the workspace's window.",
  ],
  waiting: [
    "Waiting for the other runner",
    "The last agent's work is still being saved, or the runner is open in a terminal. The app keeps trying.",
  ],
  offline: ["No connection to the server", "The app keeps trying."],
  stopped: ["This computer is offline", ""],
  unsupported: [
    "This computer isn't connected",
    "This version of the app can't connect it yet.",
  ],
};
const asked = { number: 0, since: 0 };
const careful = [
  "yes",
  "a-yes",
  "r-yes",
  "k-yes",
  "x-yes",
  "d-yes",
  "t-yes",
  "n-yes",
  "m-yes",
  "e-yes",
  "l-save",
  "restore-yes",
];
/** The window can appear right under a click that was meant for something else. So a yes waits a second. */
function wait() {
  asked.since = performance.now();
  for (const yes of careful) one(yes).setAttribute("aria-disabled", "true");
  setTimeout(() => {
    if (performance.now() - asked.since < 1000) return;
    for (const yes of careful) one(yes).removeAttribute("aria-disabled");
  }, 1010);
}
addEventListener("focus", wait);
function question(now) {
  for (const name of ["server", "workspace", "email", "name"])
    one(`q-${name}`).textContent = now[name];
  // Whoever uses Workngn alone on their own computer can be without an address.
  one("q-email").parentElement.hidden = !now.email;
  one("q-what").textContent = now.email ? "email address" : "name";
  asked.number = now.number;
  wait();
  document.querySelector("#question h1").focus();
}
const working = ({ work, preparing }) =>
  preparing
    ? `Preparing the project for ${work.join(", ")}.`
    : `${work.length === 1 ? "An agent is" : "Agents are"} working on ${work.join(", ")}.`;
function quit(now, before) {
  const agents = now.work.length === 1 ? "agent" : "agents";
  const busy = now.work.length > 0;
  const stop = now.preparing ? "Stop preparation" : `Stop the ${agents}`;
  const title = busy ? `${stop} and quit?` : "Quit Workngn?";
  one("x-text").textContent = now.preparing
    ? `${working(now)} If you quit, preparation stops.`
    : busy
      ? `${working(now)} If you quit, the work stops. What is done so far is kept.`
      : "No agent is working any more.";
  one("x-yes").textContent = now.preparing
    ? "Stop preparation and quit"
    : busy
      ? `Stop ${agents} and quit`
      : "Quit";
  wait();
  if (before === "quit" && one("x-title").textContent === title) return;
  one("x-title").textContent = title;
  one("x-title").focus();
}
function computer(now) {
  const [title, text] = states[now.state];
  tell("c-state", title);
  const work = now.work.length ? working(now) : "";
  one("c-text").textContent =
    work && now.state === "offline" && now.text
      ? `${work} ${now.text}`
      : work || now.text || text;
  one("c-text").hidden = !one("c-text").textContent;
  one("c-failure").textContent = now.preparation_failure || "";
  one("c-failure").hidden = !now.preparation_failure;
  one("c-facts").hidden = !now.computer;
  for (const name of ["server", "workspace", "computer"])
    one(`c-${name}`).textContent = now[name];
  one("online").hidden = now.state !== "stopped";
  one("c-folders").hidden = !now.computer;
}
one("yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    ask("own_answer", { number: asked.number, yes: true });
});
one("no").addEventListener("click", () =>
  ask("own_answer", { number: asked.number, yes: false }),
);
one("x-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000) once("own_quit", { yes: true });
});
one("x-no").addEventListener("click", () => once("own_quit", { yes: false }));
one("online").addEventListener("click", () => ask("own_online"));

// Updates of the app itself.
function updates(now, before) {
  const next = now.version ? `Workngn ${now.version}` : "A new version";
  const have = `You have ${now.now}.`;
  const [title, text] = {
    off: [`Workngn ${now.now}`, "This build of the app doesn't update itself."],
    idle: [
      `Workngn ${now.now}`,
      "The app hasn't looked for a new version yet.",
    ],
    looking: ["Looking for a new version…", have],
    newest: ["You have the newest version", `It's Workngn ${now.now}.`],
    nonews: [`Workngn ${now.now}`, "There is no news of another version."],
    ready: [
      `${next} is ready`,
      now.preparing
        ? "Preparing the project. You can update when the run has finished."
        : now.working
          ? "An agent is working. You can update when it has finished."
          : `${have} Nothing is installed before you restart the app here.`,
    ],
    move: [
      `${next} is there`,
      `${have} The app can't update itself here. Quit it, move it to your Applications folder and open it there.`,
    ],
    byhand: [
      `${next} is there`,
      `${have} The app can't install it on this computer by itself. Download it from our website.`,
    ],
    unreachable: [
      "Couldn't look for a new version",
      `${have} It goes on working. workngn.ai didn't answer as expected, so try again later.`,
    ],
    refused: [
      "The new version was refused",
      `${have} It goes on working. The file that arrived was damaged, or Workngn didn't sign it. Nothing was installed.`,
    ],
  }[now.state];
  const focused = document.activeElement;
  tell("v-title", title);
  one("v-text").textContent = text;
  one("v-restart").hidden = now.state !== "ready" || now.working;
  one("v-page").hidden = now.state !== "byhand";
  one("v-look").hidden = ["off", "ready"].includes(now.state);
  one("v-look").setAttribute("aria-disabled", now.state === "looking");
  one("v-switch").hidden = now.state === "off";
  one("v-self").checked = now.byItself;
  if (before !== "updates" || focused?.hidden) one("v-title").focus();
}
for (const [id, what] of [
  ["v-look", "look"],
  ["v-restart", "restart"],
  ["v-page", "page"],
])
  one(id).addEventListener("click", () => {
    if (one(id).getAttribute("aria-disabled") !== "true")
      once("own_updates", { what }, menuProblem);
  });
// The app's own short words, such as "not possible now", aren't made for people.
const forPeople = (problem) =>
  String(problem).startsWith("not ")
    ? "One moment. Then try it again."
    : problem;

function menuProblem(problem) {
  one("menu-problem").textContent = forPeople(problem);
  one("menu-problem").hidden = false;
}
one("v-self").addEventListener("change", () => {
  const box = one("v-self");
  if (pending.has("on") || pending.has("off")) {
    box.checked = !box.checked;
    return;
  }
  const checked = box.checked;
  once("own_updates", { what: checked ? "on" : "off" }, (problem) => {
    box.checked = !checked;
    menuProblem(problem);
  });
});

// The folders for agents. The app chooses the folder and asks. This page only shows it.
const make = (kind, looks, ...inside) => {
  const element = document.createElement(kind);
  element.className = looks;
  element.append(...inside);
  return element;
};
/** Each part stands on its own. Otherwise, Hebrew or Arabic names next to each other could swap places. */
const path = (parts) => parts.flatMap((part) => ["/", make("bdi", "", part)]);
/** People in a sentence: “Ana”, “Bo” and “Chen”. The quotes matter, because anybody can be called "nobody else". */
const sentence = (people) =>
  people.flatMap((name, i) => [
    i === 0 ? "" : i === people.length - 1 ? " and " : ", ",
    "“",
    make("bdi", "", name),
    "”",
  ]);
function button(text, looks, click) {
  const element = make("button", `w-button ${looks}`, text);
  element.type = "button";
  element.addEventListener("click", click);
  return element;
}

// Back can still leave an edit if the request to check it never answers.
function send(id, request, content) {
  const back = content?.limits === null || content?.rules === null;
  const failed = (problem) => {
    const place = one(id);
    place.textContent = forPeople(problem);
    place.hidden = false;
    moved = performance.now();
    place.scrollIntoView({ block: "center" });
  };
  once(request, content, failed, back ? "back" : request);
}

function folders(now) {
  const listed = now.state === "list";
  tell(
    "f-text",
    now.state === "working"
      ? "One moment…"
      : listed && !now.list.length && !now.text
        ? "You don't see any projects yet. Create one in your workspace first."
        : now.text,
  );
  one("f-text").hidden = !one("f-text").textContent;
  one("f-about").hidden = !listed || !now.list.length;
  tell("f-workspace", now.workspace);
  tell("f-server", now.server);
  one("f-again").hidden = now.state !== "failed";
  one("f-back").hidden = now.state === "working";
  one("f-limits").hidden = !listed;
  refresh("folders", [
    one("f-list"),
    now.list.map((entry) => {
      const title = make("strong", "", make("bdi", "", entry.project));
      const row = make(
        "li",
        "w-card",
        make("p", "", title, ` (${entry.prefix})`),
      );
      if (entry.folder.length) {
        const place = make("p", "path", ...path(entry.folder));
        place.dir = "ltr";
        row.append(place);
      } else if (!entry.allowed)
        row.append(make("p", "w-quiet", "No folder yet"));
      if (entry.problem)
        row.append(make("p", "", `Not used now. ${entry.problem}`));
      const choose = button(
        entry.allowed ? "Choose another folder…" : "Choose folder…",
        "",
        () => send("f-text", "own_choose", { prefix: entry.prefix }),
      );
      choose.place = "choose";
      const buttons = make("div", "w-buttons", choose);
      if (entry.allowed)
        buttons.append(
          button("Rules…", "", () =>
            send("f-text", "own_rules", { prefix: entry.prefix }),
          ),
          button("Remove folder…", "", () => remove(entry)),
        );
      for (const each of buttons.children)
        each.setAttribute(
          "aria-label",
          `${each.textContent.replace("…", "")} for ${entry.project} (${entry.prefix})`,
        );
      row.append(buttons);
      row.place = entry.prefix;
      return row;
    }),
  ]);
}
/** What agents need on this computer, and what to do about each problem. */
function setup(now) {
  // The first view comes a moment before the check has begun.
  const { state, good, text, lines, tools, note } = now ?? {
    state: "looking",
    lines: [],
  };
  tell("s-note", note ?? "");
  one("s-note").hidden = !note;
  tell(
    "s-text",
    state === "looking"
      ? "Looking for Git and Claude Code…"
      : state === "failed"
        ? text
        : good
          ? "This computer has the programs that agents need."
          : "Agents can't work on this computer yet.",
  );
  one("s-again").setAttribute("aria-disabled", String(state === "looking"));
  one("s-coding").hidden = !tools;
  // The main button is what helps now: going on if everything is there, checking again if not.
  one("s-again").classList.toggle("w-button-main", !good);
  one("s-back").classList.toggle("w-button-main", Boolean(good));
  const rows = lines.map((line) => {
    const row = make(
      "p",
      "w-fact",
      make(
        "span",
        "w-fact-name",
        line.name,
        line.word
          ? make("span", "w-label", line.word)
          : line.good
            ? make("span", "w-label w-label-good", "Ready")
            : make("span", "w-label w-label-problem", "Not ready"),
      ),
      make("span", "path", line.text),
    );
    if (line.can.length)
      return make(
        "div",
        "problem",
        row,
        make("div", "w-buttons", ...line.can.map((what) => offer(what))),
      );
    if (!line.help) return row;
    const open = button("Open instructions", "", () =>
      send("s-text", "own_help", { what: line.help }),
    );
    open.setAttribute("aria-label", `Open instructions for ${line.name}`);
    return make("div", "problem", row, open);
  });
  rows.forEach((row, i) => {
    const { name, help, can } = lines[i];
    row.place = JSON.stringify([name, help, can]);
  });
  refresh("setup", [one("s-lines"), rows]);
}
// The API keys. One is only ever in its field, until it is sent or the window shows something else.
const offers = {
  add: ["Add key", () => ask("own_key", { whose: "claudeCode" })],
  replace: ["Replace key", () => ask("own_key", { whose: "claudeCode" })],
  delete: ["Delete key…", () => askBeforeKey("claudeCode")],
  addKimi: ["Add key", () => ask("own_key", { whose: "kimi" }), "Kimi"],
  replaceKimi: ["Replace key", () => ask("own_key", { whose: "kimi" }), "Kimi"],
  deleteKimi: ["Delete key…", () => askBeforeKey("kimi"), "Kimi"],
  addOpenai: ["Add OpenAI key", () => ask("own_key", { whose: "openai" })],
  addGoogle: ["Add Google key", () => ask("own_key", { whose: "google" })],
  replaceOpenai: [
    "Replace with OpenAI key",
    () => ask("own_key", { whose: "openai" }),
  ],
  replaceGoogle: [
    "Replace with Google key",
    () => ask("own_key", { whose: "google" }),
  ],
  // Both companies share one place, so either word deletes what lies there.
  deleteOpenCode: ["Delete key…", () => askBeforeKey("openai"), "OpenCode"],
  choose: ["Choose AI service", () => ask("own_service")],
  change: ["Change AI service", () => ask("own_service")],
  remove: ["Remove AI service…", () => askBefore("unservice")],
};
function offer(what) {
  const [text, click, tool] = offers[what];
  const made = button(text, "", async () => {
    try {
      await click();
    } catch (problem) {
      keep(problem);
    }
  });
  if (tool) made.setAttribute("aria-label", `${text} (${tool})`); // the same words stand there twice
  return made;
}
/** Back from the question to the programs, perhaps with the reason why something didn't work. */
function keep(problem = "") {
  for (const question of ["unkey", "unservice"]) one(question).hidden = true;
  one("setup").hidden = false;
  one("s-note").textContent = problem;
  one("s-note").hidden = !problem;
  document.querySelector("#setup h1").focus();
}
function askBefore(question) {
  one("setup").hidden = true;
  one(question).hidden = false;
  wait(); // a double click must not say yes
  document.querySelector(`#${question} h1`).focus();
}
const owners = {
  claudeCode: ["Claude Code", "Anthropic"],
  kimi: ["Kimi", "Moonshot AI"],
  openai: ["OpenCode", "OpenAI"],
  google: ["OpenCode", "Google"],
};
let deleting = "";
function askBeforeKey(whose) {
  const [tool, company] = owners[whose];
  deleting = whose;
  one("d-title").textContent = `Delete the API key for ${tool}?`;
  one("d-text").textContent =
    tool === "OpenCode"
      ? "Agents can't start new work with a model of OpenAI or Google on this computer without a key. A model on this computer needs none. The key still works at its company until you delete it there too."
      : `Agents can't start new work with ${tool} on this computer without a key. The key still works at ${company} until you delete it there too.`;
  askBefore("unkey");
}
let keyForm = 0;
function key({ number, whose, saved, text, problem }) {
  if (keyForm === number) return; // as for the rules
  keyForm = number;
  const [tool, company] = owners[whose];
  one("y-title").textContent =
    tool === "OpenCode"
      ? `${saved ? "Replace the saved key with" : "Add"} your ${company} key for ${tool}`
      : `${saved ? "Replace" : "Add"} your API key for ${tool}`;
  one("y-text").textContent = text;
  one("y-key").value = "";
  keyProblem(problem);
  one("y-key").focus();
}
function keyProblem(problem) {
  one("y-problem").textContent = problem;
  one("y-key").setAttribute("aria-invalid", problem ? "true" : "false");
}
one("key").addEventListener("submit", (event) => {
  event.preventDefault();
  const typed = one("y-key").value.trim();
  if (!typed) return keyProblem("Paste your API key first.");
  one("y-key").value = "";
  ask("own_save_key", { number: keyForm, key: typed });
});
one("y-back").addEventListener("click", () => {
  one("y-key").value = "";
  ask("own_save_key", { number: keyForm, key: null });
});
one("d-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    ask("own_delete_key", { whose: deleting }).catch(keep);
});
one("d-no").addEventListener("click", () => keep());
// Backups of Workngn on this computer. The server says which there are and which of them open.
if (!mac) one("b-file").textContent = "Show folder";
const reasons = {
  saved: "Saved by you",
  update: "Before an update",
  back: "Before you went back to an older version",
  opening: "Before you opened another backup",
};
const time = (made, exact = false) =>
  new Date(made).toLocaleString("en", {
    dateStyle: "medium",
    timeStyle: exact ? "medium" : "short",
  });
const bytes = (size) =>
  size < 1e6
    ? `${Math.ceil(size / 1000)} kB`
    : size < 1e9
      ? `${(size / 1e6).toFixed(1)} MB`
      : `${(size / 1e9).toFixed(1)} GB`;
const holds = ({ size, files }) =>
  `${bytes(size)}, ${files === 1 ? "1 uploaded file" : `${files} uploaded files`}`;
function line(kind, text, name = "p") {
  const made = document.createElement(name);
  made.className = kind;
  made.textContent = text;
  return made;
}
let toOpen = "";
// What a backup doesn't hold because it was gone from this computer already. Nobody may count on it.
const lacks = ({ missing }) =>
  missing === 1
    ? "1 uploaded file isn't in it. It was already missing on this computer."
    : `${missing} uploaded files aren't in it. They were already missing on this computer.`;
function backups(now) {
  const { runs, kept, list, saving, saved, reason, text } = now;
  tell("b-save", saving ? "Saving…" : "Save a backup");
  one("b-save").setAttribute("aria-disabled", saving || !runs);
  one("b-file").hidden = !saved && !list?.length;
  const result = one("b-result");
  let message;
  let looks = "";
  if (saved) {
    looks = `w-note w-note-${saved.missing ? "warning" : "good"}`;
    const what = document.createElement("div");
    what.append(line("", `Backup saved: ${holds(saved)}.`));
    if (saved.missing)
      what.append(
        line(
          "",
          `${lacks(saved)} An older backup may still have ${saved.missing === 1 ? "it" : "them"}.`,
        ),
      );
    what.append(line("path", saved.path));
    message = what;
  } else if (reason) {
    looks = "w-note w-note-problem";
    const why =
      reason === "diskFull"
        ? "There isn't enough space on this computer. "
        : "";
    message = line("", `No backup was saved. ${why}${text}`);
  } else if (!runs) {
    message = line("w-quiet", "Your workspace isn't open yet. Open it first.");
  }
  if (result.className !== looks) result.className = looks;
  replaceIfChanged(result, message ? [message] : []);
  one("b-loading").hidden = !runs || Boolean(list);
  tell(
    "b-rule",
    `Workngn saves one before it changes your data. Only the newest ${kept} from before an update stay, and the newest ${kept} from before going back to an older version.`,
  );
  const mine = (list ?? []).filter((one) => one.why === "saved");
  const others = (list ?? []).filter((one) => one.why !== "saved");
  tell(
    "b-stay",
    `${mine.length ? "" : "None yet. "}Workngn never deletes these. They stay until you delete the file.`,
  );
  refresh(
    "backups",
    [document.querySelector("#b-mine ul"), mine.map((one) => row(one, list))],
    [
      document.querySelector("#b-others ul"),
      others.map((one) => row(one, list)),
    ],
  );
  one("b-mine").hidden = !list;
  one("b-others").hidden = !others.length;
}
function row(backup, list) {
  // Two of the same minute need their seconds, or nobody knows which one is which.
  const same = list.filter((b) => time(b.made) === time(backup.made));
  const which = time(backup.made, same.length > 1);
  const item = document.createElement("li");
  item.place = backup.name;
  const about = document.createElement("div");
  about.append(line("", which, "strong"));
  if (backup.why !== "saved")
    about.append(line("", reasons[backup.why] ?? "Saved by Workngn"));
  about.append(
    line(
      "w-quiet",
      backup.opens
        ? holds(backup)
        : backup.newer
          ? "Only a newer version of Workngn can open it."
          : "This file is damaged and can't be opened.",
    ),
  );
  if (backup.missing) about.append(line("w-quiet", lacks(backup)));
  item.append(about);
  if (backup.opens) {
    const open = line("w-button", "Open…", "button");
    open.type = "button";
    open.setAttribute("aria-label", `Open the backup of ${which}…`);
    open.addEventListener("click", () => {
      toOpen = backup.name;
      one("restore-text").textContent =
        `Your workspace goes back to ${which}. Everything written since then is gone from it.`;
      one("restore-problem").textContent = "";
      one("backups").hidden = true;
      one("restore").hidden = false;
      enter("restore");
      wait();
      one("restore-no").focus();
    });
    item.append(open);
  }
  return item;
}
one("b-save").addEventListener("click", () => {
  if (one("b-save").getAttribute("aria-disabled") === "true") return;
  once("own_backups", { what: "save" }, backupProblem);
});
function backupProblem(problem) {
  one("b-result").className = "w-note w-note-problem";
  one("b-result").replaceChildren(line("", problem));
  moved = performance.now();
}
one("b-file").addEventListener("click", () =>
  once("own_backups", { what: "file" }, menuProblem),
);
one("restore-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    once("own_open_backup", { name: toOpen }, (problem) => {
      one("restore-problem").textContent = problem;
    });
});
one("restore-no").addEventListener("click", () => {
  one("restore").hidden = true;
  one("backups").hidden = false;
  enter("backups");
  document.querySelector("#backups h1").focus();
});

// Somebody forgot the password of their Workngn on this computer. The answer opens in the workspace's window.
function forgotten({ busy, problem, nobody }, before) {
  for (const id of ["lost-open", "lost-new"])
    one(id).setAttribute("aria-disabled", busy);
  one("lost-problem").textContent = problem;
  for (const id of ["lost-text", "lost-open", "lost-new", "lost-hint"])
    one(id).hidden = nobody;
  if (before !== "forgotten" || nobody)
    document.querySelector("#forgotten h1").focus();
}
for (const [id, what] of [
  ["lost-open", "open"],
  ["lost-new", "password"],
])
  one(id).addEventListener("click", () => {
    if (one(id).getAttribute("aria-disabled") === "true") return;
    ask("own_forgotten", { what }).catch((problem) => {
      one("lost-problem").textContent = problem;
    });
  });

// The AI service of OpenCode. The runner checks what is typed here, and names the risks.
let serviceForm = 0;
function service({ number, service: now, problem, company, note }) {
  if (serviceForm === number) return; // as for the rules
  serviceForm = number;
  const wrong =
    problem && !company && (problem.includes("model") ? "model" : "address");
  for (const name of ["address", "model"]) {
    one(`v-${name}`).value = now[name];
    one(`v-${name}`).setAttribute("aria-invalid", String(wrong === name));
  }
  one("v-problem").textContent = problem;
  one("v-note").textContent = note;
  one("v-note").hidden = !note;
  one("v-key").hidden = !company;
  if (company) one("v-key").textContent = `Add ${owners[company][1]} key`;
  one("v-go").classList.toggle("w-button-main", !company); // what helps now is the key
  one(company ? "v-key" : note ? "v-go" : `v-${wrong || "address"}`).focus();
}
one("v-key").addEventListener("click", () =>
  ask("own_service_key", { number: serviceForm }).catch((problem) => {
    one("v-problem").textContent = problem;
  }),
);
one("service").addEventListener("submit", (event) => {
  event.preventDefault();
  const typed = {};
  for (const name of ["address", "model"]) typed[name] = one(`v-${name}`).value;
  ask("own_typed_service", { number: serviceForm, service: typed });
});
one("v-back").addEventListener("click", () =>
  ask("own_typed_service", { number: serviceForm, service: null }),
);
function trust({ number, service: now, answers, risks }) {
  for (const name of ["address", "model"])
    one(`t-${name}`).textContent = now[name];
  one("t-silent").hidden = answers !== false; // without an answer, nobody tried
  one("t-risks").replaceChildren(...risks.map((risk) => make("li", "", risk)));
  asked.number = number;
  wait();
  scrollTo(0, 0);
  document.querySelector("#trust h1").focus();
}
one("t-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    ask("own_save_service", { number: asked.number, yes: true });
});
one("t-no").addEventListener("click", () =>
  ask("own_save_service", { number: asked.number, yes: false }),
);
one("n-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    ask("own_remove_service").catch(keep);
});
one("n-no").addEventListener("click", () => keep());
// The coding tools that agents may use here. The runner decides what is possible, asks, and saves each yes.
function coding(now) {
  // The first view comes a moment before the runner has begun to look.
  const { state, text, list, others } = now ?? {
    state: "looking",
    list: [],
    others: [],
  };
  tell(
    "o-text",
    [text, state === "looking" ? "Looking for AI programs…" : ""]
      .filter(Boolean)
      .join(" "),
  );
  one("o-text").hidden = !one("o-text").textContent;
  refresh("coding", [one("o-list"), list.map(toolRow)]);
  one("o-list").hidden = !list.length;
  codexControls(state === "list" ? list : []);
  one("o-others").hidden = !others.length;
  replaceIfChanged(
    document.querySelector("#o-others ul"),
    others.map((words) => make("li", "", words)),
  );
  const more = list.filter((one) => one.ready && !one.connected).length > 1;
  one("o-all").hidden = !more;
  one("o-again").setAttribute("aria-disabled", String(state === "looking"));
  one("o-back").classList.toggle("w-button-main", !more);
}
function toolRow(now) {
  const { name, version, problem, connected, ready } = now;
  const looks = connected && !problem ? "w-label w-label-good" : "w-label";
  const row = make(
    "li",
    "",
    make(
      "p",
      "w-fact",
      make(
        "span",
        "w-fact-name",
        name,
        make("span", looks, connected ? "Connected" : "Not connected"),
      ),
      make(
        "span",
        "path",
        [version && `Version ${version}`, problem].filter(Boolean).join(". "),
      ),
    ),
  );
  row.place = now.tool;
  if (!connected && !ready) return row; // the words above say why
  const change = connected
    ? button("Disconnect…", "", () => untool(now))
    : button("Connect…", "", () => connectTool(now.tool));
  change.setAttribute(
    "aria-label",
    `${connected ? "Disconnect" : "Connect"} ${name}`,
  );
  row.append(change);
  return row;
}
const connectTool = (tool) => once("own_connect_tool", { tool }, keepTools);
// Keep the field outside the refreshed rows so a new list doesn't replace
// what the owner is typing. Drop it as soon as approval is unavailable.
function codexControls(list = []) {
  const codex = list.find(
    (item) =>
      item.tool === "codex" &&
      item.connected === true &&
      item.codexApproval === true,
  );
  const focused = document.activeElement;
  const ready = codex?.ready === true;
  one("o-codex").hidden = !codex;
  one("o-approval").hidden = !ready;
  if (!ready) {
    one("o-ticket").value = "";
    ticketProblem("");
  }
  const lostFocus =
    (!codex && focused === one("o-forget")) ||
    (!ready && [one("o-ticket"), one("o-approve")].includes(focused));
  if (lostFocus && shown === "coding") document.querySelector("#coding h1").focus();
}
function ticketProblem(problem) {
  one("o-ticket-problem").textContent = problem;
  one("o-ticket").setAttribute("aria-invalid", String(!!problem));
}
// Match the runner's ticket number exactly. Never shorten or correct a target.
const ticketNumber = /^[A-Z][A-Z0-9]{0,19}-[1-9][0-9]{0,18}$/;
one("o-ticket").addEventListener("input", () => ticketProblem(""));
one("o-codex").addEventListener("submit", (event) => {
  event.preventDefault();
  if (shown !== "coding" || one("o-approval").hidden) return;
  const ticket = one("o-ticket").value;
  if (!ticketNumber.test(ticket)) {
    ticketProblem("Use uppercase letters and a number without leading zeros, like APP-1.");
    one("o-ticket").focus();
    return;
  }
  once("own_codex", { action: "approve", ticket }, menuProblem);
});
one("o-forget").addEventListener("click", () => {
  if (shown === "coding" && !one("o-codex").hidden)
    once("own_codex", { action: "forget", ticket: "" }, menuProblem);
});
function toolProgress({ action, ticket } = {}) {
  const signingIn = action === "approve" && ticketNumber.test(ticket);
  tell(
    "working-title",
    signingIn
      ? `Checking your Codex sign-in for ${ticket}…`
      : action === "forget"
        ? "Forgetting the Codex sign-in…"
        : "One moment…",
  );
  one("working-hint").hidden = !signingIn;
}
/** Back to the list, perhaps with the reason why something didn't work. */
function keepTools(problem = "") {
  enter("coding");
  one("untool").hidden = true;
  one("coding").hidden = false;
  if (problem) {
    one("o-text").textContent = problem;
    one("o-text").hidden = false;
  }
  document.querySelector("#coding h1").focus();
}
let leaving = "";
function untool({ tool, name }) {
  enter("untool");
  leaving = tool;
  one("e-title").textContent = `Disconnect ${name}?`;
  one("coding").hidden = true;
  one("untool").hidden = false;
  wait(); // a double click must not say yes
  one("e-title").focus();
}
one("e-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    once("own_disconnect_tool", { tool: leaving }, keepTools);
});
one("e-no").addEventListener("click", () => keepTools());
one("o-all").addEventListener("click", () => connectTool(null));
for (const id of ["s-coding", "o-again"])
  one(id).addEventListener("click", () => {
    if (one(id).getAttribute("aria-disabled") !== "true")
      once("own_coding", undefined, menuProblem);
  });
one("o-back").addEventListener("click", () =>
  once("own_setup", undefined, menuProblem),
);
function toolLabels(name, action, ticket) {
  if (!action && !ticket)
    return {
      title: `May agents on this computer use ${name}?`,
      no: "Don't connect",
      yes: `Connect ${name}`,
    };
  if (name === "Codex" && action === "approve" && ticketNumber.test(ticket))
    return {
      title: `Approve ${ticket} for Codex?`,
      no: "Cancel",
      yes: `Approve ${ticket}`,
    };
  if (name === "Codex" && action === "forget" && ticket === "")
    return {
      title: "Forget the Codex sign-in?",
      no: "Keep sign-in",
      yes: "Forget sign-in",
    };
  return { title: "Can't confirm this request", no: "Cancel", yes: "" };
}
function tool({ number, question: now, risks, action, ticket }) {
  const { title, no, yes } = toolLabels(now.name, action, ticket);
  one("m-title").textContent = title;
  one("m-version").textContent = `Version ${now.version}`;
  one("m-version").hidden = !now.version;
  one("m-problem").textContent = now.problem;
  one("m-problem").hidden = !now.problem;
  one("m-risks").replaceChildren(...risks.map((risk) => make("li", "", risk)));
  one("m-no").textContent = no;
  one("m-yes").textContent = yes;
  one("m-yes").hidden = !yes;
  one("m-yes").classList.toggle("w-button-main", action !== "forget");
  one("m-no").classList.toggle("w-button-main", action === "forget");
  asked.number = number;
  wait();
  scrollTo(0, 0);
  one("m-title").focus();
}
one("m-yes").addEventListener("click", () => {
  if (!one("m-yes").hidden && performance.now() - asked.since > 1000)
    once("own_answer_tool", { number: asked.number, yes: true }, menuProblem);
});
one("m-no").addEventListener("click", () =>
  once("own_answer_tool", { number: asked.number, yes: false }, menuProblem),
);
function allow({ number, question: now }) {
  for (const name of ["project", "prefix", "workspace", "server", "name"])
    one(`a-${name}`).textContent = now[name];
  one("a-folder").replaceChildren(...path(now.folder));
  one("a-problem").textContent = "";
  one("a-replace").hidden = !now.instead.length;
  one("a-before").hidden = !now.instead.length;
  one("a-instead").replaceChildren(...path(now.instead));
  one("a-people").replaceChildren(
    ...(now.people.length
      ? [
          "Besides you, ",
          ...sentence(now.people),
          " can use an agent on this computer, and so can work with this folder.",
        ]
      : [
          "Nobody else can use an agent on this computer now. If you share one, they can work with this folder too.",
        ]),
  );
  asked.number = number;
  wait();
  scrollTo(0, 0);
  document.querySelector("#allow h1").focus();
}
function remove(entry) {
  one("r-project").textContent = `${entry.project} (${entry.prefix})`;
  one("r-folder").replaceChildren(
    ...(entry.folder.length ? path(entry.folder) : [entry.problem]),
  );
  revision++;
  pending = new Set();
  one("r-problem").textContent = "";
  one("r-yes").onclick = () => {
    if (performance.now() - asked.since > 1000)
      send("r-problem", "own_forbid", { prefix: entry.prefix });
  };
  one("folders").hidden = true;
  one("forbid").hidden = false;
  wait();
  document.querySelector("#forbid h1").focus();
}
// The rules of a project. The runner suggests and checks them, and it names the risks.
const texts = ["from", "prepare", "commands", "read", "websites"];
// The runner says which of these tools it can start. Only then does the form ask for them.
const tools = ["codex", "openCode", "kimi"];
const ticks = ["show", "approve", ...tools];
const project = ({ project: name, prefix }) => [
  make("strong", "", make("bdi", "", name)),
  ` (${prefix})`,
];
// The runner names the field in its refusal. Never judge the value here.
function refusal(prefix, names, wrong, problem) {
  const message = one(prefix + "-problem");
  message.textContent = problem;
  for (const name of names) {
    const field = one(prefix + "-" + name);
    field.setAttribute("aria-invalid", String(name === wrong));
    field.setAttribute(
      "aria-describedby",
      field.id + "-hint" + (name === wrong ? " " + message.id : ""),
    );
  }
  if (wrong) {
    const field = one(prefix + "-" + wrong);
    field.parentElement.append(message);
    field.focus();
  } else {
    one(prefix + "-back").parentElement.before(message);
  }
  if (problem) message.scrollIntoView({ block: "center" });
}

const labels = {
  from: "Starts from",
  prepare: "Prepare with",
  commands: "Commands",
  read: "May also read",
  websites: "Websites",
};
// The runner's words for a rule that is empty.
const nothing = {
  from: "the branch that is open in the project",
  prepare: "nothing",
  commands: "none added",
  read: "nothing",
  websites: "none",
};
let currentRules;
let form = 0;
function rules({ number, form: now }) {
  // The same view can come twice, and must not undo what the person is typing.
  if (form === number) return;
  form = number;
  // Back and a refusal bring the draft again. Only the first form and the runner's list of changes say what
  // counts now.
  const first = !currentRules;
  if (first) {
    currentRules = new Map();
    if (!now.suggested && !now.problem && !now.news)
      for (const name of texts)
        currentRules.set(labels[name], now.typed[name] || nothing[name]);
  }
  for (const line of now.changed) currentRules.set(line.name, line.value);
  one("u-about").replaceChildren(
    "For ",
    ...project(now),
    now.suggested
      ? ". There are no rules yet. An agent can change files in its copy, but it can't run the project's tests. This is a suggestion, which doesn't count yet."
      : first && !now.news && !now.problem
        ? ". These rules count now."
        : ".",
  );
  one("u-news").hidden = !now.news;
  one("u-news-text").textContent = now.news;
  one("u-changed").replaceChildren(
    ...now.changed.map((line) =>
      make(
        "p",
        "w-fact",
        make("span", "w-fact-name", line.name),
        make("bdi", "path", line.value),
      ),
    ),
  );
  one("u-left").hidden = !now.left.length;
  one("u-left").replaceChildren(
    "An agent can't read these folders any more, so they are left out: ",
    ...now.left.flatMap((folder, i) => [
      i ? ", " : "",
      make("bdi", "", folder),
    ]),
  );
  for (const name of texts) one(`u-${name}`).value = now.typed[name];
  for (const name of ticks) one(`u-${name}`).checked = !!now.typed[name];
  for (const name of tools)
    one(`u-${name}-tick`).hidden = !now.offers.includes(name);
  const wrong = texts.find((name) =>
    now.problem.startsWith(labels[name] + ": "),
  );
  refusal("u", texts, wrong, now.problem);
  const counts = wrong && currentRules.get(labels[wrong]);
  if (counts)
    one("u-problem").replaceChildren(
      make(
        "span", // one part, because the line sets its parts side by side
        "",
        now.problem + " Nothing was saved. What counts now: ",
        make("bdi", "", counts),
      ),
    );
  if (now.problem) return;
  scrollTo(0, 0);
  document.querySelector("#rules h1").focus();
}
one("rules").addEventListener("submit", (event) => {
  event.preventDefault();
  const typed = {};
  for (const name of texts) typed[name] = one(`u-${name}`).value;
  for (const name of ticks) typed[name] = one(`u-${name}`).checked;
  send("u-problem", "own_typed", { number: form, rules: typed });
});
one("u-back").addEventListener("click", () =>
  send("u-problem", "own_typed", { number: form, rules: null }),
);
/** Every choice in full, and right below it what a yes to it exposes. The button to save comes after all of them. */
function risks({ number, form: now }) {
  one("k-problem").textContent = "";
  one("k-about").replaceChildren("For ", ...project(now));
  one("k-list").replaceChildren(
    ...now.lines.map((line) => {
      const value = make("bdi", "path", line.value);
      const fact = make(
        "p",
        "w-fact",
        make("span", "w-fact-name", line.name),
        value,
      );
      return make(
        "div",
        "",
        fact,
        ...(line.risk ? [make("p", "", line.risk)] : []),
      );
    }),
  );
  one("k-all").replaceChildren(
    ...now.risks.map((risk) => make("li", "", risk)),
  );
  asked.number = number;
  wait();
  scrollTo(0, 0);
  document.querySelector("#risks h1").focus();
}
one("k-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    send("k-problem", "own_save", { number: asked.number, yes: true });
});
one("k-no").addEventListener("click", () =>
  send("k-problem", "own_save", { number: asked.number, yes: false }),
);
// The limits of this computer. They count for every project, so they stand beside the list and not in a project's rules.
let currentLimits;
const amounts = ["minutes", "cost", "day"];
function limits({ number, limits: now }) {
  if (form === number) return; // as for the rules
  form = number;
  // After a concurrent change the runner gives all current limits in news.
  if (now.news) currentLimits = undefined;
  else if (!currentLimits && !now.problem) currentLimits = now.typed;
  one("l-risks").replaceChildren(
    ...now.risks.map((risk) => make("li", "", risk)),
  );
  for (const name of amounts) {
    one(`l-${name}`).value = now.typed[name];
    one(`l-${name}-hint`).textContent =
      (currentLimits ? `Now ${currentLimits[name]}. ` : "") +
      `At least ${name === "day" ? "as much as for one run" : 1}. At most ${now.most[name]}.`;
  }
  one("l-news").hidden = !now.news;
  one("l-news").textContent = now.news;
  if (now.news) wait(); // the second of two quick clicks is no yes to something new
  const wrong = now.problem.startsWith("The minutes for a run")
    ? "minutes"
    : now.problem.startsWith("The US$ for a run")
      ? "cost"
      : now.problem.startsWith("The US$ a day") ||
          now.problem.startsWith("A day can't")
        ? "day"
        : undefined;
  refusal("l", amounts, wrong, now.problem);
  if (now.problem) return;
  scrollTo(0, 0);
  document.querySelector("#limits h1").focus();
}
one("limits").addEventListener("submit", (event) => {
  event.preventDefault();
  if (one("l-save").hasAttribute("aria-disabled")) return;
  const typed = {};
  for (const name of amounts) typed[name] = one(`l-${name}`).value;
  send("l-problem", "own_save_limits", { number: form, limits: typed });
});
one("l-back").addEventListener("click", () =>
  send("l-problem", "own_save_limits", { number: form, limits: null }),
);
one("f-limits").addEventListener("click", () => send("f-text", "own_limits"));
one("a-yes").addEventListener("click", () => {
  if (performance.now() - asked.since > 1000)
    send("a-problem", "own_allow", { number: asked.number, yes: true });
});
one("a-no").addEventListener("click", () =>
  send("a-problem", "own_allow", { number: asked.number, yes: false }),
);
one("r-no").addEventListener("click", () => {
  revision++;
  pending = new Set();
  one("forbid").hidden = true;
  one("folders").hidden = false;
  document.querySelector("#folders h1").focus();
});
one("c-folders").addEventListener("click", () =>
  ask("own_folders", { open: true }),
);
for (const id of ["c-setup", "s-again"])
  one(id).addEventListener("click", () => {
    if (one(id).getAttribute("aria-disabled") === "true") return;
    if (id === "c-setup") once("own_setup", undefined, menuProblem);
    else send("s-text", "own_setup");
  });
one("s-back").addEventListener("click", () =>
  send("s-text", "own_folders", { open: false }),
);
one("f-again").addEventListener("click", () =>
  send("f-text", "own_folders", { open: true }),
);
one("f-back").addEventListener("click", () =>
  send("f-text", "own_folders", { open: false }),
);
ask("own_view").then((view) => {
  if (!shown) show(view);
});
