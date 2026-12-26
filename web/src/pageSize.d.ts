// Only the production build output used by the size test. The app has no Node types.
declare module "page-build" {
  type Output = {
    output: Array<
      | {
          type: "chunk";
          fileName: string;
          code: string;
          imports: string[];
          moduleIds: string[];
          isEntry: boolean;
        }
      | { type: "asset"; fileName: string }
    >;
  };
  export function build(options: {
    logLevel: "silent";
    build: { write: false };
  }): Promise<Output | Output[]>;
}
declare module "node:zlib" {
  export function gzipSync(
    code: string,
    options: { level: number },
  ): Uint8Array;
}
