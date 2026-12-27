import { useCallback } from "react";
import { Disclosure, Fact } from "./design";
import { showHidden } from "./showHidden";
import type { SkillContent, SkillFile, Skills, VersionResult } from "./skills";
import { useAnswer } from "./useAnswer";

const isProblem = (result: VersionResult) => !result.ok;

/** Loads one version. While the next one loads, it still returns the one before. */
export function useVersion(api: Skills, skillId: string, number: number) {
  const ask = useCallback(
    () => api.version(skillId, number),
    [api, skillId, number],
  );
  const [result] = useAnswer<VersionResult>(ask, isProblem);
  return result;
}

/** All texts of a version, with hidden signs made visible. Nothing in them is drawn or run. */
export function SkillTexts(props: {
  content: SkillContent;
  /** Shows every file at once, for someone who has to read all of it. */
  open?: boolean;
}) {
  const { content, open } = props;
  return (
    <>
      <Fact name="When to use it">{showHidden(content.description)}</Fact>
      <Fact name="Instructions">
        <span className="skills-text">{showHidden(content.instructions)}</span>
      </Fact>
      <SkillFiles files={content.files} open={open} />
    </>
  );
}

export function SkillFiles(props: {
  files: SkillFile[];
  open?: boolean;
  /** Hears about each file that the person opens. */
  onOpen?: (path: string) => void;
}) {
  if (props.files.length === 0) return null;
  return (
    <div className="skills-files">
      <span className="w-fact-name">Files</span>
      {props.files.map(({ path, text }) => (
        <Disclosure
          key={path}
          name={path}
          open={props.open}
          onToggle={(event) => {
            if (event.currentTarget.open) props.onOpen?.(path);
          }}
        >
          {/* A long line scrolls inside the frame. The keyboard can scroll it too. */}
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: it scrolls */}
          <pre className="skills-file" tabIndex={0}>
            {showHidden(text.replaceAll("\r\n", "\n")) || "This file is empty."}
          </pre>
        </Disclosure>
      ))}
    </div>
  );
}
