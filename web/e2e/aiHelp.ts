import type { Page } from "@playwright/test";
import { type FakeAI, goodKey, startFakeAI } from "./aiService";
import { test as withoutAI } from "./journey";
import type { Person } from "./person";

/** Tests with a pretended AI service, which nobody has connected yet. */
export const test = withoutAI.extend<{ fake: FakeAI }>({
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  fake: async ({}, use) => {
    const fake = await startFakeAI();
    await use(fake);
    await fake.close();
  },
  settings: async ({ fake }, use) =>
    use({
      SECRETS_KEY: "A".repeat(43), // a key of zeros, only for these tests
      AI_LOCAL_SERVICES: fake.address,
    }),
});

/** Asks the server directly, for what no page can do yet. */
export function request(
  page: Page,
  method: string,
  path: string,
  body?: unknown,
) {
  return page.evaluate(
    async ([method, path, body]) => {
      const me = await (await fetch("/api/v1/me")).json();
      const workspace = location.pathname.split("/")[2];
      const answer = await fetch(`/api/v1/workspaces/${workspace}/${path}`, {
        method: String(method),
        headers: {
          "Content-Type": "application/json",
          "Workbench-Account": me.id,
        },
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
      if (!answer.ok) throw new Error(`${path}: ${await answer.text()}`);
      return answer.status === 204 ? undefined : answer.json();
    },
    [method, path, body] as const,
  );
}

/** Connects the pretended service, and lets everyone ask it for one kind of help. */
export async function turnOn(
  { page }: Person,
  fake: FakeAI,
  kind: "summaries" | "drafts",
) {
  const service = await request(page, "POST", "ai/services", {
    company: "compatible",
    address: `http://${fake.address}/v1`,
    key: goodKey,
    paid: true,
  });
  const price = { input: 1000, output: 1000 };
  await request(page, "PUT", `ai/services/${service.id}/price`, {
    model: "small",
    price,
  });
  const chosen = { serviceId: service.id, model: "small" };
  await request(page, "PUT", `ai/${kind}`, chosen);
  return service.id as string;
}
