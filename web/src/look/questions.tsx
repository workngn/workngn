// The page for looking at what an agent asks, with invented runs. Open it while "make dev" runs:
// http://127.0.0.1:<page port>/src/look/questions.html
// After a "#" stands who looks: sam (the default) owns the computer, ana may use Claude, and bo neither.
// "vite build" only builds web/index.html, so this page is never in the product.
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router";
import type { Agent } from "../agents";
import type { RunQuestion } from "../asking";
import type { Live } from "../live";
import "../styles.css";
import "../projects.css";
import "../tickets.css";
import { TicketRuns } from "../TicketRuns";
import type { Run, Tickets } from "../tickets";

const root = document.getElementById("root");
if (!root) throw new Error("The page has no place to draw in");
window.addEventListener("hashchange", () => window.location.reload());

const sam = { id: "sam", name: "Sam" };
const ana = { id: "ana", name: "Ana" };
const minutes = (count: number) =>
  new Date(Date.now() + count * 60_000).toISOString();
const agent = {
  id: "claude",
  name: "Claude",
  ownerId: sam.id,
  ownerName: sam.name,
  computerName: "Sams-MacBook",
  status: "offline",
  archived: false,
  users: [ana],
} as unknown as Agent;

const command: Partial<RunQuestion> = {
  kind: "command",
  text: "go test ./internal/login/... -run TestCapitals",
  choices: [],
  until: minutes(28),
  reason: "I want to see whether the new test for capital letters passes.",
  filesChanged: 2,
  forRunAllowed: true,
};
const run = (number: number, question: Partial<RunQuestion>): Run => ({
  id: `run-${number}`,
  number,
  agent: { id: agent.id, name: agent.name },
  starter: ana,
  computerName: "Sams-MacBook",
  computerOwner: sam,
  model: "",
  level: "",
  state: "paused",
  stopping: false,
  needsFolder: false,
  computerChanged: false,
  textChanged: false,
  reason: "",
  detail: "",
  createdAt: minutes(-20),
  question: {
    number: 1,
    kind: "question",
    text: "Old accounts can exist twice, once with capital letters.\nWhich one should win?",
    choices: ["The older one", "The one used last"],
    askedAt: minutes(-6),
    ...question,
  },
});
// A ticket has only one run at a time. Here they stand together, so that one look is enough.
const runs: Run[] = [
  run(5, {}),
  run(4, command),
  run(3, { choices: [], text: "Where is the list of old accounts?" }),
  // The first "e" of "test" is a Cyrillic one.
  run(7, { ...command, text: "sh scripts/t\u0435st.sh" }),
  run(2, { ...command, until: minutes(-1) }),
  { ...run(0, {}), state: "finished" },
  run(1, {
    answer: { author: "Ana", answeredAt: minutes(-1), text: "The older one" },
  }),
];
// Its last message came too late.
runs.unshift({
  ...run(6, {}),
  question: undefined,
  state: "finished",
  takenAt: minutes(-20),
  endedAt: minutes(-1),
  work: {
    saved: true,
    files: 2,
    branch: "agent/APP-12-6",
    commit: "3f2a91c",
    folder: "APP-12-6",
    hidden: 0,
    leftOut: [],
    hooks: [],
    unclear: [],
  },
  messages: [
    {
      number: 1,
      messageId: "one",
      author: "Bo",
      chosenBy: "Ana",
      text: "Use blue",
      state: "heard",
    },
    {
      number: 2,
      messageId: "two",
      author: "Bo",
      text: "Please also test an address with a space at its end",
      state: "late",
    },
  ] as Run["messages"],
});
const api = {
  comments: { add: async () => ({ ok: true }) },
  runs: async () => ({ ok: true, runs }),
  answer: async () => ({ ok: false, message: "Bo has already answered this." }),
  decide: async () => ({ ok: false, message: "The time to decide is over." }),
} as unknown as Tickets;

createRoot(root).render(
  <StrictMode>
    <MemoryRouter>
      <div className="frame">
        <div className="sidebar" />
        <main>
          <div role="status" />
          <div className="projects">
            <TicketRuns
              ticketId="ticket"
              projectId="project"
              channelId="home"
              address="/t"
              status="in_progress"
              assignee={agent.id}
              name="APP-12"
              base="/w"
              home="home"
              agents={[agent]}
              computers={[]}
              accountId={window.location.hash.slice(1) || sam.id}
              api={api}
              live={{ subscribe: () => () => {} } as unknown as Live}
            />
          </div>
        </main>
      </div>
    </MemoryRouter>
  </StrictMode>,
);
