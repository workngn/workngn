import { drawing } from "../design.ts";
import { html } from "../html.ts";

// A state is always a sign and a word, never only a color. Amber isn't used here:
// in the product it means "needs you".

export const worksToday = html`<span class="w-label w-label-good">${drawing("icon-finished")}Works today</span>`;
export const planned = html`<span class="w-label">${drawing("icon-waiting")}Planned</span>`;
