import { startTeam, test } from "./journey";

test("a page keeps receiving changes after repeated disconnections", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  for (let day = 1; day <= 5; day++) {
    await bo.loseConnection("now", true);
    const missed = `While away on day ${day}`;
    await ana.say(missed);
    await ana.hasSentAll();
    await bo.getConnectionBack();
    await bo.sees(missed);

    const live = `Back on day ${day}`;
    await ana.say(live);
    await bo.sees(live);
  }
});
