import { expect, test } from "vitest";
import type { InboxRow } from "./inbox";
import { isWanted } from "./notices";
import { createTeller, manyNotice, noticeFor } from "./teller";

// Section 5, once the server has decided whose inbox gets the item.
const events: [string, string, boolean, string?][] = [
  ["01 mention", "mention", true],
  ["02 direct message", "direct", true, "conversation"],
  ["03 conversation reply", "reply", true, "conversation"],
  ["04 followed channel reply or agent answer", "reply", false],
  ["05 assignment", "ticket_assigned", true],
  ["06 finished or cancelled ticket", "ticket_finished", false],
  ["07 agent question", "run_asks", true],
  ["08 command approval", "run_asks", true],
  ["09 finished, failed or interrupted run", "run_ended", true],
  ["10 external stop", "run_ended", true],
  ["11 accepted files", "run_accepted", false],
  ["12 private channel removal", "channel_removed", false],
  ["13 agent shared or taken back", "agent_sharing", false],
  ["14 member left open tickets", "member_left", true],
  ["15 AI service needs an owner", "ai_needs_owner", true],
  ["15 connected tool needs an owner", "tool_needs_owner", true],
  ["16 other channel message", "message", false],
];

for (const paused of [false, true]) {
  test.each(events)(
    `%s (paused: ${paused})`,
    async (_, kind, notify, channelId = "channel") => {
      const createdAt = "2026-01-01T00:00:00Z";
      const choice = {
        off: false,
        hideText: false,
        pausedUntil: paused ? "2026-01-02T00:00:00Z" : undefined,
      };
      const rows: InboxRow[] = [];
      const shown: string[] = [];
      const gone: string[] = [];
      const teller = createTeller({
        list: async () => ({ ok: true, rows, earlier: false }),
        isWanted: () => isWanted(choice, Date.parse(createdAt)),
        isLookedAt: () => false,
        isDirect: (item) => item.channelId === "conversation",
        noticeFor: (item) => noticeFor(item, "/w", [], []),
        manyNotice: (count) => manyNotice(count, "/w"),
        claim: async (ids) => ids,
        wait: async () => {},
        show: ({ id }) => {
          shown.push(id);
          return () => gone.push(id);
        },
      });
      async function change(mark: string) {
        teller.changed(mark);
        await new Promise((resolve) => setTimeout(resolve));
      }
      await change("empty");
      rows.push({ id: "1", kind, createdAt, done: false, channelId });
      await change("new");
      expect(shown).toEqual(notify && !paused ? ["1"] : []);
      rows.pop();
      await change("read");
      expect(gone).toEqual(shown);
      teller.stop();
    },
  );
}
