import { expect, test } from "vitest";
import { done } from "./replies";

test("a request can succeed without a reply body", async () => {
  const response = new Response(null, { status: 204 });
  expect(await done(Promise.resolve({ response }))).toEqual({ ok: true });
});

test("a failed request keeps the server's exact message", async () => {
  const response = new Response(null, { status: 409 });
  const error = { code: "conflict", message: "This item changed. Try again." };
  expect(await done(Promise.resolve({ response, error }))).toEqual({
    ok: false,
    message: error.message,
  });
});

test("a rejected request and an invalid error show the same fallback", async () => {
  const response = new Response(null, { status: 500 });
  const fallback = {
    ok: false,
    message: "The server can't be reached. Try again in a moment.",
  };
  expect(await done(Promise.reject(new Error()))).toEqual(fallback);
  const error = { message: "Missing code" };
  expect(await done(Promise.resolve({ response, error }))).toEqual(fallback);
});
