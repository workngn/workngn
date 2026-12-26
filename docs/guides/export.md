---

title: Export a workspace
summary: For owners. Download the public channels with their tickets and files, and know what is left out.
group: workspace
order: 9
---

An owner can download the public part of a workspace as one zip file. It's made to keep or to take elsewhere.

## Download it

1. Open "Workspace settings" in the menu.
2. Under "Export", choose "Download export". If the page says only owners can export, ask an owner.

Look for a zip file with the workspace name and date in your downloads. People can go on working meanwhile. If the download breaks off, the browser says that it failed. Start again then, because half a file is never a whole export.

## What is in the file

| Part                | What it holds                                                                       |
| ------------------- | ----------------------------------------------------------------------------------- |
| `README.txt`        | What this is, and what is left out                                                  |
| `workspace.json`    | The workspace, its members, who was a member before, and a list of the channels and projects |
| `channels/`         | Every public channel with its messages, threads and reactions, also archived ones. With an agent's answer, it says what the answer is based on, and what it cost |
| `tickets/`          | Tickets whose project channel and thread channel are both public, with their labels and colors |
| `files/`            | The files that people sent in these channels. Each message says where its files are |
| `missing-files.txt` | Lists skipped files. It appears only if the server left files out                   |

The JSON files show one moment. The server checks each attachment again before sending it.

## Read it with a program

Start with `workspace.json`. Its `format` is 1. Ignore new optional fields. A change that breaks existing readers raises the number. See `README.txt` in the zip for every field, list order and exception. Times use RFC 3339 with UTC or an offset. Missing lists are empty, missing flags are false and other missing values usually mean none.

Follow each channel or project's `file` path. Messages come oldest first, with replies mixed in. Match a reply's `threadId` to the first message's `id`. Tickets come in number order. Find a ticket's thread by channel name and `threadId`, and follow links by ticket name across projects.

- **Mentions:** a message has the names in `text`, and the text with the marks `<@person:ID>` and `<@agent:ID>` in `original` when names were found. A ticket keeps the marks in its title and description. `mentions` says which name belongs to which ID.
- **People who left** keep their name. Whoever deleted their account is called "Deleted person".
- **Names of files** can be shorter or a little different in the export, so that every computer can save them. The JSON files have the right paths, and `name` is always the full name.

## What is not in the file

- **Private channels and direct messages.** Also your own, and also those that you are in.
- **Tickets of private channels,** and links to them.
- **The text of deleted messages.** A deleted message with replies stays marked as deleted.
- **Files that were uploaded but never sent.**
- **Agent settings, instructions and skills.**
- **The history of tickets,** which says who changed what.
- **What an answer is based on,** if its project isn't public any more.
- **Agent runs.** Public messages by agents are included and marked with `agent`. Public tickets also say which agent created them, if any.
- **Account email addresses, passwords and service keys.** Check what people wrote or uploaded before you share the file.

## This is not a backup

An export can't be put back into a server. To keep everything, private conversations included, the person who runs the server makes a backup.

The file isn't encrypted. Whoever gets it can read everything in it, so keep it as carefully as the workspace itself.
