import { expect, test, vi } from "vitest";
import { companies, createAI, stateOf } from "./ai";

const url = "http://test.local";
const at = "2027-01-01T00:00:00Z";
const service = {
  id: "7",
  company: "openai" as const,
  name: "OpenAI",
  keyAddedBy: "Ana",
  keyAddedAt: at,
  keyReadable: true,
};
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createAI(url, "1", "ana-1", onSignedOut, fetchFn as typeof fetch);
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    // Without it, the request would count for whoever signed in to this browser last.
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    return `${request.method} ${request.url.replace(url, "")} ${await request.text()}`;
  };
  return { api, sent, onSignedOut };
}
const all = "/api/v1/workspaces/1/ai/services";

test("the list", async () => {
  const list = { secretsKey: "usable", services: [service] };
  const { api, sent } = setup(200, list);
  expect(await api.list()).toEqual({ ok: true, ...list });
  expect(await sent()).toBe(`GET ${all} `);
});

test("connecting, replacing and removing", async () => {
  const entered = { address: "", key: "x", paid: false };
  const connecting = setup(201, service);
  expect(await connecting.api.connect("openai", entered)).toEqual({
    ok: true,
    service,
  });
  expect(await connecting.sent()).toBe(
    `POST ${all} {"company":"openai","key":"x","paid":false}`,
  );
  const replacing = setup(200, service);
  await replacing.api.replace("7", { ...entered, address: "https://a.b" });
  expect(await replacing.sent()).toBe(
    `PUT ${all}/7 {"address":"https://a.b","key":"x","paid":false}`,
  );
  const removing = setup(204);
  expect(await removing.api.remove("7")).toEqual({ ok: true });
  expect(await removing.sent()).toBe(`DELETE ${all}/7 `);
});

test("asking for models and testing one", async () => {
  const loading = setup(200, {
    models: [{ name: "small", ownPrice: false }],
    pricesFrom: "2026-12-24",
    service,
  });
  expect(await loading.api.models("7")).toEqual({
    ok: true,
    models: [{ name: "small", ownPrice: false }],
    pricesFrom: "2026-12-24",
    service,
  });
  expect(await loading.sent()).toBe(`POST ${all}/7/models `);
  const testing = setup(200, service);
  expect(await testing.api.test("7", "small")).toEqual({ ok: true, service });
  expect(await testing.sent()).toBe(`POST ${all}/7/test {"model":"small"}`);
});

test("a refusal or wrong data never looks like success", async () => {
  const no = { ok: false, message: "Only an owner can do this." };
  const refused = { code: "owners_only", message: no.message };
  const wrong = { ok: false, message: unreachable };
  const entered = { address: "", key: "x", paid: false };
  for (const [status, body, want] of [
    [403, refused, no],
    [200, {}, wrong],
    [200, { services: [{ id: "7" }], models: [7], service: {} }, wrong],
    [502, undefined, wrong],
  ] as const) {
    expect(await setup(status, body).api.list()).toEqual(want);
    expect(await setup(status, body).api.connect("openai", entered)).toEqual(
      want,
    );
    expect(await setup(status, body).api.replace("7", entered)).toEqual(want);
    expect(await setup(status, body).api.models("7")).toEqual(want);
    expect(await setup(status, body).api.test("7", "small")).toEqual(want);
  }
  expect(await setup(403, refused).api.remove("7")).toEqual(no);
});

test("being signed out is noticed", async () => {
  const { api, onSignedOut } = setup(401, {
    code: "not_signed_in",
    message: "",
  });
  await api.list();
  await api.test("7", "small");
  expect(onSignedOut).toHaveBeenCalledTimes(2);
});

test("the state of a service in one word", () => {
  const tested = (works: boolean) => ({ ...service, lastTest: { at, works } });
  expect(stateOf(service).word).toBe("Not tested");
  expect(stateOf(tested(true)).word).toBe("Works");
  expect(stateOf(tested(false)).word).toBe("Doesn't work");
  // An old good test doesn't help if the server can't read the key.
  expect(stateOf({ ...tested(true), keyReadable: false }).word).toBe(
    "Key needed",
  );
});

test("every company says what it keeps, with a link", () => {
  for (const company of companies.filter(({ id }) => id !== "compatible")) {
    expect(company.keeps).not.toBe("");
    expect(company.link).toMatch(/^https:\/\//);
  }
});

const here = "/api/v1/workspaces/1/ai";

test("the price of a model", async () => {
  const model = {
    name: "small",
    ownPrice: true,
    price: { input: 1000, output: 5000 },
  };
  const old = { input: 1, output: 2 };
  const setting = setup(200, model);
  expect(
    await setting.api.setPrice("7", { ...model, price: old }, model.price),
  ).toEqual({
    ok: true,
    model,
  });
  expect(await setting.sent()).toBe(
    `PUT ${here}/services/7/price {"model":"small","price":{"input":1000,"output":5000},"from":{"price":{"input":1,"output":2}}}`,
  );
  const back = setup(200, { name: "small", ownPrice: false });
  await back.api.setPrice("7", { name: "small", ownPrice: true });
  expect(await back.sent()).toBe(
    `PUT ${here}/services/7/price {"model":"small","from":{}}`,
  );
  // Someone else was faster.
  const problem = { code: "changed_meanwhile", message: "Changed." };
  const late = setup(409, { ...problem, model });
  expect(await late.api.setPrice("7", model)).toEqual({
    ok: false,
    message: "Changed.",
    now: model,
  });
  const lower = setup(409, { ...problem, monthly: 5 });
  expect(await lower.api.setLimit(9, 7)).toEqual({
    ok: false,
    message: "Changed.",
    now: 5,
  });
});

test("the use of a month", async () => {
  const line = {
    name: "",
    requests: 1,
    unsettled: 0,
    overcounted: 0,
    input: 9,
    output: 1,
    cost: 14_000,
  };
  const use = {
    month: "2026-12",
    months: ["2026-12"],
    total: line,
    models: [line],
    services: [line],
  };
  const now = setup(200, use);
  expect(await now.api.use("")).toEqual({ ok: true, ...use });
  expect(await now.sent()).toBe(`GET ${here}/use `);
  const past = setup(200, use);
  await past.api.use("2026-11");
  expect(await past.sent()).toBe(`GET ${here}/use?month=2026-11 `);
  const broken = setup(200, { ...use, total: { ...line, cost: "14000" } });
  expect(await broken.api.use("")).toEqual({ ok: false, message: unreachable });
});

test("what agents used in a month", async () => {
  const line = {
    name: "",
    runs: 2,
    unknownCost: 1,
    seconds: 60,
    cost: 14_000,
    unknownTokens: 1,
    input: 900,
    cached: 100,
    output: 40,
  };
  const use = {
    month: "2026-12",
    months: ["2026-12"],
    total: line,
    agents: [{ ...line, name: "Claude", owner: "Bo" }],
    tools: [line],
    models: [line],
  };
  const past = setup(200, use);
  expect(await past.api.agentUse("2026-11")).toEqual({ ok: true, ...use });
  expect(await past.sent()).toContain("/agent-use?month=2026-11 ");
  // Without this number, an unknown cost would look like nothing.
  const { unknownCost: _, ...broken } = line;
  expect(
    await setup(200, { ...use, tools: [broken] }).api.agentUse(""),
  ).toEqual({ ok: false, message: unreachable });
});

test("the limit and the notice", async () => {
  const limit = setup(204);
  expect(await limit.api.setLimit(5_000_000_000, 7)).toEqual({ ok: true });
  expect(await limit.sent()).toBe(
    `PUT ${here}/limit {"monthly":5000000000,"from":7}`,
  );
  const facts = { show: true, month: "2026-12", used: 4, limit: 5 };
  const notice = setup(200, facts);
  expect(await notice.api.notice()).toEqual({ ok: true, ...facts });
  expect(await notice.sent()).toBe(`GET ${here}/notice `);
  const closing = setup(204);
  expect(await closing.api.closeNotice()).toEqual({ ok: true });
  expect(await closing.sent()).toBe(`DELETE ${here}/notice `);
});

test("which service gets the text for summaries", async () => {
  const off = setup(200, { on: false });
  expect(await off.api.kinds.summaries.chosen()).toEqual({ ok: true });
  expect(await off.sent()).toBe(`GET ${here}/summaries `);
  const use = { on: true, serviceId: "7", service: "OpenAI", model: "small" };
  expect(await setup(200, use).api.kinds.summaries.chosen()).toEqual({
    ok: true,
    use,
  });
  // Never "off" when we don't know.
  for (const strange of [{}, { on: true }, { on: true, service: "OpenAI" }])
    expect(await setup(200, strange).api.kinds.summaries.chosen()).toEqual({
      ok: false,
      message: unreachable,
    });
});

test("turning summaries on and off", async () => {
  const on = setup(204);
  expect(await on.api.kinds.summaries.turnOn("7", "small")).toEqual({
    ok: true,
  });
  expect(await on.sent()).toBe(
    `PUT ${here}/summaries {"serviceId":"7","model":"small"}`,
  );
  const off = setup(204);
  expect(await off.api.kinds.summaries.turnOff()).toEqual({ ok: true });
  expect(await off.sent()).toBe(`DELETE ${here}/summaries `);
});

test("a summary, and answers that aren't one", async () => {
  const point = {
    text: "It breaks",
    sources: [{ messageId: "2", author: "Bo", sentAt: at }],
  };
  const summary = {
    service: "OpenAI",
    model: "small",
    about: [point],
    decided: [],
    open: [],
    messageIds: ["1", "2"],
    replies: 1,
    sentReplies: 1,
    outdated: false,
  };
  const agreed = { serviceId: "7", service: "OpenAI" };
  const good = setup(200, summary);
  expect(await good.api.summarize("3", "1", agreed)).toEqual({
    ok: true,
    summary,
  });
  expect(await good.sent()).toBe(
    'POST /api/v1/workspaces/1/channels/3/messages/1/summary {"serviceId":"7","service":"OpenAI"}',
  );
  const message = "OpenAI is overloaded.";
  const channel = setup(200, summary);
  expect((await channel.api.catchUp("3", 41, agreed)).ok).toBe(true);
  expect(await channel.sent()).toBe(
    'POST /api/v1/workspaces/1/channels/3/summary {"after":41,"agreed":{"serviceId":"7","service":"OpenAI"}}',
  );
  const refused = setup(409, { code: "ai_no_summary", message });
  expect(await refused.api.summarize("3", "1", agreed)).toEqual({
    ok: false,
    message,
  });
  // The request left, so nobody knows whether it cost something.
  for (const strange of [
    undefined,
    {},
    { ...summary, about: [{ text: "x" }] },
    { ...summary, messageIds: undefined },
  ]) {
    const { api } = setup(200, strange);
    expect(await api.summarize("3", "1", agreed)).toEqual({
      ok: false,
      message: expect.stringContaining("It may have cost money"),
    });
  }
});

test("drafts have their own switch", async () => {
  const { api, sent } = setup(204);
  expect(await api.kinds.drafts.turnOn("7", "small")).toEqual({ ok: true });
  expect(await sent()).toBe(
    `PUT ${here}/drafts {"serviceId":"7","model":"small"}`,
  );
});

test("a draft, and answers that aren't one", async () => {
  const agreed = { serviceId: "7", service: "OpenAI" };
  const draft = {
    service: "OpenAI",
    model: "small",
    title: "Fix it",
    description: "",
    priority: "high",
    labelIds: ["1"],
    messageIds: ["1", "2"],
    messages: 2,
    sentMessages: 2,
    outdated: false,
  };
  const good = setup(200, draft);
  expect(await good.api.draft("3", "1", "5", agreed)).toEqual({
    ok: true,
    draft,
  });
  expect(await good.sent()).toBe(
    'POST /api/v1/workspaces/1/channels/3/messages/1/draft {"projectId":"5","agreed":{"serviceId":"7","service":"OpenAI"}}',
  );
  for (const strange of [
    "OK",
    { ...draft, priority: "huge" },
    { ...draft, labelIds: null },
    { ...draft, messageIds: null },
  ])
    expect(
      await setup(200, strange).api.draft("3", "1", "5", agreed),
    ).toMatchObject({
      ok: false,
      message: expect.stringContaining("so there is no draft"),
    });
});
