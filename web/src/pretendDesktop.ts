import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const read = (file: string) =>
  readFileSync(new URL(`../../desktop/pages/${file}`, import.meta.url), "utf8");
const html = read("index.html");
const script = read("own.js");

type Listener = (event: {
  preventDefault(): void;
  stopPropagation?(): void;
}) => void;

class Part {
  get text(): string {
    return this.textContent;
  }

  find(tag: string): Part[] {
    return this.children.flatMap((p) => (p.tag === tag ? [p] : p.find(tag)));
  }

  querySelectorAll(tag: string) {
    return this.find(tag);
  }

  className = "";
  isEqualNode(other: Part): boolean {
    return (
      this.tag === other.tag &&
      this.className === other.className &&
      this.attributes.size === other.attributes.size &&
      [...this.attributes].every(
        ([name, value]) => other.getAttribute(name) === value,
      ) &&
      this.contents.length === other.contents.length &&
      this.contents.every((item, i) => {
        const next = other.contents[i];
        return typeof item === "string"
          ? item === next
          : next instanceof Part && item.isEqualNode(next);
      })
    );
  }

  hidden: boolean;
  checked = false;
  value = "";
  private contents: (string | Part)[] = [];
  get children() {
    return this.contents.filter((item) => typeof item !== "string");
  }
  get textContent(): string {
    return this.contents
      .map((item) => (typeof item === "string" ? item : item.textContent))
      .join("");
  }
  set textContent(value: string) {
    this.contents = [value ?? ""];
  }
  get parentElement() {
    return this.parent;
  }
  append(...items: (Part | string)[]) {
    for (const item of items) {
      if (typeof item !== "string") {
        if (item.parent)
          item.parent.contents = item.parent.contents.filter(
            (child) => child !== item,
          );
        item.parent = this;
      }
      this.contents.push(item);
    }
  }
  before(item: Part) {
    const home = this.parent;
    if (!home) return;
    home.append(item);
    home.contents.pop();
    home.contents.splice(home.contents.indexOf(this), 0, item);
  }
  replaceChildren(...items: (Part | string)[]) {
    this.contents = [];
    this.append(...items);
  }
  onclick?: () => void;
  scrollIntoView() {}
  hasAttribute(name: string) {
    return this.attributes.has(name);
  }
  attributes = new Map<string, string>();
  listeners = new Map<string, Listener[]>();
  classList = {
    toggle: (name: string, on: boolean) =>
      on ? this.classes.add(name) : this.classes.delete(name),
  };
  classes: Set<string>;
  id: string;
  tag: string;
  parent: Part | undefined;
  focus: () => void;
  submit: boolean;

  constructor(
    tag: string,
    source: string,
    parent: Part | undefined,
    focus: () => void,
  ) {
    this.tag = tag;
    this.parent = parent;
    this.focus = focus;
    this.submit = source.includes('type="submit"');
    this.hidden = /\shidden\b/.test(source);
    this.id = /\sid="([^"]+)"/.exec(source)?.[1] ?? "";
    this.classes = new Set(/\sclass="([^"]+)"/.exec(source)?.[1]?.split(" "));
  }

  get visible(): boolean {
    return !this.hidden && (!this.parent || this.parent.visible);
  }

  get page(): string {
    return ["section", "form"].includes(this.tag)
      ? this.id
      : (this.parent?.page ?? "");
  }

  setAttribute(name: string, value: unknown) {
    this.attributes.set(name, String(value));
  }

  getAttribute(name: string) {
    return this.attributes.get(name) ?? null;
  }

  removeAttribute(name: string) {
    this.attributes.delete(name);
  }

  addEventListener(event: string, listener: Listener) {
    this.listeners.set(event, [...(this.listeners.get(event) ?? []), listener]);
  }

  /** As a browser does it: whatever the button stands in hears of it first. A click by keyboard has no detail. */
  press({ detail = 0, repeat = false } = {}) {
    const way: Part[] = [];
    for (let part = this.parent; part; part = part.parent) way.unshift(part);
    const heard = (event: string, fields: object) => {
      let goesOn = true;
      const stop = () => {
        goesOn = false;
      };
      for (const part of way)
        for (const run of part.listeners.get(event) ?? [])
          run({ ...fields, preventDefault: stop, stopPropagation: stop });
      return goesOn;
    };
    if (detail) heard("pointerdown", {});
    else if (!heard("keydown", { key: "Enter", repeat })) return;
    if (heard("click", { detail })) this.fire("click");
  }

  select() {} // marks the text of a field, which nothing here checks

  fire(event: string, fields = {}) {
    if (event === "click") this.onclick?.();
    let prevented = false;
    for (const run of this.listeners.get(event) ?? [])
      run({
        ...fields,
        preventDefault: () => {
          prevented = true;
        },
      });
    if (event === "submit" && !prevented)
      throw Error("The form would reload the page");
    return prevented;
  }
}

export function pretendDesktop() {
  const parts: Part[] = [];
  const stack: Part[] = [];
  let active: Part | undefined;
  // The static markup has explicit closing tags except for void and self-closing elements.
  const markup = html.matchAll(/<(\/?)(\w+)[^>]*>|[^<]+/g);
  for (const [source, close, tag] of markup) {
    if (!tag) {
      const parent = stack.at(-1);
      if (parent) parent.append(source.trim());
    } else if (close) stack.pop();
    else {
      const part: Part = new Part(tag, source, stack.at(-1), () => {
        if (part.visible && (tag !== "h1" || source.includes("tabindex")))
          active = part;
      });
      stack.at(-1)?.append(part);
      parts.push(part);
      if (
        !source.endsWith("/>") &&
        !["meta", "link", "img", "input"].includes(tag)
      )
        stack.push(part);
    }
  }

  function one(id: string) {
    const found = parts.find((p) => p.id === id);
    if (!found) throw Error(id);
    return found;
  }
  const document = {
    createElement(tag: string) {
      const part: Part = new Part(tag, "", undefined, () => {
        if (part.visible) active = part;
      });
      return part;
    },
    getElementById: one,
    querySelector: (selector: string) =>
      parts.find((p) => selector === `#${p.page} ${p.tag}`) ??
      parts.find((p) => selector === `#${p.parent?.id} ${p.tag}`),
    querySelectorAll: (selector: string) =>
      parts.filter((p) => p.classes.has(selector.slice(1))),
    get activeElement() {
      return active?.visible ? active : null;
    },
  };
  let time = 0;
  const timers: Array<() => void> = [];
  const calls: Array<{
    request: string;
    content: unknown;
    answer: (value?: unknown) => void;
    fail: (message: string) => void;
  }> = [];
  function invoke(request: string, content: unknown) {
    return new Promise((answer, fail) =>
      calls.push({ request, content: structuredClone(content), answer, fail }),
    );
  }
  const context = {
    scrollTo: () => {},
    document,
    window: { __TAURI_INTERNALS__: { invoke } },
    navigator: { platform: "MacIntel" },
    addEventListener: () => {},
    performance: { now: () => time },
    setTimeout: (run: () => void) => timers.push(run),
  };
  runInNewContext(script, context);
  const { show } = context as typeof context & { show: (view: object) => void };
  return {
    one,
    show,
    calls,
    parts,
    active: () => document.activeElement,
    wait() {
      time += 1100;
      for (const run of timers.splice(0)) run();
    },
    press(id: string) {
      const button = parts.find(
        (p) => p.visible && (p.id === id || (p.submit && p.textContent === id)),
      );
      if (!button) throw Error(`No visible control: ${id}`);
      button.focus();
      if (button.submit) one(button.page).fire("submit");
      else if (button.tag === "input") {
        button.checked = !button.checked;
        button.fire("change");
      } else button.fire("click");
    },
  };
}
