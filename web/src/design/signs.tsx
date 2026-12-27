/** The logo sign: a W whose last stroke rises like a check mark. A first idea, not final. */
export function Logo(props: { size?: number }) {
  const size = props.size ?? 28;
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 28 28"
      aria-hidden="true"
      focusable="false"
    >
      <rect width="28" height="28" rx="8" fill="var(--w-brand, #ff6b4a)" />
      <path
        d="M6 9.5l4.3 10.5 3.7-8 3.7 8L23 6.5"
        fill="none"
        stroke="var(--w-on-brand, #ffffff)"
        strokeWidth="2.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

/** The logo sign with the name. Its size follows the text size around it. */
export function Wordmark() {
  return (
    <span className="w-wordmark">
      <Logo />
      Workngn
    </span>
  );
}

/** Which of the four colors a person gets. The same name always gets the same one. */
export function personColor(name: string): 1 | 2 | 3 | 4 {
  let sum = 0;
  for (const letter of name) sum += letter.codePointAt(0) ?? 0;
  return ((sum % 4) + 1) as 1 | 2 | 3 | 4;
}

const graphemes = new Intl.Segmenter(undefined, { granularity: "grapheme" });

function initial(name: string) {
  return graphemes.segment(name).containing(0)?.segment.toUpperCase();
}

type SignProps = { name: string; small?: boolean };

/** A person: a filled, rounded square with their first letter. The name stands beside it. */
export function PersonSign({ name, small }: SignProps) {
  const color = personColor(name);
  const classes = ["w-sign", `w-sign-${color}`, small && "w-sign-small"];
  return (
    <span className={classes.filter(Boolean).join(" ")} aria-hidden="true">
      {initial(name)}
    </span>
  );
}

/**
 * Several people who talk together: an outlined, rounded square with how many they are.
 * The names stand beside it.
 */
export function GroupSign({
  count,
  small,
}: {
  count: number;
  small?: boolean;
}) {
  return (
    <span
      className={
        small ? "w-sign w-sign-group w-sign-small" : "w-sign w-sign-group"
      }
      aria-hidden="true"
    >
      {count > 9 ? "9+" : count}
    </span>
  );
}

/**
 * An agent: an outlined shape with six corners. A person is filled and round-cornered,
 * and the logo is a filled square, so the three differ by shape alone, also in grey.
 * Small, it shows a dot instead of the letter. The word "Agent" stands beside the name.
 */
export function AgentSign({
  name,
  small,
  hiddenWord,
}: SignProps & { hiddenWord?: boolean }) {
  const sign = (
    <span
      className={
        small ? "w-sign w-sign-agent w-sign-small" : "w-sign w-sign-agent"
      }
      aria-hidden="true"
    >
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width="100%"
        height="100%"
        viewBox="0 0 36 36"
        aria-hidden="true"
        focusable="false"
      >
        <path
          d="M18 2.5l13.5 7.75v15.5L18 33.5 4.5 25.75v-15.5z"
          fill="none"
          stroke="currentColor"
          strokeWidth={small ? 3.5 : 2.5}
          strokeLinejoin="round"
        />
        {small ? (
          <circle cx="18" cy="18" r="4.5" fill="currentColor" />
        ) : (
          <text
            x="18"
            y="18"
            textAnchor="middle"
            dominantBaseline="central"
            fontSize="15"
            fontWeight="700"
            fill="currentColor"
          >
            {initial(name)}
          </text>
        )}
      </svg>
    </span>
  );
  if (!hiddenWord) return sign;
  return (
    <>
      {sign}
      <span className="w-hidden-text">Agent </span>
    </>
  );
}

/** The word that always follows an agent's name. */
export function AgentWord() {
  return <span className="w-agent-word">Agent</span>;
}
