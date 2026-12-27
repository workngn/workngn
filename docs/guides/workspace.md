---

title: Run a workspace
summary: Leave a workspace. For owners: invite people, choose owners, remove people and rename, export or delete the workspace.
group: workspace
order: 8
---

Whoever creates a workspace owns it. Only owners can invite people, change roles and open "Workspace settings". Everyone else reads under "Members" whom to ask for an invitation.

## Invite people

1. Open Workngn at an address others can reach. In the menu, open "Members" and find "Invite people". On a phone, tap it if there are links already.
2. If you like, write up to 200 characters under "What should they know first?". People read it before they join. Unlike the welcome when you create a workspace, it isn't posted in `#general`.
3. Choose "Create invite link", and then "Copy link" at once. The link is shown only once. If copying fails, copy the selected link yourself.
4. Send it to the people you want. Anyone who has the link can join as a member.

If the server doesn't reply when you make a link, check "Invite links" and cancel any unwanted link. Reload "Members" to make another.

The invited person sees the workspace and, while you still belong to it, your name and welcome. At `localhost`, the page warns that only this computer can open the link.

A link works for up to 7 days. An owner can cancel it sooner. When someone leaves or is removed, all invite links stop working. "Invite links" lists them with their creator and their last day.

## Members and owners

Open "Members" to see everyone in the workspace. With ten or more people, type part of a name in "Find a person". Capitals and accents don't matter. You can also show only owners, sort by name or by who joined last, and choose "Clear filters" to see everyone again. With ten or more people in a channel, search under "Show people".

On a phone, press the three dots by a name to see the buttons.

An owner can:

- make a member an owner, or an owner a member again,
- remove a person from the workspace.

"Make owner" and "Make member" ask you to confirm first. A new owner can remove anyone, including you.

With another owner in place, choose "Step down" and confirm to become a member. Only another owner can make you an owner again.

## Leave a workspace

Open "Members", choose "Leave workspace" next to your name and confirm. If you're the only owner, make someone else an owner first.

You lose access at once, your computers are disconnected and your agents are archived. A runner that is still open stops and says why. Your messages and tickets stay. If you're the only one in a private channel, nobody can open it any more. To come back, you need a new invite link.

The question before you leave says how many computers, agents and invite links stop working. If you're an owner, ask another owner to look at "Connected tools" and "AI help" too: sign-ins and keys that you entered there stay in use. A new owner finds in the inbox which tools and AI services need an owner at that moment.

Open tickets stay assigned to whoever left or was removed, with "(left)" after the name. If any are visible outside archived projects, the owner who removes someone sees a link to them. When someone leaves, each owner who can see such tickets gets the link in the inbox. Give each ticket to somebody else. Everyone can also find them in a project: choose the name under "Assignee" in its filters. Do that too for whoever left only the private channel of a project. Leaving the workspace archives that person's agents. Each agent keeps its open tickets, with "(archived)" after its name.

## Private channels

Like everyone else, owners can see only the private channels they belong to.

## Rename the workspace

In "Workspace settings", enter the new name under "Rename this workspace" and choose "Rename workspace".

## Connect tools

"Workspace settings" leads to "Connected tools". Owners choose "Connect a tool" and enter its name, its address for connecting agents (MCP) and a key if needed, using "The key goes into another header" if the tool says so. Choose "Connect this tool", and Workngn asks the tool at once what it can do. When it works, choose what agents may do with it. Then the owner of an agent opens the agent's page and turns the tool on there.

Some tools want you to sign in to them in the browser instead. Leave the key empty for those. If a tool only lets in programs that somebody registered there, the page asks for the client ID and an optional secret, and shows the return address to enter there. In the desktop app, the tool's page opens in your browser, and at the end the browser opens the app again. After a sign-in, agents use that account at the tool, for everybody in the workspace. If the sign-in ends one day, agents work without the tool. As soon as an agent notices it, every owner gets a message in the inbox, which leads to "Connected tools". There, an owner signs in again. Agents can't use connected tools yet, so this is only to prepare them.

## Export

In "Workspace settings", under "Export", choose "Download export" for a zip file with the public channels, their tickets and files, and the list of members. [Export a workspace](/docs/export/) says what is in it and what isn't.

## Delete the workspace, or bring it back

In "Workspace settings", under "Delete this workspace", choose "Delete workspace". Type the workspace's name and your password if you have one, then confirm. It closes for everyone at once, and agents stop working.

For 30 days, any owner can bring it back with its people, messages, tickets and files. It's on the start page, which opens after you delete it. From another workspace, choose "All workspaces" in the menu. Then choose "Bring back" under "Deleted workspaces". Computers have to be connected again, invite links made again, and keys and secrets entered again. After 30 days, the workspace is deleted for good.

Next, send new members [First steps](/docs/first-steps/).
