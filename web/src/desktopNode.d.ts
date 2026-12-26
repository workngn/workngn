// The desktop page tests run a plain script in its own window.
declare module "node:vm" {
  export function runInNewContext(script: string, context: object): unknown;
}

declare module "node:assert" {
  export function deepStrictEqual(
    actual: unknown,
    expected: unknown,
    message?: string,
  ): void;
  export function match(actual: string, expected: RegExp): void;
  export function ok(value: unknown): asserts value;
}
