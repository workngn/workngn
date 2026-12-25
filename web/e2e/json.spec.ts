import { expect } from "@playwright/test";
import { test } from "./journey";

test("the server refuses text after a JSON request", async ({ open }) => {
  const { page } = await open("Ana");
  await page.goto("/");
  const reply = await page.evaluate(async () => {
    const response = await fetch("/api/v1/accounts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{} extra",
    });
    return { status: response.status, problem: await response.json() };
  });
  expect(reply.status).toBe(400);
  expect(reply.problem).toEqual({
    code: "invalid_request",
    message: "The request can't be read.",
  });
});
