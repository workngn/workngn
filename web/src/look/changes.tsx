// The page for looking at the changes of a run, with invented ones. Open it while "make dev" runs:
// http://127.0.0.1:<page port>/src/look/changes.html
// After a "#" stands what to show: coming, off, unsaved, deleted, lost, nothing, many or problem.
// "vite build" only builds web/index.html, so this page is never in the product.
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router";
import type { Agent } from "../agents";
import { ChangesView } from "../ChangesView";
import type { RunComment } from "../comments";
import { RunDecision } from "../RunDecision";
import { RunTalk, useTalk } from "../RunTalk";
import type { Run, Tickets } from "../tickets";
import "../styles.css";
import type { Live } from "../live";
import { inventedChanges } from "./inventedChanges";

const root = document.getElementById("root");
if (!root) throw new Error("The page has no place to draw in");
window.addEventListener("hashchange", () => window.location.reload());
const live = { subscribe: () => () => {} } as unknown as Live;
const api = inventedChanges(window.location.hash.slice(1));

const sam = { id: "sam", name: "Sam" };
const ana = { id: "ana", name: "Ana" };
const at = new Date(Date.now() - 600_000).toISOString();
const comments: RunComment[] = [
  {
    id: "one",
    author: ana,
    file: "internal/login/login.go",
    side: "new",
    line: 45,
    quote: "\t\t\treturn user, nil // the first one wins",
    text: "Two old accounts can match here. Please return an error then, and test it.",
    createdAt: at,
    changed: true,
  },
  {
    id: "two",
    author: sam,
    text: "Please also say in the summary which accounts were changed.",
    createdAt: at,
    changed: false,
  },
];
const run = {
  id: "run",
  number: 1,
  agent: { id: "claude", name: "Claude" },
  starter: ana,
  state: "finished",
  computerName: "Sams-MacBook",
  work: { saved: true, files: 10, branch: "agent/APP-12-1", commit: "3f2a91c" },
  takenAt: at,
  endedAt: at,
} as unknown as Run;
const agent = {
  ...run.agent,
  ownerId: sam.id,
  ownerName: sam.name,
  users: [ana],
  archived: false,
} as unknown as Agent;
const tickets = {
  comments: {
    list: async () => ({ ok: true, comments: [...comments] }),
    add: async () => ({ ok: true }),
    change: async () => ({ ok: true }),
    remove: async (_run: string, id: string) => {
      const at = comments.findIndex((one) => one.id === id);
      comments.splice(at, 1);
      return { ok: true };
    },
  },
  preview: async () => ({
    ok: true,
    preview: {
      agentName: "Claude",
      ownerName: "Sam",
      computerName: "Sams-MacBook",
      needsFolder: false,
      start: { minutes: 60, cost: 10, comments: ["one", "two"] },
      text: {
        leftOut: 0,
        parts: comments.map(({ author, ...one }) => ({
          ...one,
          kind: "comment",
          author: author.name,
        })),
      },
    },
  }),
  change: async () => ({
    ok: false,
    message: "Ana has already sent this back.",
  }),
} as unknown as Tickets;

function Look() {
  const talk = useTalk({
    runId: run.id,
    api: tickets.comments,
    live,
    home: "home",
    accountId: sam.id,
    open: true,
  });
  return (
    <ChangesView
      runId="run"
      api={api}
      live={live}
      agent="Claude"
      computer="Sams-MacBook"
      branch="agent/APP-12-1"
      talk={talk}
      runner="workngn-runner"
      ownersPrefix="APP" // Sam looks at it, and it's his computer
      foot={(know, readable) => (
        <>
          <RunTalk talk={talk} agent="Claude" />
          <RunDecision
            run={run}
            newest
            latest
            next={undefined}
            hasComments
            status="in_review"
            assignee={agent.id}
            ticketId="ticket"
            address="/t"
            name="APP-12"
            agents={[agent]}
            computers={[]}
            accountId={sam.id}
            api={tickets}
            know={know}
            readable={readable}
            onChange={() => {}}
          />
        </>
      )}
    />
  );
}

createRoot(root).render(
  <StrictMode>
    <MemoryRouter>
      <div className="frame">
        <div className="sidebar" />
        <main>
          <div role="status" />
          <h1>What Claude changed</h1>
          <Look />
        </main>
      </div>
    </MemoryRouter>
  </StrictMode>,
);
