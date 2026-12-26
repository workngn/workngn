import { expect, test, vi } from "vitest";
import { readPlace, workspacePath } from "./links";

test("links from the previous address stay in this workspace", () => {
  const before = "http://192.168.1.20:8080";
  const now = "https://chat.example.com";
  const base = "/w/00000000-0000-4000-8000-000000000001";
  const channel = "00000000-0000-4000-8000-000000000002";
  const message = "00000000-0000-4000-8000-000000000003";
  const path = `${base}/c/${channel}?message=${message}`;
  vi.stubGlobal("document", {
    querySelector: (selector: string) =>
      selector === 'meta[name="previous-public-url"]'
        ? { content: before }
        : null,
  });
  try {
    const ticket = `${base}/p/${channel}/t/${message}`;
    for (const [one, kind] of [
      [path, "message"],
      [ticket, "ticket"],
    ] as const) {
      expect(readPlace(before + one, now, base)?.kind).toBe(kind);
      expect(readPlace(before + one, now, base)).toEqual(
        readPlace(now + one, now, base),
      );
    }
    const members = `${base}/members`;
    expect(workspacePath(before + members, now, base)).toBe(members);
    for (const address of [
      "https://192.168.1.20:8080" + path,
      "http://192.168.1.20" + path,
      "http://ana@192.168.1.20:8080" + path,
      before + path.replace(base, "/w/other"),
      before + path + "&next=1",
      before + "/join#code",
    ])
      expect(readPlace(address, now, base)).toBeUndefined();
    const other = `${before}/w/other/members`;
    expect(workspacePath(other, now, base)).toBeUndefined();
  } finally {
    vi.unstubAllGlobals();
  }
});
