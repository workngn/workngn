// The title before " – Workngn", also on a phone, from another workspace,
// after signing in, with mail punctuation or with extra query parameters.
// Only exceptions need a third column. A cut word normally misses the route.
const missing = "Page not found";
const ticket = "PAY-1 Prices";
const thread = "Thread in #general";

export const workspacePages: [string, string, string?][] = [
  ["", "#general", "Workspace not found"],
  ["c/:channelId", "#general", "Channel not found"],
  ["c/:channelId/people", "People in #general"],
  ["c/:channelId/t/:threadId", thread, thread],
  ["inbox", "Inbox"],
  ["inbox/done", "Done"],
  ["search", "Search"],
  ["my-work", "My work"],
  ["notifications", "Notifications"],
  ["direct", "All direct messages"],
  ["channels", "All channels"],
  ["p/:projectId", "Checkout", "Project not found"],
  ["p/:projectId/settings", "Checkout, settings"],
  ["p/:projectId/board", "Checkout, board"],
  ["p/:projectId/board/t/:ticketId", ticket, "Ticket not found"],
  ["p/:projectId/t/:ticketId", ticket, "Ticket not found"],
  ["p/:projectId/t/:ticketId/changes/:number", "Changes in PAY-1"],
  ["projects", "All projects"],
  ["members", "Members"],
  ["computers", "Computers of Acme"],
  ["computers/connect", "Connect a computer to Acme"],
  ["ai", "AI help in Acme"],
  ["tools", "Connected tools in Acme"],
  ["agents", "Agents of Acme"],
  ["agents/new", "Create an agent in Acme", "Agent – Acme"],
  ["agents/:agentId", "Claude – Acme", "Agent – Acme"],
  ["agents/:agentId/edit", "Edit an agent of Acme"],
  ["skills", "Skills of Acme"],
  ["skills/new", "Write a skill in Acme", "Skill – Acme"],
  ["skills/import", "Import a skill into Acme", "Skill – Acme"],
  ["skills/:skillId", "notes – Acme", "Skill – Acme"],
  ["skills/:skillId/versions/:number", "notes, version 1 – Acme"],
  [
    "skills/:skillId/versions/:number/compare/:other",
    "notes, version 1 compared with version 2 – Acme",
  ],
  ["skills/:skillId/edit", "Edit notes – Acme"],
  ["settings", "Workspace settings"],
  ["invite", "Invite people – Acme"],
  ["example", "Example: small shop"],
  ["*", missing],
];

// No workspace membership is needed. For public pages the last column
// names the page seen without signing in. No one-time codes are shared.
export const otherPages: [string, string, string?][] = [
  ["/", "Home"],
  ["/account/name", "Your name"],
  ["/password", "Email address and password"],
  ["/account/delete", "Delete your account"],
  ["/confirm-email", "Confirm your new email address"],
  ["/sign-in", "Home", "Sign in"],
  ["/sign-up", "Home", "Create an account"],
  ["/join", "Invite link", "Invite link"],
  ["/forgot-password", "Forgot your password?", "Forgot your password?"],
  ["/reset-password", "Open the link again", "Open the link again"],
  ["*", missing],
];

export const cutTitle = missing;
