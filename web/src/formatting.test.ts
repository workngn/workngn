import { Lexer } from "marked";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, test, vi } from "vitest";
import { FormattedText } from "./FormattedText";
import { showHidden } from "./showHidden";

/** The HTML a message becomes. Without `<p class="text">` and the space for the numbers of a list. */
const html = (text: string) =>
  renderToStaticMarkup(createElement(FormattedText, { text }));
const show = (text: string) =>
  html(text)
    .replaceAll('<p class="text">', "<p>")
    .replaceAll(/ dir="(auto|ltr)"/g, "") // see formatting.spec.ts
    .replaceAll(/<ol style="[^"]*">/g, "<ol>");
/** How React writes text that is only text. Signs that nobody could see are written out. */
const asTyped = (text: string) => {
  const safe = showHidden(text)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#x27;");
  return `<p>${safe}</p>`;
};
const link = (address: string, text: string) =>
  `<a href="${address}" target="_blank" rel="noopener noreferrer">${text}</a>`;
/** A numbered line of a list. The number is in there twice: for the browser, and as it was typed. */
const numbered = (typed: string, html: string) =>
  `<li value="${Number.parseInt(typed, 10)}" style="list-style-type:&quot;${typed} &quot;">${html}</li>`;
const code = (text: string) =>
  `<pre class="code" tabindex="0"><code>${text}</code></pre>`;

describe("what people can write", () => {
  test.each([
    ["bold", "**a** and __b__", "<strong>a</strong> and <strong>b</strong>"],
    ["italics", "*a* and _b_", "<em>a</em> and <em>b</em>"],
    ["both", "***a***", "<em><strong>a</strong></em>"],
    ["inline code", "run `a **b** <c>`", "run <code>a **b** &lt;c&gt;</code>"],
    ["a link", "[a *b*](https://x.y/z)", link("https://x.y/z", "a <em>b</em>")],
    [
      "an address",
      "see https://x.y/a_b_c.",
      `see ${link("https://x.y/a_b_c", "https://x.y/a_b_c")}.`,
    ],
    [
      "a web address without https",
      "www.example.com",
      link("http://www.example.com/", "www.example.com"),
    ],
    [
      "an email address",
      "a@example.com",
      link("mailto:a@example.com", "a@example.com"),
    ],
    [
      "an address in <>",
      "<https://x.y/>",
      link("https://x.y/", "https://x.y/"),
    ],
  ])("%s", (_name, text, html) => {
    expect(show(text)).toBe(`<p>${html}</p>`);
  });

  test("lists, also inside each other", () => {
    expect(show("- a\n- **b**\n  1. c")).toBe(
      `<ul><li><p>a</p></li><li><p><strong>b</strong></p><ol>${numbered("1.", "<p>c</p>")}</ol></li></ul>`,
    );
  });

  test("a plain line below a list isn't part of its last point", () => {
    expect(show("Plan:\n- a\n- b\nSee c")).toBe(
      "<p>Plan:</p><ul><li><p>a</p></li><li><p>b</p></li></ul><p>See c</p>",
    );
    expect(show("1. a\nSee c\n2. b")).toBe(
      `<ol>${numbered("1.", "<p>a\nSee c</p>")}${numbered("2.", "<p>b</p>")}</ol>`,
    );
    expect(show("- a\n  more of a\n- b")).toBe(
      "<ul><li><p>a\nmore of a</p></li><li><p>b</p></li></ul>",
    );
  });

  test("numbers in a list stay as they were typed", () => {
    for (const typed of [
      ["1.", "3.", "7."],
      ["2024.", "2019."],
      ["3)", "2)"],
      ["0.", "007."],
      ["1.", "1.", "1."],
    ]) {
      const text = typed.map((number) => `${number} a`).join("\n");
      const items = typed.map((number) => numbered(number, "<p>a</p>"));
      expect(show(text)).toBe(`<ol>${items.join("")}</ol>`);
    }
  });

  test("a list has room for its longest number", () => {
    expect(html("1. a\n2024. b")).toContain(
      "padding-inline-start:max(1.75rem, 6ch)",
    );
    expect(html("123456789. a")).toContain(
      "padding-inline-start:max(1.75rem, 11ch)",
    );
  });

  test("quotes, with other parts inside", () => {
    expect(show("> a\n> - b\n\nc")).toBe(
      "<blockquote><p>a</p><ul><li><p>b</p></li></ul></blockquote><p>c</p>",
    );
  });

  test("a quote has only the lines that start with >", () => {
    for (const spaces of [" ", "  ", "   "])
      expect(show(`> a\n${spaces}> b\nc`)).toBe(
        "<blockquote><p>a\nb</p></blockquote><p>c</p>",
      );
    expect(show("> a\nb")).toBe("<blockquote><p>a</p></blockquote><p>b</p>");
    expect(show("> - a\nb\n> c")).toBe(
      "<blockquote><ul><li><p>a</p></li></ul></blockquote><p>b</p><blockquote><p>c</p></blockquote>",
    );
    expect(show("> > a\n> b")).toBe(
      "<blockquote><blockquote><p>a</p></blockquote><p>b</p></blockquote>",
    );
    expect(show("> a\n>\n>b\n\nc")).toBe(
      "<blockquote><p>a\n\nb</p></blockquote><p>c</p>",
    );
  });

  test("bold in languages without spaces between words", () => {
    expect(show("这是**重要**的")).toBe("<p>这是<strong>重要</strong>的</p>");
    expect(show("これは**大事**です")).toContain("<strong>大事</strong>");
    expect(show("นี่คือ**สำคัญ**มาก")).toContain("<strong>สำคัญ</strong>");
  });

  test("code blocks keep every space, and nothing in them is formatted", () => {
    expect(show("```\n  **a**\n\n\t<b>\n```")).toBe(
      code("  **a**\n\n\t&lt;b&gt;"),
    );
    expect(show("a\n```\nb")).toBe(`<p>a</p>${code("b")}`);
  });

  test("the word after ``` is shown, so that no typed text disappears", () => {
    expect(show("```go\na\n```")).toBe(
      `<p class="code-label">go</p>${code("a")}`,
    );
    expect(show("```let a = 1\nlet b```")).toBe(
      `<p class="code-label">let a = 1</p>${code("let b```")}`,
    );
  });

  test("a backslash keeps a sign from formatting", () => {
    expect(show("\\*a\\* \\_b\\_ \\`c\\` \\[d](https://x.y)")).toContain(
      "<p>*a* _b_ `c` [d](",
    );
    expect(show("\\*a*")).toBe("<p>*a*</p>");
    expect(show("\\\\*a\\*")).toBe(asTyped("\\\\*a*"));
    expect(show("\\\\*a*")).toBe("<p>\\\\<em>a</em></p>");
    expect(show("**a \\*b\\* c**")).toBe("<p><strong>a *b* c</strong></p>");
    for (const line of ["- a", "+ a", "* a", "> a", "1. a", "20) a"]) {
      const typed = line.replace(/[-+*>.)]/, "\\$&");
      expect(show(typed)).toBe(asTyped(line));
      expect(show(`**b**\n  ${typed}`)).toContain(
        /^2/.test(line) ? "20\\) a" : asTyped(line).slice(3),
      );
    }
  });
});

describe("what stays as it was typed", () => {
  test.each([
    ["a picture", "![a](https://x.y/z.png)"],
    ["a heading", "# a **b**"],
    ["an underlined heading", "a\n==="],
    ["a line", "a\n\n---\n\nb"],
    ["a table", "| a | b |\n|:--|---|\n| c | d |"],
    ["HTML", "<b>a</b> <img src=x onerror=alert(1)> <!-- b -->"],
    ["a block of HTML", "<div>\n**a**\n</div>"],
    ["HTML signs", "&lt; &amp; &#64; &nbsp;"],
    ["crossed-out text", "~~a~~"],
    ["empty lines and spaces", "a\n\n\n  b\n      c\n\td  e"],
    ["indented lines", "    a\n      b\nc"],
    ["spaces at the end of a line", "a  \nb"],
    ["a backslash at the end of a line", "a \\\nb"],
    [
      "Windows folders and patterns",
      "\\\\server\\share C:\\.ssh \\d+\\.\\d+\\(a\\)",
    ],
    [
      "backslashes that prevent nothing",
      "¯\\_(ツ)_/¯ C:\\_build ana\\*.txt a\\-b \\# c \\[d] \\`",
    ],
    ["a backslash before a lonely sign", "\\-\n\\>\n\\-a\n1\\.5"],
    ["a shrug without its backslash", "¯_(ツ)_/¯"],
    ["names and sums", "snake_case_name, 2 * 3 * 4, a < b > c"],
    ["stars inside words and numbers", "2*3*4 a**b**c 2*x*3 é*é*é"],
    ["a sign on its own: -", "-"],
    ["a sign on its own: >", ">"],
    ["a sign on its own: 1.", "1."],
    ["a sign on its own: ```", "```"],
    ["half of something", "**a *b `c [d]( e"],
    ["a link without text", "[](https://x.y)"],
    ["a link with a space as text", "[ ](https://x.y)"],
    [
      "a link with invisible text",
      "[\u200b\u2060\u00ad\u3164\u2800\ufe0f](https://x.y)",
    ],
    ["a link with invisible bold text", "[**\u200b**](https://x.y)"],
    ["a link with a title", '[a](https://x.y "b")'],
  ])("%s", (_name, text) => {
    expect(show(text)).toBe(asTyped(text));
  });

  test("a to-do box in a list", () => {
    expect(show("- [ ] a\n- [x] b")).toBe(
      "<ul><li><p>[ ] a</p></li><li><p>[x] b</p></li></ul>",
    );
  });

  test("text around a line and after [1]: is still formatted", () => {
    expect(show("**a**\n---\nb")).toBe("<p><strong>a</strong>\n---\nb</p>");
    const line = "- ".repeat(40);
    expect(show(`**a**\n\n${line}\nb`)).toBe(
      `<p><strong>a</strong>\n\n${line}\nb</p>`,
    );
    expect(show("[1]: https://x.y/")).toBe(
      `<p>[1]: ${link("https://x.y/", "https://x.y/")}</p>`,
    );
  });

  test("text between ~~ is still formatted", () => {
    expect(show("~~**a**~~")).toBe("<p>~~<strong>a</strong>~~</p>");
  });

  test("both kinds of new line", () => {
    expect(show("a\r\nb\rc")).toBe("<p>a\nb\nc</p>");
    expect(show("```\r\na\r\nb\r\n```")).toBe(code("a\nb"));
  });
});

describe("links that must not open", () => {
  test.each([
    "javascript:alert(1)",
    "JaVaScRiPt:alert(1)",
    "java&#115;cript:alert(1)",
    "java\\script:alert(1)",
    "\u0001javascript:alert(1)",
    "<java\tscript:alert(1)>",
    "data:text/html,<script>alert(1)</script>",
    "vbscript:a",
    "file:///etc/passwd",
    "ftp://x.y",
    "blob:https://x.y/1",
    "view-source:https://x.y",
    "/api/v1/session",
    "//x.y",
    "x.y",
    "#a",
    "https://",
  ])("[a](%s)", (address) => {
    const text = `[a](${address})`;
    expect(show(text)).toBe(asTyped(text));
  });

  test("nor when written without []", () => {
    for (const text of ["<javascript:alert(1)>", "ftp://x.y/z"])
      expect(show(text)).toBe(asTyped(text));
  });

  test("quotes can't end the address", () => {
    const html = show(
      '[a](https://x.y/"onclick="alert(1)) [b](<https://x.y/" onclick="a>)',
    );
    expect(html).not.toMatch(/<a[^>]*\sonclick/);
  });

  describe("a name that looks like another address shows the real site", () => {
    const evil = "https://evil.example.com/a";
    test.each([
      "https://bank.example.com",
      "bank.example.com",
      "BANK.example.com/evil.example.com",
      "**bank.example.com**",
      "see bank.example.com now",
      "bank\u200b.\u200bexample.com",
      "bank。example。com",
      "bank．example．com",
      "https://localhost",
      "ana@example.com",
      "https://evil.example.com@bank.example.com",
      "https://bank.example.com@evil.example.com",
      "https://bank.example.com\\\\@evil.example.com",
      "evil.example.com@bank",
      "evil.example.com:8080",
      "evil.example.com is bank",
      "bank\u2009.\u2009example\u200a.\u200acom",
      "bank .example .com",
      "bank\u2024example\u2024com", // one dot leader
      "bank\ua4f8example\ua4f8com", // a letter that looks like a dot
      "bank\u0660example\u0660com", // a zero that looks like a dot
      "b\u0430nk", // a Cyrillic a
      "https:\u2215\u2215bank", // other slashes
      "//bank",
      "@bank",
    ])("%s", (name) => {
      expect(show(`[${name}](${evil})`)).toMatch(
        / <bdi class="quiet">\(evil\.example\.com\)<\/bdi><\/a><\/p>$/,
      );
    });

    test("the real site is written like browsers do, so that no letter can mislead", () => {
      // The second p is a Cyrillic letter.
      const site = '<bdi class="quiet">(xn--aple-h6d.example.com)</bdi>';
      const lookalike = "https://ap\u0440le.example.com";
      expect(show(`${lookalike}/a`)).toContain(site);
      expect(show(`[a](${lookalike})`)).not.toContain("<bdi");
      expect(show(`[apple.example.com](${lookalike})`)).toContain(site);
      expect(show("https://xn--aple-h6d.example.com")).not.toContain("<bdi");
    });

    test("a different port is a different site", () => {
      expect(show("[x.y:8080](https://x.y:9090)")).toContain("(x.y:9090)");
      expect(show("[x.y](https://x.y:9090)")).toContain("(x.y:9090)");
      expect(show("[x.y:9090](https://x.y:9090)")).not.toContain("<bdi");
    });

    test("an email shows everyone who gets it", () => {
      const name = "[ana@example.com]";
      for (const more of [
        "mailto:?to=eve@example.com",
        "mailto:ana@example.com?CC=eve@example.com",
        "mailto:ana@example.com?subject=a&bcc=eve@example.com",
        "mailto:ana@example.com,eve@example.com",
      ])
        expect(show(`${name}(${more})`)).toMatch(/eve@example\.com\)<\/bdi>/);
    });

    test("a name that turns text around stays as it was typed", () => {
      for (const sign of ["\u202e", "\u2066", "\u200f", "\u061c"]) {
        const text = `[${sign}moc.knab](https://x.y)`;
        expect(show(text)).toBe(asTyped(text));
      }
    });

    test("also for email addresses, and an address with a name before the @", () => {
      expect(show("[ana@example.com](mailto:eve@example.com)")).toContain(
        "(eve@example.com)</bdi>",
      );
      expect(show("https://bank.example.com@evil.example.com/")).toContain(
        "(evil.example.com)</bdi>",
      );
    });

    test("not when the name is honest", () => {
      for (const text of [
        "[a](https://x.y)",
        "[Read this: it's good...](https://x.y)",
        "[Version 2, a/b and snake_case (new!) \u{1f469}\u200d\u{1f4bb}](https://x.y)",
        "[Cafe\u0301 M\u00fcller](https://x.y)",
        "[\u041f\u0440\u0438\u0432\u0435\u0442 \u043c\u0438\u0440. Hello.](https://x.y)",
        "[\u8fd9\u662f\u6587\u4ef6\u3002](https://x.y)",
        "<mailto:ana@example.com>",
        "[https://x.y/a](https://x.y/b)",
        "[x.y](https://x.y)",
        "[X.y/a](http://x.y/a)",
        "[ana@example.com](mailto:ana@example.com?subject=a)",
        "https://x.y www.x.y ana@example.com",
      ])
        expect(show(text)).not.toContain("<bdi");
    });
  });

  test("a link is never inside another link", () => {
    for (const text of [
      "[a https://b.c d](https://x.y)",
      "[a <https://b.c> d](https://x.y)",
      "[a [b](https://b.c) d](https://x.y)",
      "[a@b.co](https://x.y)",
    ])
      expect(show(text)).not.toMatch(/<a [^>]*>(?:(?!<\/a>).)*<a /);
  });
});

const fill = (part: string) => part.repeat(Math.floor(10_000 / part.length));
const lines = (count: number, line: (n: number) => string) =>
  Array.from({ length: count }, (_, n) => line(n)).join("\n");

describe("text that tries to break the page", () => {
  test.each([
    ["quotes in quotes", fill(">")],
    [
      "quotes in quotes, with a line below",
      `${"> ".repeat(4000)}a\n${fill("b\n").slice(0, 1900)}`,
    ],
    ["lists in quotes", fill("> - ")],
    ["lists in quotes, with lines below", fill("> - > - > - a\nb\n")],
    ["quotes in lists", fill("- > ")],
    ["lists in lists", fill("1. ")],
    [
      "lists in lists, on their own lines",
      lines(130, (n) => `${" ".repeat(n)}- a`),
    ],
    ["quotes, deeper on each line", lines(135, (n) => `${">".repeat(n)} a`)],
    ["stars", fill("*")],
    ["open italics", fill("*a ")],
    ["open bold", fill("**a")],
    ["mixed stars", fill("***a** b ")],
    ["bold in italics in bold", `${"*_".repeat(2500)}a${"_*".repeat(2500)}`],
    [
      "bold and italics in turns",
      `${"**a *b ".repeat(700)}${"c* d** ".repeat(700)}`,
    ],
    ["open bold and italics before pictures", fill("![**a *b ")],
    ["open italics in a table", fill("|*a")],
    ["open brackets", fill("[")],
    ...[
      "- ",
      "* ",
      "+ ",
      "1. ",
      "1) ",
      "> - ",
      "- > ",
      "> 1. ",
      "- + ",
      "1. - ",
      "> ",
    ].flatMap((signs): [string, string][] =>
      [3000, 1000, 19, 9].flatMap((count): [string, string][] => {
        const start = `${signs.repeat(Math.min(count, 6000 / signs.length))}x`;
        const name = `${count} times "${signs}"`;
        const below = "\na".repeat((10_000 - start.length) / 2 - 5);
        return [
          [`${name} with lines below`, start + below],
          [`${name} in the second item`, `- a\n${start}${below}`],
          [`${name} on every line`, fill(`${start}\na\n`) || start],
        ];
      }),
    ),
    ["brackets in brackets", "[".repeat(5000) + "]".repeat(5000)],
    ["open links", fill("[a](")],
    ["links in links", `${"[".repeat(1000)}a${"](https://x.y)".repeat(640)}`],
    ["open pictures", fill("![")],
    ["backticks", lines(140, (n) => "`".repeat(n))],
    ["open code", fill("`a")],
    ["code blocks", fill("```\n")],
    ["open tags", fill("<a ")],
    ["open comments", fill("<!--")],
    ["addresses", fill("http://a.")],
    ["an endless email address", `${fill("a.")}@`],
    ["email addresses", fill("a@a.")],
    ["one long word", fill("a")],
    ["spaces", `a${" ".repeat(9998)}b`],
    ["tabs", `a${"\t".repeat(9998)}b`],
    ["empty lines", `a${"\n".repeat(9998)}b`],
    ["short lines", fill("a\n")],
    ["a table", `|a|\n|-|\n${fill("|a|\n").slice(0, 9900)}`],
    ["a wide table", `${"|a".repeat(2400)}|\n${"|-".repeat(2400)}|\n`],
    [
      "a wide table with many lines",
      `${"|a".repeat(1250)}|\n${"|-".repeat(1250)}|\n${"|\n".repeat(2495)}`,
    ],
    [
      "stars, tags and brackets",
      fill(
        `${"😀!<a \\*".repeat(9)}${"****> ".repeat(100)}${"[*![b](".repeat(100)}+ \n- |-|(`,
      ),
    ],
    ["tiny lists", fill("- a\n")],
    ["open code after backslashes", fill("\\``</")],
    ["open code of every length", fill("a``b```c````d")],
    ["address notes", fill("[a]: b\n")],
    ["backslashes", fill("\\")],
    ["backslashes before stars", fill("\\* ")],
    ["backslashes before quotes", fill("\\>")],
    ["backslashes before lines of a list", fill("\\- a\n")],
    ["zero", fill("\0")],
    ["half an emoji", fill("\ud83d")],
  ])("%s", (_name, text) => {
    const html = show(text);
    // A text that freezes the page takes seconds. GitHub's computers can be a few times slower than ours.
    expect(quickest(() => show(text))).toBeLessThan(400);
    expect(deepest(html)).toBeLessThan(100);
    // Only our own elements.
    expect(
      html.replace(
        /<\/?(p|ul|ol|li|blockquote|pre|code|strong|em|a|bdi)\b[^<>]*>/g,
        "",
      ),
    ).not.toMatch(/[<>]/);
  });

  describe("long real messages stay formatted", () => {
    const words = "We looked at this together and it still needs some work";
    test.each([
      [
        "lists, code and links",
        `${words}:\n\n- first **run** \`make check\` and read [the notes](https://example.com/a)\n- then look at https://example.com/b\n\n\`\`\`go\nfunc main() { fmt.Println(a[1], *b, c_d) }\n\`\`\`\n\n1. one more *thing*\n2. and another\n\n`,
      ],
      [
        "a protocol without empty lines",
        `**Ana**: ${words}, see [the plan](https://example.com/a) and \`run_all\`. It costs 2 * 3 * 4, so a < b & c > d!\n`,
      ],
      ["a list of things to do", `- [ ] **${words}**, ana@example.com\n`],
      ["things to do without a list", `[ ] *${words}* [x] snake_case_name\n`],
      [
        "one long line",
        `${words}, **really**. \\*No stars\\* here (*or* here). `,
      ],
    ])("%s", (_name, part) => {
      const text = fill(part);
      expect(text.length).toBeGreaterThan(9500);
      const once = show(part).match(/<(strong|em|code|a)\b/g)?.length ?? 0;
      const all = show(text).match(/<(strong|em|code|a)\b/g)?.length ?? 0;
      expect(all).toBe(once * (text.length / part.length));
    });
  });

  test("a message with more parts than any real one is plain text", () => {
    const words = (count: number) => "**a** ".repeat(count).trim();
    expect(show(words(999)).match(/<strong>/g)).toHaveLength(999); // and one for the text
    expect(show(words(1000))).toBe(asTyped(words(1000)));
    const list = (count: number) => lines(count, () => "- a");
    expect(show(list(499))).toContain("<ul>"); // each item is two parts
    expect(show(list(500))).toBe(asTyped(list(500)));
  });

  test("a message that takes too much searching is plain text", () => {
    const lonely = (count: number) => `**a** ${"*b ".repeat(count)}`.trim();
    expect(show(lonely(200))).toContain("<strong>");
    expect(show(lonely(700))).toBe(asTyped(lonely(700)));
    const rows = Array.from({ length: 60 }, (_, n) => "`".repeat(n + 1));
    for (const part of [
      "\\& ".repeat(3300), // many small pieces
      "\\[".repeat(300), // each "[" could start a link
      `\n- a${"\na".repeat(2500)}`, // each line could end the list
      rows.join(" "), // each row of backticks could start code
    ]) {
      const text = `**a** ${part}`.trim();
      expect(show(text)).toBe(asTyped(text));
      expect(show(text.slice(0, 200))).toContain("<strong>");
    }
    // It counts for each message on its own.
    for (let n = 0; n < 5; n++) expect(show(lonely(200))).toContain("<strong>");
  });

  test("up to 19 signs for lists and quotes in front of a line are fine", () => {
    expect(show(`${"> ".repeat(19)}a\n\n**b**`)).toContain("<strong>");
    const text = `${"> ".repeat(20)}a\n\n**b**`;
    expect(show(text)).toBe(asTyped(text));
  });

  test("a message is only read again when its text changes", () => {
    // Every live update draws the whole channel again. This is how React marks what it may skip.
    expect(FormattedText).toHaveProperty("$$typeof", Symbol.for("react.memo"));
  });

  test("a message appears as text if the library gives up", () => {
    const broken = vi.spyOn(Lexer.prototype, "blockTokens");
    broken.mockImplementation(() => {
      throw new Error("Infinite loop");
    });
    expect(show("**a** <b>")).toBe(asTyped("**a** <b>"));
    broken.mockRestore();
  });

  test("text that is nested too deeply stays readable", () => {
    expect(show(`${"> ".repeat(500)}hello`)).toContain("hello");
    expect(show(`${"*_".repeat(500)}hello${"_*".repeat(500)}`)).toContain(
      "hello",
    );
    expect(show(`${"- ".repeat(500)}hello`)).toContain("hello");
  });
});

/** The best time of a few tries, in milliseconds, because a busy computer makes some of them slow. */
function quickest(work: () => void) {
  let best = Number.POSITIVE_INFINITY;
  for (let tries = 0; tries < 10 && best > 20; tries++) {
    const started = performance.now();
    work();
    best = Math.min(best, performance.now() - started);
  }
  return best;
}

/** How many elements are inside each other at most. */
function deepest(html: string) {
  let depth = 0;
  let most = 0;
  for (const [tag] of html.matchAll(/<\/?[a-z]+/g)) {
    depth += tag.startsWith("</") ? -1 : 1;
    most = Math.max(most, depth);
  }
  return most;
}

describe("names of people", () => {
  const bo = "0199a7c2-1f3e-7abc-8def-0123456789ab";
  const cy = "0199a7c2-1f3e-7abc-8def-0123456789ac";
  const claude = "0199a7c2-1f3e-7abc-8def-0123456789ad";
  const shown = (text: string) =>
    renderToStaticMarkup(
      createElement(FormattedText, {
        text,
        mentions: [
          { id: bo, name: "Bo <b>" },
          { id: cy, name: "Cy" },
          { id: claude, name: "Claude" },
        ],
        me: cy,
      }),
    )
      .replace('<p class="text">', "")
      .replace("</p>", "")
      .replaceAll(/ dir="(auto|ltr)"/g, "");
  const name = '<span class="w-mention">@Bo &lt;b&gt;</span>';

  test.each([
    ["alone", `<@person:${bo}>`, name],
    ["in bold", `Hi **<@person:${bo}>**!`, `Hi <strong>${name}</strong>!`],
    ["twice", `<@person:${bo}><@person:${bo}>`, name + name],
    ["in a line that is no formatting", `# <@person:${bo}>`, `# ${name}`],
    [
      "the reader",
      `<@person:${cy}>, look`,
      '<span class="w-mention w-mention-me">@Cy</span>, look',
    ],
    [
      "an agent",
      `<@agent:${claude}> hi`,
      '<span class="w-mention w-mention-agent">@Claude</span> hi',
    ],
    [
      "everyone",
      "<@channel> lunch",
      '<span class="w-mention w-mention-everyone">@channel</span> lunch',
    ],
  ])("%s", (_, text, wanted) => {
    expect(shown(text)).toBe(wanted);
  });

  test("code stays code", () => {
    const text = `<@person:${bo}>`;
    expect(shown(`\`${text}\``)).not.toContain("w-mention");
    expect(shown(`\`\`\`\n${text}\n\`\`\``)).not.toContain("w-mention");
  });

  test("an ID of nobody here stays as it was typed", () => {
    const text = `<@person:${bo.replace("b", "c")}>`;
    expect(html(text)).toBe(`<p class="text">${asTyped(text).slice(3)}`);
  });
});

test("signs that nobody could see are written out wherever they stand", () => {
  const sign = "\u200b";
  const mark = "[U+200B]";
  expect(show(`Pay${sign} **now${sign}** \`rm${sign}\``)).toBe(
    `<p>Pay${mark} <strong>now${mark}</strong> <code>rm${mark}</code></p>`,
  );
  expect(show(`\`\`\`sh${sign}\nrm${sign}\n\`\`\``)).toBe(
    `<p class="code-label">sh${mark}</p>${code(`rm${mark}`)}`,
  );
  expect(show(`- a${sign}\n\n> b${sign}`)).toContain(`a${mark}`);
  expect(show(`[plan${sign}](https://x.y/)`)).toContain(`>plan${mark}`);
  // A mark isn't formatting, so it never makes a link out of what was typed.
  expect(show(`${sign}(https://x.y/)`)).toMatch(/^<p>\[U\+200B\]\(<a /);
  const usual = "می\u200cخواهم 👩‍💻";
  expect(show(usual)).toBe(`<p>${usual}</p>`);
});

test("what an agent wrote has no links to click, and shows where they lead", () => {
  const shown = (text: string) =>
    renderToStaticMarkup(
      createElement(FormattedText, { text, plainLinks: true }),
    );
  expect(shown("See https://example.com/a")).toBe(
    '<p class="text">See https://example.com/a</p>',
  );
  expect(shown("[Sign in](https://example.com/a)")).toBe(
    '<p class="text">Sign in <bdi class="quiet">(https://example.com/a)</bdi></p>',
  );
});

describe("pasted lists and rows", () => {
  test.each([["child"], ["child", "another"]])(
    "two spaces keep bullets under their number (case %#)",
    (...children) => {
      const lines = children.map((child) => `  - ${child}`).join("\n");
      const items = children
        .map((child) => `<li><p>${child}</p></li>`)
        .join("");
      expect(show(`1. parent\n${lines}\n2. next`)).toBe(
        `<ol>${numbered("1.", `<p>parent</p><ul>${items}</ul>`)}${numbered("2.", "<p>next</p>")}</ol>`,
      );
    },
  );

  test("a third level stays under the second", () => {
    expect(show("1. parent\n  - child\n    - deeper\n2. next")).toBe(
      `<ol>${numbered("1.", "<p>parent</p><ul><li><p>child</p><ul><li><p>deeper</p></li></ul></li></ul>")}${numbered("2.", "<p>next</p>")}</ol>`,
    );
  });

  test("a dash in the first cell stays in the row", () => {
    const rows = "Item\tCost\n-\t9\nB\t3";
    expect(show(rows)).toBe(asTyped(rows));
  });

  test.each([" ", "\t"])("a dash followed by %j starts each bullet", (gap) => {
    expect(show(`-${gap}one\n-${gap}two`)).toBe(
      "<ul><li><p>one</p></li><li><p>two</p></li></ul>",
    );
  });
});
