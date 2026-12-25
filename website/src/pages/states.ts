import { drawing } from "../design.ts";
import type { Label } from "../entries.ts";
import { html } from "../html.ts";

// A state is always a sign and a word, never only a color. Amber isn't used here:
// in the product it means "needs you".

export const worksToday = html`<span class="w-label w-label-good">${drawing("icon-finished")}Works today</span>`;
export const planned = html`<span class="w-label">${drawing("icon-waiting")}Planned</span>`;

const looks: Record<Label, [kind: string, icon: string]> = {
  New: ["w-label-active", "icon-add"],
  Improved: ["", "icon-working"],
  Fixed: ["w-label-good", "icon-finished"],
};

export const labelList = (labels: Label[]) =>
  html`<span class="labels">${labels.map((label) => {
    const [kind, icon] = looks[label];
    return html`<span class="w-label ${kind}">${drawing(icon)}${label}</span> `;
  })}</span>`;
