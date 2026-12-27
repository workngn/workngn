import { gzipSync } from "node:zlib";
import { expect, test, vi } from "vitest";

test("opening a channel leaves other pages behind", async () => {
  vi.stubEnv("NODE_ENV", "production");
  try {
    const { build } =
      await vi.importActual<typeof import("page-build")>("vite");
    const result = await build({ logLevel: "silent", build: { write: false } });
    const built = Array.isArray(result) ? result[0] : result;
    if (!built) throw new Error("No production build");
    const { output } = built;
    const needed = new Set<string>();
    function include(name: string) {
      if (needed.has(name)) return;
      const file = output.find((one) => one.fileName === name);
      if (file?.type !== "chunk") throw new Error(name);
      needed.add(name);
      for (const dependency of file.imports) include(dependency);
    }
    function size(pages: string[]) {
      needed.clear();
      for (const file of output) {
        if (file.type !== "chunk") continue;
        if (file.isEntry) include(file.fileName);
      }
      for (const page of pages) {
        const file = output.find(
          (one) =>
            one.type === "chunk" &&
            one.moduleIds.some((id) => id.endsWith(`/${page}.tsx`)),
        );
        if (!file) throw new Error(page);
        include(file.fileName);
      }
      let bytes = 0;
      for (const file of output)
        if (file.type === "chunk" && needed.has(file.fileName))
          bytes += gzipSync(file.code, { level: 9 }).length;
      expect(bytes).toBeGreaterThan(0);
      return bytes;
    }
    // On 26 December 2026 everything together was about 334,000 bytes, and every page needed all of it.
    // The limits stand a little above what was reached then: 156,000, 223,000 and 264,000.
    // The last one is 290,000 since 27 December, because channels got many small things and no other page's code.
    // Whoever has to raise one should look first which page's code slipped into the others.
    expect(size([])).toBeLessThan(166000);
    const workspace = ["SignedIn", "WorkspaceArea"];
    expect(size([...workspace, "InboxPage"])).toBeLessThan(235000);
    // The inbox needs the current choice of AI help, not its settings form.
    for (const file of output) {
      if (file.type === "chunk" && needed.has(file.fileName))
        expect(file.moduleIds.some((id) => id.endsWith("/AIKinds.tsx"))).toBe(
          false,
        );
    }
    expect(size([...workspace, "DirectPages", "ChannelPages"])).toBeLessThan(
      290000,
    );
    for (const file of output) {
      if (file.type === "chunk" && needed.has(file.fileName))
        expect(
          file.moduleIds.filter((id) =>
            /\/(ChangesPage|BoardPage|SkillsPage|ConnectedToolsPage|AIHelpPage|WorkspaceSettings|TicketPages)\.tsx$/.test(
              id,
            ),
          ),
        ).toEqual([]);
    }
  } finally {
    vi.unstubAllEnvs();
  }
}, 30000);
