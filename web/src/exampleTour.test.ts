import { expect, test, vi } from "vitest";
import { exampleWindows, saveExample } from "./exampleTour";
import { createWorkspaces, type ExampleDecision } from "./workspaces";

const shop = { id: "1", name: "Shop", role: "owner", files: false } as const;

function server(state?: "open" | ExampleDecision) {
  return createWorkspaces("http://test.local", "a", vi.fn(), async (req) => {
    if (req instanceof Request && req.method === "GET")
      return Response.json({ workspaces: [{ ...shop, example: state }] });
    throw new Error("reply lost");
  });
}

test("check a lost reply before asking for a retry", async () => {
  expect(await saveExample(server("open"), "1", "accepted")).toMatchObject({
    ok: false,
    message: expect.stringMatching(/not saved.*try again/i),
  });
  expect(await saveExample(server("accepted"), "1", "accepted")).toEqual({
    ok: true,
  });
  expect(await saveExample(server(), "1")).toEqual({ ok: true });
});

test("a late decision explains that the example is gone", async () => {
  expect(await saveExample(server(), "1", "sent_back")).toMatchObject({
    ok: false,
    gone: true,
    message: expect.stringContaining("removed"),
  });
});

test("another window hears about changes only to this example", async () => {
  const first = exampleWindows("1", vi.fn());
  const heard = vi.fn();
  const second = exampleWindows("1", heard);
  const other = vi.fn();
  const third = exampleWindows("2", other);
  try {
    first.changed();
    await vi.waitFor(() => expect(heard).toHaveBeenCalledOnce());
    expect(other).not.toHaveBeenCalled();
  } finally {
    first.close();
    second.close();
    third.close();
  }
});
