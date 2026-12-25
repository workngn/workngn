import { drawing } from "../design.ts";
import { type Html, html } from "../html.ts";

// Drawings of the product, made of the shared parts, so they follow the look by themselves.
// Each one is a single picture for a screen reader, with a sentence that says what it shows.
// Nothing in them can be pressed. A drawing of a planned feature always stands beside "Planned".

/** The same rule as in the product: a name always gets the same of the four colors. */
function person(name: string, small = false) {
  let sum = 0;
  for (const letter of name) sum += letter.codePointAt(0) ?? 0;
  return html`<span class="w-sign w-sign-${(sum % 4) + 1}${small && " w-sign-small"}">${name[0]}</span>`;
}

const agent = html`<span class="w-sign w-sign-agent">${drawing("agent-sign")}</span>`;

const message = (name: string, time: string, text: Html | string) =>
  html`<div class="said">${person(name)}<div><p><strong>${name}</strong> <span class="w-quiet w-small">${time}</span></p>${typeof text === "string" ? html`<p>${text}</p>` : text}</div></div>`;

const picture = (kind: string, says: string, inside: Html) =>
  html`<div class="${kind}" role="img" aria-label="${says}">${inside}</div>`;

/** The channel #app, with the menu as it is today. Channels and messages work today. */
export const channelWindow = picture(
  "window",
  "The channel #app, where four people talk about a login bug",
  html`<div class="w-side-list">
<p class="w-wordmark">${drawing("logo")}Acme</p>
<span class="w-button jump">Jump to…<span class="keys">Ctrl+K</span></span>
<span class="w-row">Inbox</span>
<span class="w-row">My work</span>
<p class="w-side-heading">Channels</p>
<span class="w-row">${drawing("icon-channel")}general</span>
<span class="w-row" aria-current="true">${drawing("icon-channel")}app</span>
<span class="w-row">${drawing("icon-channel")}design</span>
<span class="w-row">${drawing("icon-channel")}releases</span>
</div>
<div class="talk">
<p class="room">${drawing("icon-channel")}app</p>
<div class="lines">
${message("Sam", "10:02", "Login fails when the email has a capital letter.")}
${message("Ana", "10:03", "Seen it too. My phone writes the first letter as a capital by itself.")}
${message(
  "Bo",
  "10:05",
  html`<p><strong>Found it.</strong> We compare the email exactly as it was typed. My plan:</p><ol><li>Save every email in small letters</li><li>Compare it in small letters too</li><li>Add a test with <code>Sam@example.com</code></li></ol>`,
)}
${message("Mia", "10:06", "People who already signed up with capitals need the same change.")}
</div>
<div class="write"><span class="w-quiet">Message #app</span><span class="w-button w-button-main">${drawing("icon-send")}Send</span></div>
</div>`,
);

/** One small drawing for each step from a conversation to finished work. */
export const stepShots = [
  picture(
    "shot",
    "Sam's message in the channel #app",
    message("Sam", "10:02", "Login fails when the email has a capital letter."),
  ),
  picture(
    "shot",
    "Ticket APP-12, made from the thread",
    html`<div class="w-card"><p class="line">${drawing("icon-ticket")}<span class="w-quiet">APP-12</span><span class="w-label">${drawing("icon-waiting")}Todo</span></p><p><strong>Login fails when the email has a capital letter</strong></p><p class="line w-quiet w-small">${drawing("icon-reply")}From a thread in #app</p></div>`,
  ),
  picture(
    "shot",
    "APP-12 is assigned to the agent Claude",
    html`<div class="w-card"><p class="w-quiet w-small">Assigned to</p><p class="line">${agent}<strong>Claude</strong><span class="w-agent-word">Agent</span></p><p class="w-quiet w-small">On Sam's computer, started by Sam</p></div>`,
  ),
  picture(
    "shot",
    "The agent asks Sam before it runs a command",
    html`<div class="w-needs-card"><p class="w-needs-card-head"><span class="w-label w-label-needs-you">${drawing("icon-needs-you")}Needs you</span></p><p class="w-fact">Claude wants to run <code>npm install</code> on Sam's computer. Sam decides.</p><p class="w-buttons"><span class="w-button w-button-main">Allow once</span><span class="w-button">Refuse</span></p></div>`,
  ),
  picture(
    "shot",
    "The finished work, for Sam to accept or send back",
    html`<div class="w-card"><p class="line"><span class="w-label w-label-good">${drawing("icon-finished")}Finished</span><span class="w-quiet w-small">APP-12</span></p><p>Claude changed 2 files. All 14 tests pass. Nothing was merged.</p><p class="w-buttons"><span class="w-button w-button-main">Accept</span><span class="w-button">Send back</span></p></div>`,
  ),
];
