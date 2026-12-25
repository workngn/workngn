/** Text that is already HTML. Everything else is made safe before it goes into a page. */
export class Html {
  readonly text: string;
  constructor(text: string) {
    this.text = text;
  }
}

type Value = Html | string | number | false | undefined | Value[];

/** Makes special characters show as they are, also in RSS. */
export const safe = (text: string) =>
  text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");

function toText(value: Value): string {
  if (value instanceof Html) return value.text;
  if (Array.isArray(value)) return value.map(toText).join("");
  if (value === undefined || value === false) return "";
  return safe(String(value));
}

/** Writes HTML: html`<h1>${title}</h1>`. Every inserted text is made safe. */
export const html = (parts: TemplateStringsArray, ...values: Value[]) =>
  new Html(
    parts
      .map((part, i) => part + (i < values.length ? toText(values[i]) : ""))
      .join(""),
  );
