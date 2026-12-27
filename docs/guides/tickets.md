---

title: Tickets
summary: Projects, a ticket from a thread, the board, labels and linked tickets.
group: workspace
order: 2
---

A ticket is work that somebody has to do. Tickets live in projects.

## Projects

Go to "All projects" and choose "Create project". Fill in these fields, then choose "Create project" again.

- **Name.** Such as "Checkout". It suggests a prefix until you edit that.
- **Prefix.** Use 2 to 6 letters from A to Z, such as PAY. If taken, choose another prefix in the same form. With PAY, tickets are PAY-1, PAY-2 and so on.
- **Home channel.** Pick a channel or choose "New channel", name it and choose who can see it. Everyone who can see this channel can see the project. The home channel can't change later. If a ticket's thread is in another channel, you need access to both channels to see the ticket.

Open "Project settings" beside "Board" and "List" to change the name or manage labels. The prefix can change only while the project has no ticket. Choose "See tickets" beside a label to check where it's used before deleting it. Go back to return to that label.

With ten or more labels, type part of a name in "Find a label" in settings or wherever you choose labels. On a ticket, you can also create a label with the name you typed and add it to the ticket.

## Create a ticket

- **In a project,** choose "Create ticket" and give it a title. Use "More" for a person, priority and labels. Choose "Create ticket" again to open it. If you choose someone else, the ticket goes straight to their inbox.
- **From a thread,** choose "Create ticket". Check the suggested title and select a project if needed. "More" has the same choices. Only people who can see both the thread and the project are listed. Choose "Create ticket" again. The ticket and the thread then share one conversation: a reply in one is a reply in the other. In a private channel, choose a project whose home is that channel. In a public channel, choose a project with a public, unarchived home channel. You can't create tickets from direct messages or archived channels. If ticket drafts are on for the channel, [AI can suggest the ticket](/docs/ai-help/).

If the server doesn't reply when you create a ticket in a project, send the same form again. It doesn't make a second one. If no project fits a thread, create one with a suitable home channel first. Each thread can have only one ticket.

Creating a ticket or getting it assigned to you makes you follow its thread unless you already stopped following. New replies reach your inbox with the ticket number and current title while you can see the ticket. You keep following if someone else takes over or the ticket has no assignee. Choose "Stop following" to stop. Reassignment won't undo that choice.

## Work on a ticket

On a ticket's page or beside the board, choose "Copy…" next to "Copy link", even on a read-only ticket. Choose the number (`PAY-12`), the number and title for a commit (`PAY-12 Checkout is slow on a phone`), or a branch name (`pay-12-checkout-is-slow-on-a-phone`). The branch name stops at a whole word within 60 characters. If no words fit, you get `pay-12`. If your browser blocks copying, the text is selected for you to copy.

To discuss a ticket in a coding chat you already use, choose **Copy for Claude Code or Codex…** below the description.

1. Read the preview. It asks for a plan and includes the ticket number and title. Choose "Add saved description" only if you want that text too. The preview leaves out replies, attachments and the ticket link.
2. Edit the text to remove private details or any instructions you don't want to follow. Choose "Close preview" to cancel. Editing the preview leaves the ticket unchanged.
3. Choose a Git project you trust. If another session is editing the same files, choose "Work in a separate Git checkout" in the preview. On versions that support worktrees, type `claude --worktree` or `codex --worktree` in the project’s terminal. When you open Claude Code or Codex, check the starting branch or commit and your account. A separate checkout keeps edits apart but doesn’t restrict what the tool can read.
4. Choose "Copy text". If copying is blocked, copy the selected text yourself. Paste into the chat. **Never paste ticket text at a shell prompt.** Check it again before sending. The provider can receive what you send and may charge you.

If HEAD is detached, create a branch in that checkout. Commit your changes on a branch before removing the checkout. Copying starts no [agent](/docs/agents/). If you want a record of the answer in Workngn, review it and add a reply to the ticket.

If the project's home channel is archived, its tickets are read-only. Otherwise, open a ticket to change these:

- **Status.** Backlog, Todo, In progress, In review, Done or Cancelled.
- **Assignee.** Choose a person, an available agent or nobody. [Agents](/docs/agents/) says how to give one a ticket. "My work" shows your open tickets in projects whose home channel isn't archived. Your inbox tells you when someone else assigns you a ticket.
- **Priority.** Urgent, High, Medium or Low, or none.
- **Title and description.** Descriptions you write use the same formatting as messages.
- **Labels.** Colored words that belong to the project. Choose some, or make one with "New label" here or in "Project settings".

In "My work", choose the three dots beside a ticket to change its status, priority, assignee or labels. Open a ticket and use "Previous ticket" and "Next ticket" to go through the filtered list across projects, or choose "My work" to return to your place.

Open "History" to see who changed what, including which labels they added or removed. The ticket also shows its conversation.

## Board and list

A project shows its tickets as a list or as a board with one column for each status. Change between them with "Board" and "List".

In the list, choose the three dots beside a ticket to change its status, priority or assignee. Each choice saves right away, and if an agent has the ticket, you can change only the priority here.

Open a ticket and choose "Previous ticket" or "Next ticket" to go through the list or board column. The panel shows your place and keeps the order and filters you started with, even past "Show more" or after a change of status. Unfinished edits and replies stay with each ticket. Close the panel or go Back once to return to its row or card if it still fits the filters.

On a board card, Home and End go to the first and last tickets shown in the column. To move the ticket there, press Space first, then Home or End, then Space again.

On the board, drag a ticket to another column to change its status. With the keyboard or on a phone, open the "Move" menu on the ticket and choose the column, or another place in the same column. To create a ticket with that status, choose "Add" at the top of the column, enter a title and choose "Add ticket".

Filters for assignee, priority and label narrow both views, and the list also filters by status. "Sort by" orders the list by newest, oldest or highest priority first.

## Linked tickets

On a ticket, choose "Link a ticket" to say that it blocks another ticket, is blocked by one, has a parent or sub-tickets, or relates to one. If one of them is in a private channel, the other must be in the same one. A sub-ticket must be in the same project. A linked ticket that you can't see stays hidden. You see a warning only if it still blocks your ticket.

## Tickets in messages

Write a ticket's name, such as PAY-12, in a message. The message shows the ticket's title and status as they are now, for everyone who may see the ticket.

"Copy link" on a ticket's page copies its address, which shows the same in a message. A link gives nobody access: people who can't see the ticket read only the address.

## Not yet

Estimates, sprints and custom workflows aren't available. See the [features](/features/#tickets). Next, learn how to [find tickets](/docs/search/).
