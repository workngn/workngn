import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";

const here = new URL(".", import.meta.url);
const imports = (file: string) =>
  [
    ...readFileSync(new URL(file, here), "utf8").matchAll(/^import "(.+)";/gm),
  ].map(([, path]) => path);

test("the styles of every page come in one order, before styles.css", () => {
  // index.html loads beforeStart.css by itself.
  const own = ["styles.css", "beforeStart.css"];
  const pages = readdirSync("src", { recursive: true, encoding: "utf8" })
    .filter((file) => /^[^/]+\.css$/.test(file) && !own.includes(file))
    .map((file) => `./${file}`);
  expect(imports("pageStyles.ts").sort()).toEqual(pages.sort());
  const order = imports("main.tsx");
  expect(order).toContain("./pageStyles");
  expect(order.indexOf("./pageStyles")).toBeLessThan(
    order.indexOf("./styles.css"),
  );
});
