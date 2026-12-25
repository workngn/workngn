import {
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

type Props = {
  label: string;
  open: boolean;
  ref: Ref<HTMLDivElement>;
  children: ReactNode;
};

/**
 * The buttons of one message. Together they are one stop for Tab, so the keyboard gets through a
 * long channel. The arrow keys, Home and End move between them.
 */
export function MessageActions({ label, open, ref, children }: Props) {
  const bar = useRef<HTMLDivElement>(null);
  useImperativeHandle(ref, () => bar.current as HTMLDivElement);
  const [stop, setStop] = useState(0);
  const all = () => [
    ...(bar.current?.querySelectorAll<HTMLElement>("a, button") ?? []),
  ];
  // After every change, because the buttons can come and go.
  useLayoutEffect(() => {
    const buttons = all();
    const now = Math.min(stop, buttons.length - 1);
    buttons.forEach((button, i) => {
      button.tabIndex = i === now ? 0 : -1;
    });
  });

  function move(event: KeyboardEvent) {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey)
      return;
    const buttons = all();
    const now = buttons.indexOf(event.target as HTMLElement);
    const places: Record<string, number> = {
      ArrowRight: now + 1,
      ArrowLeft: now - 1,
      Home: 0,
      End: -1,
    };
    const next = places[event.key];
    if (next === undefined || now < 0) return;
    event.preventDefault();
    buttons.at(next % buttons.length)?.focus();
  }

  return (
    <div
      role="toolbar"
      aria-label={label}
      className={`message-actions${open ? " message-actions-open" : ""}`}
      ref={bar}
      onKeyDown={move}
      onFocus={({ target }) => setStop(Math.max(0, all().indexOf(target)))}
    >
      {children}
    </div>
  );
}
