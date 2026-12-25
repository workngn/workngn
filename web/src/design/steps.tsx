// Steps that somebody does one after the other, like what an agent needs before it can work.
import { Children, type ReactNode } from "react";
import { Icon } from "./icons";

export type StepState = "done" | "next" | "later";

const words: Record<StepState, string> = {
  done: "Done",
  next: "Next",
  later: "Later",
};

/**
 * The steps in the order in which somebody does them. Each child is a Step. The numbers come
 * from the order, so a step never carries its own.
 */
export function Steps(props: { children: ReactNode }) {
  return (
    <ol className="w-steps">
      {Children.map(props.children, (child, index) => (
        <li className="w-steps-place" data-number={index + 1}>
          {child}
        </li>
      ))}
    </ol>
  );
}

/**
 * One step. A done one is quiet and has a tick. The next one is strong and shows its
 * children: what to do, a command to type, a link or a button. A later one shows only its
 * name, so nobody reads ahead of what they can do now.
 */
export function Step(props: {
  name: string;
  state: StepState;
  children?: ReactNode;
}) {
  const { state } = props;
  return (
    <div
      className={`w-step w-step-${state}`}
      aria-current={state === "next" ? "step" : undefined}
    >
      <span className="w-step-sign">
        {state === "done" && <Icon name="finished" size={12} />}
      </span>
      <div className="w-step-body">
        <p className="w-step-name">
          <span className="w-hidden-text">{words[state]}: </span>
          {props.name}
        </p>
        {state === "next" && props.children}
      </div>
    </div>
  );
}
