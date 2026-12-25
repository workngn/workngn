import { type ReactNode, type RefObject, useEffect, useRef } from "react";

/**
 * The title of a page or step. It takes the focus when it appears, because the button that led here
 * is gone. With "ref", the page can bring the focus back later.
 */
export function FocusHeading(props: {
  ref?: RefObject<HTMLHeadingElement | null>;
  children: ReactNode;
}) {
  const own = useRef<HTMLHeadingElement>(null);
  const heading = props.ref ?? own;
  useEffect(() => heading.current?.focus(), [heading]);
  return (
    <h1 ref={heading} tabIndex={-1}>
      {props.children}
    </h1>
  );
}
