import { excess, trimSpace } from "./excess";
import { newId } from "./messages";
import { skillNameProblem } from "./nameProblem";
import { type Owner, remembered } from "./remembered";
import { hasTexts, unreachable } from "./replies";
import { fileLimit, mostFiles } from "./skillFolder";
import type { Skill, SkillContent, SkillFile, Skills } from "./skills";

/** The key of the form for a new skill. All others have the ID of their skill. */
export const newSkill = "new";

export type SkillDraft = {
  id: string; // a new skill gets it, so sending it twice makes only one
  from: number; // the version that the person saw when they began. 0 for a new skill
  name: string;
  content: SkillContent;
  saved: SkillContent; // what the form began with
  busy: boolean;
  unconfirmed?: SkillContent | "different"; // what might already be version 1
  nameSent?: boolean; // the server may have this name already, and refuses another for the same ID
  problem?: string;
};
export type SkillForms = ReturnType<typeof createSkillForms>;

export const emptyContent: SkillContent = {
  description: "",
  instructions: "",
  files: [],
};
export const skillLimits =
  "Add up to 50 files. The instructions and each file can use up to 200,000 bytes apiece. The total limit is 1,000,000 bytes, including the description and file names.";

const encoder = new TextEncoder();
const bytes = (text: string) =>
  encoder.encode(text.replaceAll("\r\n", "\n")).length;
function over(size: number, limit: number) {
  if (size > limit)
    return `That's ${size.toLocaleString("en")} bytes. The limit is ${limit.toLocaleString("en")} bytes.`;
}

/** Count the texts as the server saves them, including untrimmed file contents. */
export function skillProblems(content: SkillContent) {
  const description = trimSpace(content.description);
  const instructions = bytes(trimSpace(content.instructions));
  let total = bytes(description) + instructions;
  const files = content.files.map(({ path, text }) => {
    const size = bytes(text);
    total += bytes(path) + size;
    return over(size, fileLimit);
  });
  const sentence = excess(description, "A description", 300);
  const all = over(total, 1_000_000);
  const count = content.files.length > mostFiles;
  return {
    description: sentence,
    instructions: over(instructions, fileLimit),
    files,
    all,
    count,
    invalid:
      !!sentence ||
      instructions > fileLimit ||
      files.some(Boolean) ||
      !!all ||
      count,
  };
}

const notAllSaved =
  "Some of your changes aren't saved yet. They were made after sending.";

/**
 * Keeps what someone typed in the forms about skills, also while they look at another page. A save
 * goes on meanwhile, and a refusal waits here beside the text. "onSaved" hears about each success.
 */
export function createSkillForms(
  api: Pick<Skills, "create" | "edit">,
  onSaved: () => void,
  draftStore?: { owner: Owner; active: () => boolean },
) {
  const drafts = new Map<string, SkillDraft>();
  const listeners = new Set<() => void>();

  const kept = draftStore && remembered.unsent(draftStore.owner, "skills");
  if (Array.isArray(kept)) {
    for (const entry of kept) {
      if (!Array.isArray(entry)) continue;
      const [key, draft] = entry;
      if (
        typeof key !== "string" ||
        !hasTexts(draft, ["id", "name"]) ||
        !Number.isSafeInteger(draft.from) ||
        !validContent(draft.content) ||
        !validContent(draft.saved) ||
        (draft.unconfirmed !== undefined &&
          draft.unconfirmed !== "different" &&
          !validContent(draft.unconfirmed))
      )
        continue;
      // A create interrupted by a reload may already have reached the server.
      const interrupted = draft.busy && key === newSkill;
      drafts.set(key, {
        ...draft,
        busy: false,
        nameSent: interrupted || draft.nameSent,
        unconfirmed: interrupted ? "different" : draft.unconfirmed,
        problem: typeof draft.problem === "string" ? draft.problem : undefined,
      });
    }
  }

  function keep() {
    if (draftStore?.active())
      remembered.saveUnsent(
        draftStore.owner,
        drafts.size ? [...drafts] : undefined,
        "skills",
      );
  }

  function put(key: string, draft: SkillDraft | undefined) {
    if (draft) drafts.set(key, draft);
    else drafts.delete(key);
    keep();
    for (const listener of listeners) listener();
  }

  return {
    keep,
    /** Nothing if the person typed nothing. Always the same object until something changes. */
    read: (key: string) => drafts.get(key),
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    // Removing a file or clearing a field leaves no new text to copy.
    isEmpty: () => ![...drafts.values()].some(changedSkill),
    /** All that was typed and isn't saved. */
    texts: () => [...drafts.values()].flatMap(typedIn),
    /** "now" is the newest version, for a form that nobody typed in yet. */
    edit(
      key: string,
      part: { name?: string; content?: Partial<SkillContent> },
      now: { from: number; name: string; content: SkillContent } = {
        from: 0,
        name: "",
        content: emptyContent,
      },
    ) {
      const old = drafts.get(key) ?? {
        id: newId(),
        ...now,
        saved: now.content,
        busy: false,
      };
      const next = {
        ...old,
        name: part.name ?? old.name,
        content: { ...old.content, ...part.content },
        problem: undefined,
      };
      const untouched = key !== newSkill && same(next.content, next.saved);
      put(key, untouched && !old.busy ? undefined : next);
    },
    /** The person has seen the newer version, and wants their own text instead. */
    keepMine(key: string, from: number, saved: SkillContent) {
      const draft = drafts.get(key);
      if (draft) put(key, { ...draft, from, saved, problem: undefined });
    },
    discard: (key: string) => put(key, undefined),

    /** Returns the skill, and whether everything typed is in it. */
    async save(
      key: string,
    ): Promise<{ skill: Skill; complete: boolean } | undefined> {
      const sent = drafts.get(key);
      if (!sent || sent.busy) return undefined;
      const { id, name, content, from } = sent;
      if (
        (from === 0 && skillNameProblem(name)) ||
        skillProblems(content).invalid
      )
        return undefined;
      put(key, { ...sent, busy: true, problem: undefined });
      const result = await (from === 0
        ? api.create({ id, name, content })
        : api.edit(key, { from, content }));
      const now = drafts.get(key);
      const mine = now?.id === id ? now : undefined; // they may have discarded it
      if (!result.ok) {
        if (mine) {
          let { unconfirmed } = mine;
          const lost = from === 0 && result.message === unreachable;
          if (lost)
            unconfirmed =
              !unconfirmed ||
              (unconfirmed !== "different" && same(unconfirmed, content))
                ? content
                : "different";
          put(key, {
            ...mine,
            unconfirmed,
            nameSent: lost,
            busy: false,
            problem: result.message,
          });
        }
        return undefined;
      }
      const { skill } = result;
      // A repeat can return the skill from the first try without saving any newer text.
      const earlier = sent.unconfirmed;
      const uncertain =
        earlier === "different" || (earlier && !same(earlier, content));
      const complete = !mine || (!uncertain && same(mine.content, content));
      if (mine && !complete && key === newSkill && drafts.has(skill.id)) {
        put(key, {
          ...mine,
          busy: false,
          problem: `You also have unsaved changes in Edit ${skill.name}. Copy your text there before you discard this draft.`,
        });
        onSaved();
        return undefined;
      }
      if (mine) put(key, undefined);
      if (mine && !complete)
        put(skill.id, {
          ...mine,
          name: skill.name,
          // Somebody may have added a version since, which this person hasn't seen.
          from: from === 0 ? 1 : skill.version,
          unconfirmed: undefined,
          nameSent: undefined,
          saved: uncertain ? emptyContent : content,
          busy: false,
          problem: uncertain
            ? "The skill was created. Your latest changes may not be saved. Check them and save a new version."
            : notAllSaved,
        });
      onSaved();
      return { skill, complete };
    },
  };
}

function validContent(value: SkillContent) {
  return (
    hasTexts(value, ["description", "instructions"]) &&
    Array.isArray(value.files) &&
    value.files.every((file) => hasTexts(file, ["path", "text"]))
  );
}

const same = (a: SkillContent, b: SkillContent) =>
  a.description === b.description &&
  a.instructions === b.instructions &&
  a.files.length === b.files.length &&
  a.files.every(
    ({ path, text }, i) =>
      path === b.files[i]?.path && text === b.files[i]?.text,
  );

export function changedSkill(draft: SkillDraft | undefined) {
  return (
    !!draft &&
    ((draft.from === 0 && draft.name !== "") ||
      !same(draft.content, draft.saved))
  );
}

export function changedFile(file: SkillFile, saved: SkillContent) {
  return (
    (file.path !== "" || file.text !== "") &&
    !saved.files.some((old) => old.path === file.path && old.text === file.text)
  );
}

function typedIn({ from, name, content, saved }: SkillDraft): string[] {
  const texts = [
    from === 0 ? name : "",
    content.description === saved.description ? "" : content.description,
    content.instructions === saved.instructions ? "" : content.instructions,
    ...content.files.flatMap((file) =>
      changedFile(file, saved) ? [file.path, file.text] : [],
    ),
  ];
  return texts.filter((text) => text.trim() !== "");
}
