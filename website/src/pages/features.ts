import { drawing } from "../design.ts";
import { html } from "../html.ts";

export const searchFeatures = [
  [
    "Search",
    "Find messages and tickets by their words, writer, place or date.",
  ],
  [
    "Quick switcher",
    "Jump to any channel, person, project or ticket with the keyboard.",
  ],
] as const;

export type Lines = readonly (readonly [name: string, text: string])[];

export const featureList = (lines: Lines, icon: string) =>
  html`<dl>${lines.map(([name, text]) => html`<div><dt>${drawing(icon)}${name}</dt><dd>${text}</dd></div>`)}</dl>`;
