import { expect, test, vi } from "vitest";
import { lostDecision } from "./asking";
import type { Ticket, TicketResult } from "./tickets";
import { useMoves } from "./useMoves";

// Apply the hook's map updates in place so the test can read the latest state.
vi.mock("react", () => ({
  useEffect: () => undefined,
  useRef: (current: unknown) => ({ current }),
  useState: (state: Map<string, unknown>) => [
    state,
    (update: (old: typeof state) => typeof state) => {
      const next = update(state);
      if (next === state) return;
      state.clear();
      for (const [key, value] of next) state.set(key, value);
    },
  ],
}));

test("a failed correction still says why after the first move was saved", async () => {
  vi.stubGlobal("window", globalThis);
  try {
    const before = { id: "t", version: 1, status: "todo" } as Ticket;
    const saved = { ...before, version: 2, status: "backlog" } as Ticket;
    const change = vi
      .fn<() => Promise<TicketResult>>()
      .mockResolvedValueOnce({ ok: true, ticket: saved })
      .mockResolvedValueOnce({ ok: false, message: "Offline" });
    const refused = vi.fn();
    // biome-ignore lint/correctness/useHookAtTopLevel: React is only pretended here
    const moves = useMoves(new Map(), change, vi.fn(), refused);
    moves.move(before, { status: "backlog", place: {} });
    moves.move(before, { status: "todo", place: {} });
    await vi.waitFor(() => expect(refused).toHaveBeenCalledOnce());
    expect(moves.feedback(saved).problem).toBe("Offline");
    expect(moves.feedback({ ...saved, version: 3 }).problem).toBeUndefined();

    // A lost start leaves one doubt on the card, until news about the ticket arrives.
    change.mockResolvedValueOnce(lostDecision());
    moves.move(saved, { status: "todo", place: {} });
    await vi.waitFor(() => expect(refused).toHaveBeenCalledTimes(2));
    expect(moves.feedback(saved)).toEqual({
      notice: lostDecision().message,
    });
    expect(moves.feedback({ ...saved, version: 3, status: "todo" })).toEqual({
      notice: "This ticket is now in Todo.",
    });
  } finally {
    vi.unstubAllGlobals();
  }
});
