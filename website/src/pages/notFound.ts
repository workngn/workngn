import { drawing } from "../design.ts";
import { html } from "../html.ts";
import type { Page } from "./layout.ts";

export const notFoundPage = (): Page => ({
  path: "/404.html",
  title: "Page not found",
  description: "There is nothing at this address.",
  main: html`<div class="wide">
<div class="w-state">
${drawing("broken-line")}
<h1>This page doesn't exist</h1>
<p class="w-state-text">The address may be mistyped, or the page was removed.</p>
<div class="w-buttons"><a class="w-button w-button-main" href="/">Go to the home page</a><a class="w-button" href="/changelog/">Read the changelog</a></div>
</div>
</div>`,
});
