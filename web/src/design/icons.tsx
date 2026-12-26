import type { ReactNode } from "react";

// Every icon is drawn by us on a grid of 16, with the color of the text around it.
const line = {
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.75,
  strokeLinecap: "round",
  strokeLinejoin: "round",
} as const;
const full = { fill: "currentColor" } as const;

const drawings = {
  // The seven states of a run. Each has its own shape, so no state needs color.
  waiting: <circle cx="8" cy="8" r="5.5" {...line} />,
  working: (
    <>
      <circle cx="8" cy="8" r="5.5" {...line} />
      <path d="M8 2.5a5.5 5.5 0 0 1 0 11z" {...full} />
    </>
  ),
  // One more, for a run from memory.
  unknown: (
    <circle cx="8" cy="8" r="5.5" {...line} strokeDasharray="2.3 2.02" />
  ),
  "needs-you": <path d="M2 2h12v9H8l-3 3.5V11H2z" {...full} />,
  finished: <path d="M2.5 8.5l3.5 4 7.5-9" {...line} strokeWidth={2.25} />,
  failed: <path d="M3.5 3.5l9 9M12.5 3.5l-9 9" {...line} strokeWidth={2.25} />,
  stopped: <path d="M3.5 3.5h9v9h-9z" {...full} />,
  interrupted: <path d="M1.5 8h4M10.5 8h4M10 2.5l-4 11" {...line} />,
  // Whether something is connected. Three shapes, so no state needs color.
  online: (
    <>
      <circle cx="8" cy="8" r="5.5" {...line} />
      <circle cx="8" cy="8" r="2.5" {...full} />
    </>
  ),
  offline: (
    <circle cx="8" cy="8" r="5.5" {...line} strokeDasharray="2.6 3.16" />
  ),
  disconnected: (
    <>
      <circle cx="8" cy="8" r="5.5" {...line} />
      <path d="M3.5 12.5l9-9" {...line} />
    </>
  ),
  // Something the person has not seen yet. Always with the word "New".
  new: <circle cx="8" cy="8" r="5" {...full} />,
  // Things in the product
  channel: (
    <path
      d="M6 2.5l-1.5 11M11.5 2.5L10 13.5M2.5 5.5H14M2 10.5h11.5"
      {...line}
    />
  ),
  // A channel that only its members see. It stands where the # stands, with the word "Private".
  private: (
    <>
      <path d="M5.25 7.5V5.25a2.75 2.75 0 0 1 5.5 0V7.5" {...line} />
      <path d="M3.75 7.75h8.5v5.5h-8.5z" {...line} fill="currentColor" />
    </>
  ),
  ticket: (
    <path
      d="M2 4h12v2.5a1.5 1.5 0 0 0 0 3V12H2V9.5a1.5 1.5 0 0 0 0-3z"
      {...line}
    />
  ),
  reply: <path d="M6 4L2.5 7.5 6 11M3 7.5h6a4 4 0 0 1 4 4V13" {...line} />,
  // Points to what opens. Its part turns it downward when it is open.
  opens: <path d="M6 3.5L10.5 8 6 12.5" {...line} />,
  // How important a ticket is: one, two or three bars, and a filled square for "urgent".
  "priority-low": (
    <>
      <path d="M2 10h3v4H2z" {...full} />
      <path
        d="M7 7h2.5v6.5H7zM11.5 3.5H14v10h-2.5z"
        {...line}
        strokeWidth={1}
      />
    </>
  ),
  "priority-medium": (
    <>
      <path d="M2 10h3v4H2zM6.5 6.5h3V14h-3z" {...full} />
      <path d="M11.5 3.5H14v10h-2.5z" {...line} strokeWidth={1} />
    </>
  ),
  "priority-high": (
    <path d="M2 10h3v4H2zM6.5 6.5h3V14h-3zM11 3h3v11h-3z" {...full} />
  ),
  "priority-urgent": (
    <path
      d="M3.5 2h9A1.5 1.5 0 0 1 14 3.5v9a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 12.500v-9A1.500 1.500 0 0 1 3.500 2zM7.100 4.250h1.800v4.750H7.100zM7.100 10.250h1.800v1.750H7.100z"
      fillRule="evenodd"
      {...full}
    />
  ),
  // Things to do
  search: (
    <>
      <circle cx="7" cy="7" r="4.5" {...line} />
      <path d="M10.5 10.5L14 14" {...line} />
    </>
  ),
  close: <path d="M4 4l8 8M12 4l-8 8" {...line} />,
  send: <path d="M2 8l11.5-5.5L9.5 14 7.5 9z" {...line} />,
  add: <path d="M8 3v10M3 8h10" {...line} />,
  menu: <path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" {...line} />,
  attach: (
    <path
      d="M13 7.5l-5.2 5.2a3 3 0 01-4.3-4.2l5.4-5.4a2 2 0 012.8 2.8L6.4 11.2a1 1 0 01-1.4-1.4l4.8-4.8"
      {...line}
    />
  ),
  file: <path d="M4 2h5l3 3v9H4zM9 2v3h3" {...line} />,
  download: <path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" {...line} />,
  more: (
    <>
      <circle cx="3.5" cy="8" r="1.25" {...full} />
      <circle cx="8" cy="8" r="1.25" {...full} />
      <circle cx="12.5" cy="8" r="1.25" {...full} />
    </>
  ),
  // Something else must end first: a ring with a bar. Always with the word "Blocked".
  blocked: (
    <>
      <circle cx="8" cy="8" r="5.75" {...line} />
      <path d="M5 8h6" {...line} strokeWidth={2.25} />
    </>
  ),
  about: (
    <>
      <circle cx="8" cy="8" r="5.75" {...line} />
      <path d="M8 7.5v3.5" {...line} />
      <circle cx="8" cy="4.9" r="0.9" {...full} />
    </>
  ),
} satisfies Record<string, ReactNode>;

export type IconName = keyof typeof drawings;
export const iconNames = Object.keys(drawings) as IconName[];

/** A small drawing next to a word. It never stands alone: the word says the same. */
export function Icon(props: { name: IconName; size?: number }) {
  const size = props.size ?? 16;
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 16 16"
      aria-hidden="true"
      focusable="false"
    >
      {drawings[props.name]}
    </svg>
  );
}
