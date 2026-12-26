type Kind = "Added" | "Removed" | "Unchanged" | "Folded";
export type Block = { kind: Kind; lines: string[]; first: number };

// A line end at the end of a text counts as an empty last line. An empty text has no lines.
const linesOf = (text: string) => (text ? text.split("\n") : []);

export function skillDiff(before: string, after: string, remaining = 2000) {
  const a = linesOf(before);
  const b = linesOf(after);
  let start = 0,
    end = a.length,
    last = b.length;
  while (start < end && start < last && a[start] === b[start]) start++;
  while (end > start && last > start && a[end - 1] === b[last - 1]) {
    end--;
    last--;
  }

  const blocks: Block[] = [];
  let nextLine = 1;
  function add(kind: Kind, lines: string[]) {
    if (lines.length) blocks.push({ kind, lines, first: nextLine });
    nextLine += lines.length;
  }
  function context(from: number, to: number, edge?: "start" | "end") {
    const left = edge === "start" ? from : Math.min(from + 3, to);
    const right = edge === "end" ? to : Math.max(left, to - 3);
    // Folding a single line would save nothing.
    if (right - left < 2) return add("Unchanged", a.slice(from, to));
    add("Unchanged", a.slice(from, left));
    add("Folded", a.slice(left, right));
    add("Unchanged", a.slice(right, to));
  }
  context(0, start, "start");
  const rows = end - start,
    cols = last - start;
  // Limit both the longest common subsequence table and the number of DOM rows.
  const large =
    rows * cols > 500_000 || rows + cols > Math.min(2000, remaining);
  if (large || !rows || !cols) {
    add("Removed", a.slice(start, end));
    add("Added", b.slice(start, last));
  } else {
    const width = cols + 1;
    const lengths = new Uint16Array((rows + 1) * width);
    for (let i = rows - 1; i >= 0; i--) {
      for (let j = cols - 1; j >= 0; j--) {
        const k = i * width + j;
        lengths[k] =
          a[start + i] === b[start + j]
            ? 1 + (lengths[k + width + 1] ?? 0)
            : Math.max(lengths[k + width] ?? 0, lengths[k + 1] ?? 0);
      }
    }
    let i = 0,
      j = 0;
    while (i < rows || j < cols) {
      const old = i,
        now = j;
      while (i < rows && j < cols && a[start + i] !== b[start + j]) {
        const k = i * width + j;
        if ((lengths[k + width] ?? 0) >= (lengths[k + 1] ?? 0)) i++;
        else j++;
      }
      if (i === rows || j === cols) {
        i = rows;
        j = cols;
      }
      add("Removed", a.slice(start + old, start + i));
      add("Added", b.slice(start + now, start + j));
      const same = i;
      while (i < rows && j < cols && a[start + i] === b[start + j]) {
        i++;
        j++;
      }
      context(start + same, start + i);
    }
  }
  context(end, a.length, "end");
  return { large, blocks, cost: large ? 0 : rows + cols };
}
