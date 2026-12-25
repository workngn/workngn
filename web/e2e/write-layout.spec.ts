import { startTeam, test } from "./journey";
import { checkLayout } from "./writeLayout";

test("the controls share the line at normal text size", async ({ open }) => {
  const { ana } = await startTeam(open);
  for (const width of [1280, 375]) {
    await ana.page.setViewportSize({ width, height: 900 });
    await checkLayout(ana.writeBox, false);
  }
});
