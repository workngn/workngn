// Someone could hide words in a text that an agent reads and a person doesn't see, or turn the order
// of a line around. These signs show nothing by themselves.
const hidden =
  /[\p{Default_Ignorable_Code_Point}\p{Zl}\p{Zp}\u2800\ufff9-\ufffb\u{13441}\u{13442}\u{16fe4}]|(?![\n\t])\p{Cc}/u;

// Where they belong. Each of these is a pattern of its own.
const usual = [
  // The look of an emoji, and emojis that are joined to one.
  /(?<=\p{Emoji})[\ufe0e\ufe0f]/u,
  /(?<=\p{Extended_Pictographic}[\ufe0f\p{Emoji_Modifier}]?)\u200d(?=\p{Extended_Pictographic})/u,
  // The flags of England, Scotland and Wales: a black flag, and the region in letters that nobody sees.
  /(?<=\u{1f3f4})\u{e0067}\u{e0062}(?:\u{e0065}\u{e006e}\u{e0067}|\u{e0073}\u{e0063}\u{e0074}|\u{e0077}\u{e006c}\u{e0073})\u{e007f}/u,
  // The letters of scripts that join or part them, such as Persian and Hindi.
  /(?<=(?!\p{Script=Latin})[\p{L}\p{M}])[\u200c\u200d](?=(?!\p{Script=Latin})[\p{L}\p{M}])/u,
  // The same at the end of a word: after the sign of Indic scripts that takes a vowel away, and in
  // Arabic letters that stand alone.
  /(?<=[\u094d\u09cd\u0a4d\u0acd\u0b4d\u0bcd\u0c4d\u0ccd\u0d4d\u0dca])[\u200c\u200d](?![\u200c\u200d])/u,
  /(?<=(?=\p{Script=Arabic})\p{L})\u200d(?![\u200c\u200d])/u,
]
  .map((one) => one.source)
  .join("|");

const both = new RegExp(`(${usual})|${hidden.source}`, "gu");

const numberOf = (sign: string) =>
  `U+${(sign.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, "0")}`;

/**
 * The signs of a command that people see, but that plain English doesn't have, each once. Some look
 * exactly like another letter, and some turn the order around.
 */
export const unusualSigns = (text: string) =>
  [...new Set(text.match(/[^\p{ASCII}]/gu))]
    .filter((sign) => showHidden(sign) === sign)
    .map((sign) => ({ sign, number: numberOf(sign) }));

/** Writes out every sign that nobody could see, such as [U+202E]. Everything else stays as it is. */
export const showHidden = (text: string) =>
  text.replace(both, (sign, fine?: string) => {
    if (fine) return sign;
    return `[${numberOf(sign)}]`;
  });
