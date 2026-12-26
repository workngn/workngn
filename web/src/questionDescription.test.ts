import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { Question } from "./design";

test("a titled question links its group to both the title and the explanation", () => {
  type Props = Omit<Parameters<typeof Question>[0], "children">;
  const Ask = Question as (props: Props) => ReturnType<typeof Question>;
  const html = renderToStaticMarkup(
    createElement(Ask, {
      title: "Stop Finch?",
      text: "This stops work on this ticket.",
      keep: "Keep working",
      onKeep: () => {},
    }),
  );
  const name = html.match(/aria-labelledby="([^"]+)"/)?.[1];
  const description = html.match(/aria-describedby="([^"]+)"/)?.[1];
  expect(html).toContain(`id="${name}">Stop Finch?</h3>`);
  expect(html).toContain(
    `id="${description}">This stops work on this ticket.</p>`,
  );
});
