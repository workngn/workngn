// The few parts of Node.js that the tests of the design system use.
// Its full types would be one more library.

declare module "node:fs" {
  export function readFileSync(path: string | URL, encoding: "utf8"): string;
  export function readdirSync(
    path: string,
    settings: { recursive: true; encoding: "utf8" },
  ): string[];
  export function writeFileSync(path: string | URL, text: string): void;
  export function existsSync(path: string | URL): boolean;
}

declare module "node:url" {
  export function fileURLToPath(url: URL): string;
}

declare const process: { env: Record<string, string | undefined> };
