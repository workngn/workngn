import { Component, createContext, type ReactNode } from "react";
import { afterBreak, afterTry, type Net, whole } from "./breaking";
import { CopyDetails } from "./CopyDetails";
import { Button, Buttons, ErrorState, Note } from "./design";
import { focusOn } from "./focus";

/** What isn't sent or saved. It must live outside of the nets, so that it survives a break. */
export type Unsent = {
  isEmpty: () => boolean;
  canReload?: () => boolean;
  /** Notes what is typed in forms. The result keeps what went away with a broken part. */
  beforeBreak: () => () => void;
};
export const UnsentContext = createContext<Unsent>({
  isEmpty: () => true,
  beforeBreak: () => () => {},
});

type Props = {
  /** Which part it is, for the console. */
  name: string;
  /** Another place starts afresh: a broken page is no reason to refuse the next one. */
  place?: string;
  /** "page" is for everything, with only a reload. "line" is for something small. */
  size?: "page" | "part" | "line";
  children: ReactNode;
};

/**
 * If something inside breaks while it is drawn, only this part says so, and the rest goes on.
 * main.tsx writes it to the console.
 */
export class SafetyNet extends Component<Props, Net> {
  static override contextType = UnsentContext;
  declare context: Unsent;
  override state = whole;

  static getDerivedStateFromError(): Partial<Net> {
    return { broken: true };
  }

  /** The forms of the broken part are still there now. */
  override getSnapshotBeforeUpdate(_: Props, before: Net) {
    return this.state.broken && !before.broken
      ? this.context.beforeBreak()
      : null;
  }

  override componentDidCatch() {
    this.setState((net) => afterBreak(net, Date.now()));
  }

  override componentDidUpdate(
    { place }: Props,
    before: Net,
    keep: (() => void) | null,
  ) {
    keep?.();
    // Only if it was broken before, or a place that breaks would start again without end.
    if (before.broken && this.state.broken && place !== this.props.place)
      this.setState({ ...whole, tried: undefined });
  }

  tryAgain = () => {
    this.setState(afterTry(Date.now()));
    focusOn(document.querySelector("main")); // the button is gone
  };

  override render() {
    if (!this.state.broken) return this.props.children;
    const size = this.props.size ?? "part";
    return (
      <Broken
        size={size}
        onlyReload={size === "page" || this.state.again}
        unsent={!this.context.isEmpty()}
        onTry={this.tryAgain}
      />
    );
  }
}

type BrokenProps = {
  size: "page" | "part" | "line";
  onlyReload: boolean;
  unsent: boolean;
  onTry: () => void;
};

/** What stands in the place of a broken part. */
export function Broken({ size, onlyReload, unsent, onTry }: BrokenProps) {
  const title = "Something went wrong here";
  const text = onlyReload
    ? unsent
      ? "Reload the page to go on. Reloading loses what you haven't sent or saved."
      : "Reload the page to go on."
    : unsent
      ? "Try again. What you haven't sent or saved is kept."
      : "Try again. The rest of the page still works.";
  const button = onlyReload ? (
    <Button onClick={() => window.location.reload()}>Reload</Button>
  ) : (
    <Button onClick={onTry}>Try again</Button>
  );
  const actions = (
    <>
      {button}
      <CopyDetails message={title} />
    </>
  );
  if (size === "line")
    return (
      <div className="stack">
        <Note kind="problem">
          <span>
            {title}. {text}
          </span>
        </Note>
        <Buttons>{actions}</Buttons>
      </div>
    );
  const state = (
    <ErrorState title={title} level={2} action={actions}>
      {text}
    </ErrorState>
  );
  return size === "page" ? <main className="notice">{state}</main> : state;
}
