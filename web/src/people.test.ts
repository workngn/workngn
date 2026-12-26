import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { type PanelProps, PeoplePanel } from "./ChannelPeople";
import type { Channel } from "./channels";
import { createChannelPeople, privateQuestion, whoCanBeAdded } from "./people";

const url = "http://test.local";
const channel = `${url}/api/v1/workspaces/1/channels/5`;
const ana = { id: "7", name: "Ana" };
const bo = { id: "8", name: "Bo" };
const cy = { id: "9", name: "Cy" };
const app: Channel = {
  id: "5",
  name: "app",
  joined: true,
  notify: "mentions",
  archived: false,
  general: false,
  private: false,
};
const hidden = { ...app, private: true };
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createChannelPeople(
    url,
    "1",
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    // Someone else may have signed in in another tab. Then the server refuses this.
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    return `${request.method} ${request.url} ${await request.text()}`;
  };
  return { api, sent, onSignedOut };
}

test("the people of a channel", async () => {
  const { api, sent } = setup(200, { people: [ana, bo] });
  expect(await api.list("5")).toEqual({ ok: true, people: [ana, bo] });
  expect(await sent()).toBe(`GET ${channel}/members `);
});

test("adding and removing someone", async () => {
  const adding = setup(204);
  expect(await adding.api.add("5", "8")).toEqual({ ok: true });
  expect(await adding.sent()).toBe(`PUT ${channel}/members/8 `);
  const removing = setup(204);
  expect(await removing.api.remove("5", "8")).toEqual({ ok: true });
  expect(await removing.sent()).toBe(`DELETE ${channel}/members/8 `);
});

test("making a channel private", async () => {
  const { api, sent } = setup(200, hidden);
  expect(await api.makePrivate("5")).toEqual({ ok: true, channel: hidden });
  expect(await sent()).toBe(`PUT ${channel}/private `);
});

test("a refusal or wrong data never looks like success", async () => {
  const refused = { code: "last_person", message: "The last person." };
  const no = { ok: false, message: "The last person." };
  expect(await setup(404, refused).api.list("5")).toEqual(no);
  expect(await setup(409, refused).api.add("5", "8")).toEqual(no);
  expect(await setup(409, refused).api.remove("5", "8")).toEqual(no);
  expect(await setup(403, refused).api.makePrivate("5")).toEqual(no);
  const wrong = { ok: false, message: unreachable };
  expect(await setup(200, {}).api.list("5")).toEqual(wrong);
  expect(await setup(200, { people: [{ id: "7" }] }).api.list("5")).toEqual(
    wrong,
  );
  expect(await setup(502).api.remove("5", "8")).toEqual(wrong);
  // Nobody may believe that a channel is private while it isn't.
  expect(await setup(200, app).api.makePrivate("5")).toEqual(wrong);
  expect(await setup(200, {}).api.makePrivate("5")).toEqual(wrong);
});

test("being signed out is noticed", async () => {
  const problem = { code: "not_signed_in", message: "No." };
  const { api, onSignedOut } = setup(401, problem);
  await api.list("5");
  await api.add("5", "8");
  await api.remove("5", "8");
  await api.makePrivate("5");
  expect(onSignedOut).toHaveBeenCalledTimes(4);
});

test("only people who aren't in the channel can be added", () => {
  const member = { role: "member" as const, joinedAt: "2027-01-01T00:00:00Z" };
  const all = [cy, bo, ana].map((person) => ({ ...person, ...member }));
  expect(whoCanBeAdded(all, [ana]).map((one) => one.name)).toEqual([
    "Bo",
    "Cy",
  ]);
  expect(whoCanBeAdded(all, [ana, bo, cy])).toEqual([]);
});

test("the question says who will still see the channel", () => {
  expect(privateQuestion("app", 1)).toContain("Only you will see it");
  expect(privateQuestion("app", 3)).toContain("Only the 3 people in it");
  expect(privateQuestion("app", 3)).toContain(
    "Nobody can make it public again.",
  );
});

/** Draws the panel as Ana sees it. */
function panel(change: Partial<PanelProps>) {
  const props: PanelProps = {
    chatWithPerson: { start: vi.fn(), open: vi.fn() },
    channel: app,
    accountId: ana.id,
    owner: true,
    people: [ana, bo],
    addable: [cy],
    whomToAsk: "Ask Ana.",
    message: "",
    api: setup(204).api,
    onAdded: () => {},
    onRemoved: () => {},
    onPrivate: () => {},
    onClose: () => {},
  };
  return draw(make(PeoplePanel, { ...props, ...change }));
}
const removeBo = 'Remove<span class="w-hidden-text"> Bo</span>';

test("someone in the channel can add and remove others, but not themselves", () => {
  const html = panel({ owner: false });
  expect(html).toContain("2 people");
  expect(html).toContain("Ana</strong> (you)");
  expect(html).toContain(removeBo);
  expect(html).not.toContain('"> Ana</span>');
  expect(html).toContain('<option value="9">Cy</option>');
  expect(html).toContain("Add person");
});

test("someone outside sees the people of a public channel, and changes nothing", () => {
  const html = panel({ channel: { ...app, joined: false }, people: [bo] });
  expect(html).toContain("1 person<");
  expect(html).toContain("Join this channel to add or remove people.");
  for (const button of [removeBo, "Add person", "Make channel private"])
    expect(html).not.toContain(button);
});

test("nobody leaves #general, and everyone is in it", () => {
  const general = { ...app, name: "general", general: true };
  const html = panel({ channel: general, addable: [] });
  expect(html).toContain("Everyone in the workspace is in #general.");
  for (const button of [removeBo, "Add person", "Make channel private"])
    expect(html).not.toContain(button);
});

test("an archived channel gets nobody new, but people can be removed", () => {
  const html = panel({ channel: { ...app, archived: true } });
  expect(html).toContain(removeBo);
  expect(html).not.toContain("Add person");
  expect(html).not.toContain("Make channel private");
  expect(html).toContain("This channel is archived, so nobody can be added.");
});

test("only owners can make a channel private, and only once", () => {
  expect(panel({})).toContain("Make channel private");
  expect(panel({ owner: false })).not.toContain("Make channel private");
  expect(panel({ channel: hidden })).not.toContain("Make channel private");
});

test("whoever adds someone to a private channel knows what they will see", () => {
  const warning = "They can read the earlier messages too.";
  expect(panel({ channel: hidden })).toContain(warning);
  expect(panel({})).not.toContain(warning);
  expect(panel({ addable: [] })).toContain("Everyone is already here.");
});

test("public and private channels let Ana message only the other people there", () => {
  for (const channel of [app, hidden, { ...app, general: true }]) {
    const html = panel({ channel });
    expect(html).toContain('aria-label="Message Bo"');
    expect(html).not.toContain('aria-label="Message Ana"');
    expect(html).not.toContain('aria-label="Message Cy"');
  }
});
