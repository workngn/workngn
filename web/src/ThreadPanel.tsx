import {
  type ReactNode,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useLocation } from "react-router";
import { SidePanel } from "./design";
import { focusAtEnd } from "./MessageRow";
import { SafetyNet } from "./SafetyNet";

const lowWindow = "(max-height: 25rem)"; // as in styles.css
const isLow = () => globalThis.matchMedia?.(lowWindow).matches ?? false;

function watchHeight(listener: () => void) {
  const screen = window.matchMedia(lowWindow);
  screen.addEventListener("change", listener);
  return () => screen.removeEventListener("change", listener);
}

type Props = {
  title: string;
  /** Changes whenever somebody opens the thread, also if it is open already. */
  opened: string;
  onClose: () => void;
  /** Under the title, above the messages: a button and what it opens. */
  top?: ReactNode;
  /** A button for the head, such as "Create ticket". */
  actions?: ReactNode;
  /** The thread. It gets the part that scrolls, and the place for its button to follow it. */
  children: (box: HTMLElement, followPlace: HTMLElement | null) => ReactNode;
};

/**
 * The place beside the channel where a thread opens. On a phone it covers the channel.
 * The side panel closes on Escape. Its body is the part that scrolls.
 */
export function ThreadPanel(props: Props) {
  const { title, opened, onClose, top, actions, children } = props;
  const [followPlace, setFollowPlace] = useState<HTMLElement | null>(null);
  const [box, setBox] = useState<HTMLElement | null>(null);
  const low = useSyncExternalStore(watchHeight, isLow, isLow);
  const heading = useRef<HTMLHeadingElement>(null);

  // With a finger, the box brings up a keyboard, which covers half of what there is to read.
  const reply = useLocation().state?.reply === true;
  // biome-ignore lint/correctness/useExhaustiveDependencies: opening it again counts too
  useEffect(() => {
    if (!box) return;
    const place = box.querySelector<HTMLTextAreaElement>(".write textarea");
    const touch = document.documentElement.hasAttribute("data-touch");
    if (place && (reply || !touch)) focusAtEnd(place);
    else heading.current?.focus();
  }, [box, opened]);

  return (
    <SidePanel
      className="thread"
      title={title}
      onClose={onClose}
      scrollHead={low}
      top={top}
      actions={
        <>
          {actions}
          <div className="follow-place" ref={setFollowPlace} />
        </>
      }
      titleRef={heading}
      bodyRef={setBox}
    >
      {box && (
        <SafetyNet name="a thread" place={opened}>
          {children(box, followPlace)}
        </SafetyNet>
      )}
    </SidePanel>
  );
}
