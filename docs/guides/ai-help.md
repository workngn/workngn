---

title: AI help
summary: Connect an AI service, get summaries and ticket drafts, and keep the cost under a limit.
group: workspace
order: 9
---

AI help writes summaries and drafts tickets. It's off until an owner of the workspace turns it on, and everything else works without it. It has nothing to do with [agents](/docs/agents/): they work on a computer, with a key of their own.

We have built and tested AI help with pretend services only. Nobody has tried it with a real one yet, so start with a small limit and look at the first answers closely.

## Turn it on

Only owners can do this. You need a key from the AI company, and requests usually cost money on it. A compatible service may need no key.

1. Open "AI help" in the menu and choose "Connect a service". Anthropic, OpenAI, Google and services that accept the OpenAI format are possible. The page says what each company does with the text. With Google, use a key from a paid account and confirm that: what a free key sends improves Google's products, and people there may read it.
2. For a compatible service, enter its address. Paste the key if needed and choose the button to connect, such as "Connect Anthropic". The key is stored encrypted, and nobody can see it again.
3. Choose the test button, such as "Test Anthropic". If the key works, the models appear. Pick one and choose "Ask this model", to see whether it answers. That can cost money. If we don't know what a model costs, the page asks for its price first.
4. AI help stops at an estimated US$50 a month. For another amount, choose "Change limit" under "Use of AI help".
5. Under "Summaries" or "Ticket drafts", choose the button that sets it up with your service. Pick a model, read what it means, and turn it on. The cheapest model is first.

Each kind has its own switch and can use another service. A message in #general tells everyone when you turn one on or off. For another model, choose "Change model for summaries" or "Change model for ticket drafts". Private channels keep their choice.

To use a model in your own network or on the server's computer, choose "Compatible service" and enter its address. The person who runs the server must allow that address first, with `AI_LOCAL_SERVICES` in the [settings](/docs/settings/). If the model costs nothing, enter 0 as its price.

To change a key, choose "Replace key". AI help stays on, except with a new address: then an owner has to turn it on again.

If the page says that a `SECRETS_KEY` is missing, the person who runs the server has to add one first. With Docker, the first start creates it.

## Summarize a thread or new messages

- **A thread:** open it in a channel and choose the button that begins with "Summarize with". The thread needs at least one reply.
- **A channel:** when at least five messages are new, choose "Summarize new messages". With fewer, the button can appear while the page hasn't loaded all of them.

The page asks first, and names the company. Your yes also counts for other threads, until you reload the page or an owner chooses another service. For new messages in channels, the page asks once more, and that yes counts in the same way. The summary says what it's about, what was decided and what is still open. Each point leads to its messages. Only you can see the summary, and it can be wrong, so check what matters. If the text is too long, the summary covers the newest messages and says how many. In a thread it also includes the first message unless it was deleted or was a notice.

Nothing stores the summary. It's gone when you reload the page, or when someone deletes a message that it was made from.

## Draft a ticket

In a public channel, choose a project whose home is a public channel that isn't archived. In a private channel, the project's home must be that channel.

1. Open a thread in a channel and choose "Draft with AI".
2. If the page asks, choose the project, read what is sent and choose "Send thread". A yes for summaries isn't enough here. This yes also counts for drafts from other threads, until you reload the page or an owner chooses another service.
3. Change the title and the description as you like. The priority and the labels are under "More".
4. Choose "Create ticket". Before that, nothing is created.

If the thread changes after the AI has read it, a note above the draft says so.

## Use it in a private channel

Private channels are left out until both of these are done:

1. An owner opens "AI help" and chooses "Allow private channels". A message in #general tells everyone. This alone sends nothing.
2. Someone in the private channel opens "Channel settings" and turns AI help on there. The page says first what is sent and to which company.

A message in the channel then tells everyone in it, and "AI help is on" stays at the top. From then on, everyone there can ask for summaries and drafts, also about earlier messages. Everyone there can also turn it off again. Whenever it goes off, also because of an owner, a message in the channel says so and who did it.

If an owner chooses another service, or turns a kind of help off and on again, someone in the channel has to turn it on again too. A new kind of help also needs a yes there. If an owner chooses "Leave private channels out", AI help goes off in all of them.

Owners don't see which private channels use AI help, unless they are in them. Under "Use of AI help" they see who asked and what it cost, but not where.

## What is sent

Only when somebody asks, and only from public channels and from private channels that turned AI help on: the text, the names of its writers and of attached files, and for a draft also the names of the project's labels. Direct messages and what is in a file are never sent. "AI help" shows everyone which company gets the text. [Security and privacy](/docs/security/) has the details.

## Keep the cost under a limit

Under "Use of AI help", owners see what AI help cost by person, service and model. Everyone else sees their own use.

All of AI help shares one limit for each month, at first an estimated US$50. "Change limit" changes it. Owners are told at 80%. A request that could go over the limit isn't sent, so AI help stops a little before it, until the next month or until an owner raises the limit. If the connection breaks and we don't know what a request cost, it counts with its highest possible cost. These are estimates, and only the company knows the real bill, so set a limit there too. A new month starts at midnight in UTC. Tests of a model count as well.

## When the service fails

You read what happened, whether it may have cost money, and what to do next. Workngn never tries again by itself, because each try can cost money.

- **The key is refused, the money there is used up, or the model is gone.** The person who asked reads it, and each owner gets one message in the inbox. It leads to "AI help", which shows "Doesn't work" with the reason. Both go away with the next answer that works.
- **The service is busy or slow, or breaks off in the middle.** Try again later. We wait 2 minutes for an answer. If nobody knows what a failed request cost, it counts with its highest possible cost.
- **The answer can't be used, or it's too long.** Try again. If it happens again, an owner should choose another model under "Change model for summaries" or "Change model for ticket drafts", because some models can't answer in the form that we need.
- **The monthly limit is reached.** Nothing that costs money is sent. An owner can raise the limit.

## Turn it all off

"Turn off summaries" and "Turn off ticket drafts" stop each kind, also in every private channel. A message in #general tells everyone. To remove the service for everyone in the workspace, choose its button, such as "Remove Anthropic", and confirm. Workngn deletes the saved key for good. That also turns off what uses it. The key itself still works until you delete it at the AI company. What was used stays in the list.
