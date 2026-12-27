// The Unicode blocks for right-to-left scripts, including presentation forms.
// Digits, punctuation and accents on their own don't set the direction.
export const hasRightToLeft = (name: string) =>
  /(?=\p{L})[\u0590-\u08ff\ufb1d-\ufdff\ufe70-\ufefc\u{10800}-\u{10fff}\u{1e800}-\u{1efff}]/u.test(
    name,
  );

/** Keep a name separate from its neighbours when only plain text is possible. */
export const nameInList = (name: string) =>
  hasRightToLeft(name) ? `\u2068${name}\u2069` : name;
