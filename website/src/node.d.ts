// The few parts of Node.js that this folder uses. Its full types would be one more library.

declare const process: {
  env: Record<string, string | undefined>;
  exitCode: number;
  argv: string[];
};

interface ImportMeta {
  dirname: string;
  /** True in the file that was started, false in a file that was imported. */
  main: boolean;
}

declare module "node:fs" {
  export function readdirSync(folder: string): string[];
  export function readFileSync(file: string): Uint8Array<ArrayBuffer>;
  export function readFileSync(file: string, encoding: "utf8"): string;
  export function mkdirSync(folder: string, how: { recursive: true }): void;
  export function rmSync(
    path: string,
    how: { recursive: true; force: true },
  ): void;
  export function statSync(path: string): { isDirectory(): boolean };
  export function writeFileSync(file: string, data: string | Uint8Array): void;
}

declare module "node:path" {
  export function join(...parts: string[]): string;
  export function dirname(path: string): string;
  export function basename(path: string): string;
}

declare module "node:http" {
  type Request = {
    url: string;
    method: string;
    headers: Record<string, string | undefined>;
    on(event: "data", listener: (part: Uint8Array) => void): void;
    on(event: "end", listener: () => void): void;
  };
  type Answer = {
    writeHead(status: number, headers: Record<string, string>): Answer;
    end(body?: string | Uint8Array): void;
  };
  export function createServer(
    onRequest: (request: Request, answer: Answer) => void,
  ): {
    keepAliveTimeout: number;
    listen(port: number, host: string, ready: () => void): void;
    on(event: "error", listener: (problem: Error) => void): void;
    address(): { port: number };
    close(): void;
  };
}

declare module "node:zlib" {
  export function gzipSync(data: Uint8Array): Uint8Array<ArrayBuffer>;
  export function gunzipSync(data: Uint8Array): Uint8Array<ArrayBuffer>;
}

declare module "node:crypto" {
  export function createHash(kind: "sha256"): {
    update(data: Uint8Array): { digest(form: "hex"): string };
  };
}

declare module "node:child_process" {
  export function execFileSync(
    program: string,
    words: string[],
    how: { encoding: "utf8"; stdio: ["ignore", "pipe", "inherit"] },
  ): string;
}
