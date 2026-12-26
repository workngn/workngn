// The few parts of Node.js that the tests use. Its full types would be one more library.

declare const process: {
  env: Record<string, string | undefined>;
  platform: string; // "darwin" on a Mac
};

declare module "node:child_process" {
  type Settings = { env?: Record<string, string | undefined> };
  type Output = { on(event: "data", listener: (data: unknown) => void): void };
  export type ChildProcess = {
    stdin: { write(text: string): void };
    stdout: Output;
    stderr: Output;
    once(event: "exit" | "close", listener: () => void): void;
    kill(signal: "SIGKILL" | "SIGINT"): boolean;
  };
  export function spawn(
    file: string,
    args: string[],
    settings: Settings,
  ): ChildProcess;
  export function execFileSync(
    file: string,
    args: string[],
    settings?: Settings & { stdio?: "pipe" },
  ): unknown;
}

declare module "node:fs" {
  export function readFileSync(path: string, encoding: "utf8"): string;
  export function mkdtempSync(start: string): string;
  export function writeFileSync(
    path: string,
    content: string | Uint8Array,
    options?: { mode: number },
  ): void;
  export function mkdirSync(path: string, how: { recursive: true }): void;
  export function rmSync(path: string, how: { force: true }): void;
  export function symlinkSync(target: string, path: string): void;
  export function readFileSync(path: string, encoding: "utf8"): string;
  export function existsSync(path: string): boolean;
  export function renameSync(from: string, to: string): void;
}

declare module "node:http" {
  type Request = {
    method?: string;
    url?: string;
    headers: Record<string, string | undefined>;
    on(event: "data", listener: (data: unknown) => void): void;
    on(event: "end", listener: () => void): void;
  };
  export type ServerResponse = {
    writeHead(status: number, headers: Record<string, string>): void;
    write(text: string, sent: () => void): void;
    end(text: string): void;
    destroy(): void;
  };
  type Server = {
    listen(port: number, host: string, ready: () => void): void;
    address(): { port: number };
    close(closed: () => void): void;
  };
  export function createServer(
    onRequest: (request: Request, response: ServerResponse) => void,
  ): Server;
}

declare module "node:net" {
  export type Socket = {
    on(event: "data", listener: (data: unknown) => void): void;
    on(event: "end" | "error" | "close", listener: () => void): void;
    write(data: unknown): void;
    end(): void;
    destroy(): void;
  };
  export type Server = {
    listen(port: number, host: string, ready: () => void): void;
    address(): { port: number };
    close(): void;
  };
  export function connect(port: number, host: string): Socket;
  export function createServer(onVisit: (visitor: Socket) => void): Server;
}

type Buffer = Uint8Array & { toString(encoding?: "base64"): string };
declare const Buffer: {
  from(text: string, encoding?: "base64"): Buffer;
};
