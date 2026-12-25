// Lists every standard emoji, for internal/messages/emoji.txt. Usage: node scripts/emoji.mjs
// Node knows Unicode's list, but only answers whether something is on it. So this tries everything
// that could be. Run it again with a newer Node when there are new emoji.
import { writeFileSync } from "node:fs";

const isEmoji = (text) => /^\p{RGI_Emoji}$/v.test(text);
const tones = ["", "🏻", "🏼", "🏽", "🏾", "🏿"];
const joined = (...parts) => parts.join("\u200d");
const all = new Set();
const add = (text) => isEmoji(text) && all.add(text);

// Single ones, such as 👍 and ❤️, with skin tones. A tone alone isn't a reaction.
const parts = []; // what a joined one can be made of
const people = []; // what can have a skin tone
for (let code = 0x23; code < 0x20000; code++) {
  const text = String.fromCodePoint(code);
  if (!/^\p{Emoji}$/v.test(text) || tones.includes(text)) continue;
  add(text) || add(`${text}\ufe0f`);
  add(`${text}\ufe0f\u20e3`); // a key, such as 1️⃣
  for (const tone of tones.slice(1)) add(text + tone);
  if (/^\p{Emoji_Modifier_Base}$/v.test(text)) people.push(text);
  if (/^\p{Extended_Pictographic}$/v.test(text)) parts.push(...(isEmoji(text) ? [text] : [`${text}\ufe0f`]));
}

// Flags: two letters, or a black flag with the hidden name of a region.
const letters = Array.from({ length: 26 }, (_, i) => String.fromCodePoint(0x1f1e6 + i));
for (const one of letters) for (const two of letters) add(one + two);
for (const region of ["gbeng", "gbsct", "gbwls"])
  add(`🏴${[...region].map((c) => String.fromCodePoint(0xe0000 + c.charCodeAt(0))).join("")}\u{e007f}`);

// Joined ones, such as 👩🏽‍💻. Most of the longer ones begin with a shorter one.
const toned = people.flatMap((person) => tones.map((tone) => person + tone));
const pieces = [...new Set([...parts, ...toned])];
let last = pieces;
while (last.length) {
  const longer = last.flatMap((start) => pieces.map((part) => joined(start, part))).filter(isEmoji);
  longer.forEach(add);
  last = longer;
}

// The others have a person at both ends. One pair of skin tones finds what can be between them.
const between = new Set();
for (const middle of parts)
  for (const one of people)
    for (const two of people)
      if (isEmoji(joined(`${one}🏻`, middle, `${two}🏼`))) between.add(middle);
for (const one of parts)
  for (const two of parts) if (isEmoji(joined("👩", one, two, "👩"))) between.add(joined(one, two));
const adults = toned.filter((one) => /^[👨👩🧑]/u.test(one));
for (const middle of between)
  for (const one of adults) for (const two of adults) add(joined(one, middle, two));
for (const one of adults)
  for (const two of adults)
    for (const child of ["👦", "👧", "🧒"])
      for (const more of ["", "\u200d👦", "\u200d👧", "\u200d🧒"]) add(joined(one, two, child) + more);

const lines = Map.groupBy([...all].sort(), (text) => text.codePointAt(0));
writeFileSync(
  new URL("../internal/messages/emoji.txt", import.meta.url),
  `${[...lines.values()].map((line) => line.join(" ")).join("\n")}\n`,
);
console.log(`${all.size} emoji of Unicode ${process.versions.unicode}`);
