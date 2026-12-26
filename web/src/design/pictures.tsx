import type { ReactNode } from "react";

// The brand's own drawings: one unbroken line on soft shapes. Drawn by us.
// The colors have a second value, so a saved picture also works without tokens.css.
const ink = {
  fill: "none",
  stroke: "var(--w-text, #1c2230)",
  strokeWidth: 3.5,
  strokeLinecap: "round",
  strokeLinejoin: "round",
} as const;
const pale = { ...ink, stroke: "var(--w-control-border, #808a9e)" };
const brand = { ...ink, stroke: "var(--w-brand, #ff6b4a)", strokeWidth: 5 };

type PictureProps = { width?: number; title: string };

function Picture(
  props: PictureProps & { box: [number, number]; children: ReactNode },
) {
  const [w, h] = props.box;
  const width = props.width ?? w;
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={width}
      height={(width * h) / w}
      viewBox={`0 0 ${w} ${h}`}
      role={props.title ? "img" : undefined}
      aria-label={props.title || undefined}
      aria-hidden={props.title ? undefined : true}
    >
      {props.children}
    </svg>
  );
}

/** From talk to ticket to result. For the website and the first screens of the product. */
export function TalkToResult(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[560, 360]}
      width={props.width}
      title={
        props.title ??
        "One line draws a speech bubble, then a ticket, then a check mark"
      }
    >
      <circle cx="165" cy="150" r="120" fill="var(--w-action-soft, #e9effd)" />
      <rect
        x="290"
        y="120"
        width="200"
        height="160"
        rx="28"
        fill="var(--w-needs-you-soft, #fff3d9)"
      />
      <circle cx="480" cy="300" r="52" fill="var(--w-good-soft, #e2f4ea)" />
      <path
        d="M118 250L125 210C85 205 60 185 60 150C60 105 95 80 140 80L200 80C245 80 275 105 275 145C275 185 245 210 200 210L160 210L118 250C150 305 225 312 252 282C276 256 240 234 230 262C222 292 300 300 320 250L320 213A12 12 0 0 0 320 189L320 150L460 150L460 189A12 12 0 0 0 460 213L460 250L320 250C330 300 400 325 446 300A34 34 0 1 1 446 302"
        {...ink}
      />
      <path d="M95 125h140M95 152h100M345 182h90M345 206h60" {...pale} />
      <path d="M464 301l12 13 22-27" {...brand} />
    </Picture>
  );
}

/** Nothing waits: a calm line over a hill, into the sun. For empty lists. */
export function NothingWaits(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[320, 200]}
      width={props.width}
      title={props.title ?? "One calm line draws a hill and a sun"}
    >
      <circle cx="226" cy="76" r="56" fill="var(--w-action-soft, #e9effd)" />
      <rect
        x="24"
        y="120"
        width="180"
        height="56"
        rx="28"
        fill="var(--w-good-soft, #e2f4ea)"
      />
      <path
        d="M20 160C60 160 70 112 112 112C154 112 160 160 200 160C250 160 262 132 252 108A28 28 0 1 1 250 104"
        {...ink}
      />
      <path d="M214 78l9 10 17-21" {...brand} strokeWidth={4.5} />
    </Picture>
  );
}

/** Something broke: the line has a gap. For error states. */
export function BrokenLine(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[320, 200]}
      width={props.width}
      title={props.title ?? "A line with a gap in the middle"}
    >
      <circle cx="160" cy="100" r="64" fill="var(--w-problem-soft, #fcebe9)" />
      <path d="M24 100C54 56 86 144 132 104" {...ink} />
      <path d="M188 96C234 56 266 144 296 100" {...ink} />
      <path d="M150 84l-8 14M170 102l8 14" {...brand} strokeWidth={4.5} />
    </Picture>
  );
}

// Six small drawings for the website: one subject each, on a soft shape, with one stroke or dot in the brand color.
const paper = { ...ink, fill: "var(--w-page, #ffffff)" };
const dot = { fill: "var(--w-brand, #ff6b4a)" };
const blue = "var(--w-action-soft, #e9effd)";
const green = "var(--w-good-soft, #e2f4ea)";

/** Team chat: two speech bubbles, the second one new. */
export function SpeechBubbles(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={props.title ?? "Two speech bubbles"}
    >
      <circle cx="78" cy="70" r="58" fill={blue} />
      <path
        d="M40 30h90a16 16 0 0 1 16 16v28a16 16 0 0 1-16 16H76l-22 18 4-18H40a16 16 0 0 1-16-16V46a16 16 0 0 1 16-16z"
        {...paper}
      />
      <path d="M46 52h78M46 70h50" {...pale} />
      <path
        d="M162 62h50a12 12 0 0 1 12 12v22a12 12 0 0 1-12 12h-6l4 14-18-14h-20a12 12 0 0 1-12-12V74a12 12 0 0 1 12-12z"
        {...paper}
      />
      <path d="M168 85h38" {...pale} />
      <circle cx="222" cy="60" r="8" {...dot} />
    </Picture>
  );
}

/** Tickets: a ticket with a check mark. */
export function TicketCheck(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={props.title ?? "A ticket with a check mark"}
    >
      <rect x="66" y="12" width="150" height="116" rx="26" fill={green} />
      <path
        d="M36 36h150v22a12 12 0 0 0 0 24v22H36V82a12 12 0 0 0 0-24z"
        {...paper}
      />
      <path d="M62 60h76M62 80h48" {...pale} />
      <path d="M144 84l9 10 17-21" {...brand} />
    </Picture>
  );
}

/** Coding agents: the sign of an agent above a computer. */
export function AgentAtWork(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={props.title ?? "The sign of an agent above a computer"}
    >
      <circle cx="120" cy="64" r="58" fill={blue} />
      <path d="M120 18l36 21v42l-36 21-36-21V39z" {...paper} />
      <path d="M107 76l13-32 13 32M111.5 65h17" {...ink} />
      <path d="M52 124h136" {...ink} />
      <path d="M84 124v-8h72v8" {...pale} />
      <circle cx="170" cy="26" r="8" {...dot} />
    </Picture>
  );
}

/** Your server: three shelves, the first one busy. */
export function OwnServer(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={props.title ?? "A server with three shelves"}
    >
      <circle cx="120" cy="70" r="60" fill={blue} />
      <rect x="58" y="20" width="124" height="30" rx="8" {...paper} />
      <rect x="58" y="55" width="124" height="30" rx="8" {...paper} />
      <rect x="58" y="90" width="124" height="30" rx="8" {...paper} />
      <path d="M98 35h66M98 70h66M98 105h66" {...pale} />
      <circle cx="77" cy="35" r="5" {...dot} />
      <circle cx="77" cy="70" r="4" {...ink} />
      <circle cx="77" cy="105" r="4" {...ink} />
    </Picture>
  );
}

/** Your code to read: a page of code. */
export function CodePage(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={props.title ?? "A page of code"}
    >
      <rect x="36" y="22" width="168" height="98" rx="26" fill={green} />
      <path d="M78 12h60l26 26v90H78z" {...paper} />
      <path d="M138 12v26h26" {...ink} />
      <path d="M108 68l-13 14 13 14M134 68l13 14-13 14" {...ink} />
      <path d="M126 62l-10 40" {...brand} strokeWidth={4} />
    </Picture>
  );
}

/** Your computer: the sign of an agent on its screen. */
export function OwnComputer(props: Partial<PictureProps>) {
  return (
    <Picture
      box={[240, 140]}
      width={props.width}
      title={
        props.title ?? "A computer with the sign of an agent on its screen"
      }
    >
      <circle cx="120" cy="62" r="58" fill={blue} />
      <rect x="60" y="20" width="120" height="82" rx="9" {...paper} />
      <path d="M40 118h160" {...ink} />
      <path d="M60 102l-12 16M180 102l12 16" {...pale} />
      <path d="M120 39l19 11v22l-19 11-19-11V50z" {...ink} />
      <circle cx="120" cy="61" r="5" {...dot} />
    </Picture>
  );
}
