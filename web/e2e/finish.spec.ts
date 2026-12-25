import { expect } from "@playwright/test";
import { expectSameConversation, numbered } from "./conversation";
import { startTeam, test } from "./journey";

// Phase 1 is finished when these two pass.

test("nothing is lost or repeated while Bo loses the connection", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });

  // Four times, for each kind of loss. TestNothingIsLostOrRepeated has 20 for the server.
  // Each time, both write 5 messages at the same moment, and Bo misses the end of Ana's.
  for (let loss = 0; loss < 4; loss++) {
    const anas = numbered(ana, loss * 5 + 1, loss * 5 + 5);
    const bos = numbered(bo, loss * 5 + 1, loss * 5 + 5);
    const [, , , , last = ""] = anas;
    // Every second time, a message of Bo is saved but he doesn't hear so, and sends it again.
    const when = loss % 2 ? "before an answer" : "now";
    // Every fourth time, nothing tells the browser. The page has to find out by itself.
    const noticed = loss % 4 !== 3;
    async function bosPart() {
      await bo.sayAll(bos.slice(0, 2));
      const lost = bo.loseConnection(when, noticed);
      await bo.sayAll(bos.slice(2));
      await lost;
    }
    await Promise.all([bosPart(), ana.sayAll(anas.slice(0, 3))]);
    await ana.sayAll(anas.slice(3));
    await ana.hasSentAll();
    await bo.doesNotSee(last);
    await bo.getConnectionBack();
    await bo.sendAgain(); // at once, so often before the live updates are back
    await bo.sees(last);
  }

  await expectSameConversation(
    [ana, bo],
    [...numbered(ana, 1, 20), ...numbered(bo, 1, 20)],
  );
});

test("nothing is lost when the server is killed and started again", async ({
  open,
  server,
}) => {
  const { ana, bo } = await startTeam(open);
  const both = [ana, bo];

  await Promise.all(
    both.map((person) => person.sayAll(numbered(person, 1, 20))),
  );
  await server.kill(); // some of the 40 are saved by now, and others are on their way
  for (const person of both) {
    await person.say(`${person.name} 21`);
    await expect(person.button("Try again").last()).toBeVisible();
  }
  await server.start();
  for (const person of both) await person.sendAgain();

  await expectSameConversation(
    [ana, bo],
    both.flatMap((person) => numbered(person, 1, 21)),
  );
});
