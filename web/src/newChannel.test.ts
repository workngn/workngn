import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { ChannelName } from "./ChannelName";
import type { Channel } from "./channels";
import { NewChannel } from "./NewChannel";
import { createChannelPeople } from "./people";

const app: Channel = {
  id: "5",
  name: "app",
  joined: true,
  notify: "mentions",
  archived: false,
  general: false,
  private: false,
};

test("only a private channel is marked, with a word", () => {
  const open = draw(make(ChannelName, { channel: app }));
  expect(open).toMatch(/^<span[^>]*><svg/); // the sign, as big as the lock
  expect(open.replace(/<[^>]*>/g, "")).toBe("# app"); // read out as before
  const html = draw(make(ChannelName, { channel: { ...app, private: true } }));
  expect(html).toMatch(/^<span[^>]*><svg/); // the lock, where the # stands
  expect(html.replace(/<[^>]*>/g, "")).toBe("# app Private"); // read out
});

test("a new channel is public unless the person chooses otherwise", () => {
  const html = draw(
    make(NewChannel, {
      hint: "Letters.",
      create: async () => ({ ok: false as const, message: "" }),
      onDone: () => {},
      onCancel: () => {},
    }),
  );
  expect(html).toMatch(/<option value="public"[^>]*>Everyone in the workspace/);
  expect(html.indexOf('value="public"')).toBeLessThan(
    html.indexOf('value="private"'),
  );
  expect(html).toContain("Letters.");
});

test("creating a private channel", async () => {
  const hidden = { ...app, private: true };
  const setup = (status: number, body: unknown) => {
    const fetchFn = vi.fn(async (_request: Request) =>
      Response.json(body, { status }),
    );
    const api = createChannelPeople(
      "http://test.local",
      "1",
      "ana-1",
      () => {},
      fetchFn as typeof fetch,
    );
    return { api, fetchFn };
  };
  const { api, fetchFn } = setup(201, hidden);
  expect(await api.createPrivate("app", "r")).toEqual({
    ok: true,
    channel: hidden,
  });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url} ${await request.text()}`).toBe(
    'POST http://test.local/api/v1/workspaces/1/channels {"name":"app","private":true,"requestId":"r"}',
  );
  // Nobody may believe that a channel is private while it isn't.
  expect((await setup(201, app).api.createPrivate("app", "r")).ok).toBe(false);
  const taken = { code: "name_taken", message: "Taken." };
  expect(await setup(409, taken).api.createPrivate("general", "r")).toEqual({
    ok: false,
    message: "Taken.",
  });
});
