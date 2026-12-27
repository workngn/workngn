import { deepStrictEqual as equal, match, ok } from "node:assert";
import { test } from "vitest";
import { createIcon } from "./desktopApp";
import { pretendDesktop } from "./pretendDesktop";
import { noticeFor } from "./teller";

const createdAt = "2027-01-02T09:12:00Z";

function messagePage(id: string, threadId?: string) {
  return noticeFor(
    {
      id,
      kind: threadId ? "mention" : "direct",
      createdAt,
      channelId: "chat",
      message: {
        id,
        number: Number(id),
        threadId,
        author: { id: "a", name: "Ana" },
        text: "Can you look?",
        sentAt: createdAt,
      },
    },
    "/w/team",
    [],
    [],
  ).page;
}

// Known failure. The address ends at the conversation.
test.fails("a direct notification identifies the message", () => {
  ok(messagePage("1") !== messagePage("2"));
});

// Known failure. Both mentions lead to the thread root.
test.fails("a mention identifies the reply in its thread", () => {
  ok(messagePage("1", "root") !== messagePage("2", "root"));
});

test("an assignment notification opens its ticket in its workspace", () => {
  const item = { id: "n", kind: "ticket_assigned", createdAt, about: "p/t" };
  equal(noticeFor(item, "/w/team", [], []).page, "/w/team/p/p/t/t");
});

test("signing out drops a queued inbox count", async () => {
  const counts: number[] = [];
  const icon = createIcon(async (count) => {
    counts.push(count);
  });
  icon.show(1);
  icon.show(2);
  icon.end();
  await new Promise((done) => setTimeout(done));
  equal(counts, [1, 0]);
});

function windowOfApp() {
  const app = pretendDesktop();
  equal(app.calls.shift()?.request, "own_view");
  return app;
}

test("a different run needs a fresh quit decision", () => {
  const { show, press, wait, one, calls } = windowOfApp();
  show({ page: "quit", computer: { work: ["APP-1"] } });
  wait();
  show({ page: "quit", computer: { work: ["APP-2"] } });
  match(one("x-text").text, /working on APP-2/);
  press("x-yes");
  equal(calls.length, 0);
  wait();
  press("x-yes");
  equal(calls[0]?.request, "own_quit");
  equal(calls[0]?.content, { yes: true });
});

test("the app warns where source code can go before connecting", () => {
  const { show, one } = windowOfApp();
  show({
    page: "computer",
    computer: { state: "question", server: "example.com", number: 1 },
  });
  ok(one("yes").visible && one("q-server").visible);
  equal(one("q-server").text, "example.com");
  match(one("question").text, /folders that you allow later/);
  match(one("question").text, /logs .*go to this server.*include source code/);
});

test("the copy from before a restore can be selected for opening", () => {
  const { show, one, press, wait, calls } = windowOfApp();
  const copy = {
    why: "opening",
    name: "before-opening-1",
    opens: true,
    made: 1700000000000,
    files: 1,
    size: 1000,
  };
  show({ page: "backups", backups: { runs: true, kept: 3, list: [copy] } });
  const list = one("b-others");
  match(list.text, /Before you opened another backup/);
  const open = list.find("button")[0];
  ok(open?.visible);
  open.fire("click");
  match(one("restore").text, /saves what is there now first/);
  wait();
  press("restore-yes");
  equal(calls[0]?.request, "own_open_backup");
  equal(calls[0]?.content, { name: copy.name });
});
