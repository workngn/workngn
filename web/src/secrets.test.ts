import { expect, test, vi } from "vitest";
import { createSecrets, goneWords } from "./secrets";

const secret = {
  name: "NPM_TOKEN",
  website: "registry.npmjs.org",
  changedAt: "2027-01-02T14:02:00Z",
};

function setup(status: number, body: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body, { status }),
  );
  const api = createSecrets(
    "http://localhost",
    "w",
    "bo",
    "agent",
    () => {},
    fetchFn as unknown as typeof fetch,
  );
  return { api, fetchFn };
}

test("a new secret goes in the body, and never in the address", async () => {
  const { api, fetchFn } = setup(200, { secrets: [secret] });
  const entered = { name: "NPM_TOKEN", website: "a.com", value: "made-up-1" };
  expect(await api.add(entered)).toEqual({ ok: true, secrets: [secret] });
  await api.replace("NPM_TOKEN", "made-up-1");
  for (const [request] of fetchFn.mock.calls) {
    expect(request.url).not.toContain("made-up-1");
    expect(await request.text()).toContain("made-up-1");
  }
});

test("a refusal says why, and nonsense isn't shown as a list", async () => {
  const refused = setup(409, { code: "name_taken", message: "Taken." });
  expect(await refused.api.list()).toEqual({ ok: false, message: "Taken." });
  const strange = setup(200, { secrets: [{ name: "A" }] });
  expect((await strange.api.list()).ok).toBe(false);
});

test("nothing is said about secrets while nobody can have any", () => {
  const acme = { id: "w", name: "Acme", role: "owner", files: true } as const;
  expect(goneWords(acme, "Its")).toBe("");
  expect(goneWords({ ...acme, agentSecrets: true }, "Its")).toContain(
    "Its secrets are deleted.",
  );
});
