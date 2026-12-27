import { type ComponentProps, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Button, OneOf } from "./design";
import { RunQuestion } from "./RunQuestion";
import type { Run, Tickets } from "./tickets";

let choose: (value: string) => void;
const scrollIntoView = vi.fn();

vi.mock("./design", async (load) => {
  const design = await load<typeof import("./design")>();
  return {
    ...design,
    OneOf(props: ComponentProps<typeof OneOf>) {
      choose = props.onChange;
      return createElement(design.OneOf, props);
    },
    Button(props: ComponentProps<typeof Button>) {
      if (props.type === "submit" && props.ref && typeof props.ref === "object")
        props.ref.current = { scrollIntoView } as unknown as HTMLButtonElement;
      return createElement(design.Button, props);
    },
  };
});

test("choosing an answer brings the send button into view", () => {
  const agent = {
    id: "a",
    name: "Finch",
    ownerId: "sam",
    users: [{ id: "bo", name: "Bo" }],
  } as Agent;
  renderToStaticMarkup(
    createElement(RunQuestion, {
      accountId: "sam",
      agents: [agent],
      run: {
        id: "r",
        state: "paused",
        agent: { id: agent.id, name: agent.name },
        question: {
          number: 1,
          kind: "question",
          text: "Which?",
          choices: ["First", "Last"],
          askedAt: "2026-12-25T10:00:00Z",
        },
      } as Run,
      api: {} as Tickets,
      address: "",
      onChange: () => {},
    }),
  );
  expect(scrollIntoView).not.toHaveBeenCalled();
  choose("0");
  expect(scrollIntoView).toHaveBeenCalledWith({ block: "nearest" });
  choose("another");
  expect(scrollIntoView).toHaveBeenCalledTimes(2);
});
