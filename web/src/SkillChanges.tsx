import { memo, type ReactNode } from "react";
import { Label } from "./design";
import { showHidden } from "./showHidden";
import { type Block, skillDiff } from "./skillDiff";
import type { SkillContent } from "./skills";
import "./changes.css";

export const SkillChanges = memo(function SkillChanges({
  before,
  after,
}: {
  before: SkillContent;
  after: SkillContent;
}) {
  const parts: ReactNode[] = [];
  // Share the rendering budget across all the files in both versions.
  let remaining = 4000;
  function part(
    key: string,
    name: string,
    old: string | undefined,
    now: string | undefined,
  ) {
    if (old === now) return;
    const kind =
      old === undefined ? "Added" : now === undefined ? "Removed" : "Changed";
    const { large, blocks, cost } = skillDiff(old ?? "", now ?? "", remaining);
    remaining -= cost;
    parts.push(
      <section key={key} className="changes-file skill-change">
        <h2 className="changes-name changes-name-fixed">
          <Label>{kind}</Label>{" "}
          <span className="changes-path">{showHidden(name)}</span>
        </h2>
        {large && (
          <p>
            This change is too large to compare line by line. Here is the whole
            changed part.
          </p>
        )}
        {!blocks.length && (
          // biome-ignore lint/a11y/noNoninteractiveTabindex: an empty file is a change too
          <p tabIndex={0}>This file is empty.</p>
        )}
        {blocks.map((block) => (
          <Lines key={block.first} block={block} large={large} />
        ))}
      </section>,
    );
  }
  part("description", "When to use it", before.description, after.description);
  part("instructions", "Instructions", before.instructions, after.instructions);
  const files = new Map(before.files.map((file) => [file.path, file.text]));
  for (const { path, text } of after.files) {
    part(`file:${path}`, path, files.get(path), text);
    files.delete(path);
  }
  for (const [path, text] of files) part(`file:${path}`, path, text, undefined);
  return parts.length ? (
    <div className="changes">{parts}</div>
  ) : (
    <p>These versions have the same content.</p>
  );
});

function Lines({ block, large }: { block: Block; large: boolean }) {
  const { kind, lines } = block;
  if (kind === "Folded")
    return (
      <details>
        <summary>
          Show {lines.length} unchanged {lines.length === 1 ? "line" : "lines"}
        </summary>
        <pre>{showHidden(lines.join("\n"))}</pre>
      </details>
    );
  const changed = kind !== "Unchanged";
  const sign = kind === "Added" ? "+" : "−";
  const texts = large && changed ? [lines.join("\n")] : lines;
  return (
    <pre
      className={`changes-${kind.toLowerCase()}`}
      tabIndex={changed ? 0 : undefined}
    >
      {texts.map((line, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the lines in a version never move
        <span className="skill-line" key={i}>
          {!changed && "  "}
          {changed && (
            <>
              <span aria-hidden="true">{sign} </span>
              <span className="w-hidden-text">{kind} </span>
            </>
          )}
          {showHidden(line)}
          {changed && !line && <span className="quiet">Empty line</span>}
        </span>
      ))}
    </pre>
  );
}
