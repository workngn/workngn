import {
  type FormEvent,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Navigate, useNavigate, useParams } from "react-router";
import { agentTextWarning } from "./agentTextWarning";
import { CancelChanges, Discard } from "./Discard";
import {
  Button,
  Buttons,
  Disclosure,
  Field,
  LongField,
  Note,
  nameInList,
  Waiting,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { CantShow, Loading } from "./NotLoaded";
import { skillNameProblem } from "./nameProblem";
import { type SkillProps, SkillsProblem, useSkills } from "./SkillsPage";
import { SkillTexts, useVersion } from "./SkillTexts";
import {
  changedFile,
  changedSkill,
  emptyContent,
  newSkill,
  skillLimits,
  skillProblems,
} from "./skillForms";
import type { Skill, SkillFile, SkillVersion } from "./skills";
import { useAlone } from "./useAlone";

export const nameHint =
  "Choose a permanent name like database-changes using up to 64 characters (a–z and 0–9 with single hyphens between words).";
export const descriptionHint =
  "Tell the agent when to open this skill in up to 300 characters, for example “When a ticket changes the database schema”.";

function whenHint(description: string) {
  const words = description
    .trim()
    .replace(/[.!?]+$/, "")
    .split(/\s+/);
  // A label like “Our rules” gives the agent no occasion to open the skill.
  const generic =
    /^(our|my|the|a|this|team|general|use|useful|good|best|important|rules?|skills?|guidelines?|practices?|instructions?|standards?|always|everything|as|when|needed|relevant)$/i;
  return words.every((word) => generic.test(word))
    ? descriptionHint +
        " Try naming the task so the agent knows when to open it."
    : descriptionHint;
}

export function SkillTotal({ problem }: { problem: string }) {
  return (
    <div>
      <Note kind="problem">The texts together are too long.</Note>
      <p>{problem}</p>
    </div>
  );
}

export function CreateSkill(props: SkillProps) {
  return (
    <div className="stack">
      <title>{`Write a skill in ${nameInList(props.workspace.name)} – Workngn`}</title>
      <SkillForm {...props} />
    </div>
  );
}

export function EditSkill(props: SkillProps) {
  const { base, workspace } = props;
  const { skillId = "" } = useParams();
  const { result, reload } = useSkills(props);
  const skill = result?.ok && result.skills.find((one) => one.id === skillId);
  if (result?.ok && (!skill || skill.archived))
    return <Navigate to={`${base}/skills/${skillId}`} replace />;
  return (
    <div className="stack">
      <title>{`Edit ${skill ? nameInList(skill.name) : "a skill"} – ${nameInList(workspace.name)} – Workngn`}</title>
      {!result && <Loading />}
      {result && !result.ok && <SkillsProblem message={result.message} />}
      {skill && (
        <Newest {...props} key={skill.id} skill={skill} onRefused={reload} />
      )}
    </div>
  );
}

function Newest(props: SkillProps & { skill: Skill; onRefused: () => void }) {
  const answer = useVersion(props.api, props.skill.id, props.skill.version);
  if (answer && !answer.ok)
    return (
      <CantShow title="This skill can't be shown" message={answer.message} />
    );
  if (!answer) return <Loading />;
  return <SkillForm {...props} newest={answer.version} />;
}

type FormProps = SkillProps & {
  skill?: Skill; // or a new one
  newest?: SkillVersion;
  onRefused?: () => void;
};

/** What is typed here is kept in "forms", so it's still there after a look at another page. */
function SkillForm(props: FormProps) {
  const alone = useAlone();
  const { base, forms, skill, newest } = props;
  const navigate = useNavigate();
  const key = skill?.id ?? newSkill;
  const draft = useSyncExternalStore(forms.subscribe, () => forms.read(key));
  const now = {
    from: newest?.step.number ?? 0,
    name: skill?.name ?? "",
    content: newest?.content ?? emptyContent,
  };
  const { name, content } = draft ?? now;
  const problem = !skill ? skillNameProblem(name) : undefined;
  const limits = skillProblems(content);
  const busy = draft?.busy ?? false;
  const button = useRef<HTMLButtonElement>(null); // to go on, once a question is answered
  const add = useRef<HTMLButtonElement>(null);
  const open = useRef(false);
  const [nothing, setNothing] = useState(false);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);

  const edit = (part: Parameters<typeof forms.edit>[1]) => {
    setNothing(false);
    forms.edit(key, part, now);
  };
  const setFiles = (files: SkillFile[]) => edit({ content: { files } });
  const setFile = (at: number, part: Partial<SkillFile>) =>
    setFiles(
      content.files.map((file, i) => (i === at ? { ...file, ...part } : file)),
    );
  const newer =
    skill && draft && !busy && draft.from < now.from ? now : undefined;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!draft) return setNothing(true);
    const done = await forms.save(key);
    if (!open.current) return; // someone who left during a slow save stays where they are
    if (!done) return props.onRefused?.();
    const page = `${base}/skills/${done.skill.id}`;
    if (done.complete)
      navigate(page, {
        state: skill
          ? `Version ${done.skill.version} is saved.`
          : `You wrote ${done.skill.name}.`,
      });
    else if (!skill) navigate(`${page}/edit`);
  }

  return (
    <>
      <FocusHeading>
        {skill ? `Edit ${skill.name}` : "Write a skill"}
      </FocusHeading>
      <Note>{agentTextWarning(alone)}</Note>
      <p>{skillLimits}</p>
      <form className="skills-form" onSubmit={submit}>
        {!skill && (
          <Field
            label="Name"
            hint={
              draft?.nameSent
                ? "The server may have this name already. Save again to find out."
                : nameHint
            }
            value={name}
            readOnly={busy || draft?.nameSent}
            onChange={(event) => edit({ name: event.target.value })}
            problem={problem}
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            required
          />
        )}
        <Field
          label="When to use it"
          hint={whenHint(content.description)}
          value={content.description}
          onChange={(event) =>
            edit({ content: { description: event.target.value } })
          }
          problem={limits.description}
          autoComplete="off"
          required
        />
        <LongField
          label="Instructions"
          hint="Say what to do, for example “Leave existing tables alone and add new ones.”"
          value={content.instructions}
          onChange={(event) =>
            edit({ content: { instructions: event.target.value } })
          }
          problem={limits.instructions}
          rows={14}
          required
        />
        {content.files.map((file, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: a file has nothing else that stays the same
          <fieldset key={i} className="skills-file-form">
            <legend>File {i + 1}</legend>
            <Field
              label="File name"
              hint="Give the file a path the instructions can refer to, such as examples/tables.sql."
              value={file.path}
              onChange={(event) => setFile(i, { path: event.target.value })}
              autoCapitalize="none"
              autoComplete="off"
              spellCheck={false}
              required
            />
            <LongField
              label="Text"
              hint="Write the file contents, for example “CREATE TABLE orders (id integer PRIMARY KEY)”."
              value={file.text}
              onChange={(event) => setFile(i, { text: event.target.value })}
              problem={limits.files[i]}
              rows={8}
              spellCheck={false}
            />
            <Buttons>
              <Discard
                key={content.files.length}
                label={`Remove file ${i + 1}`}
                question={`Remove file ${i + 1} and discard its unsaved changes?`}
                keep="Keep file"
                when={changedFile(file, draft?.saved ?? now.content)}
                onDiscard={() => {
                  setFiles(content.files.filter((_, at) => at !== i));
                  add.current?.focus();
                }}
              />
            </Buttons>
          </fieldset>
        ))}
        <Buttons>
          <Button
            ref={add}
            onClick={() => setFiles([...content.files, { path: "", text: "" }])}
          >
            Add a file
          </Button>
        </Buttons>
        {limits.count && (
          <Note kind="problem">A skill can have at most 50 files.</Note>
        )}
        {limits.all && <SkillTotal problem={limits.all} />}
        {newer && newest && (
          <fieldset className="skills-newer" aria-label="A newer version">
            <Note kind="problem">
              {newest.step.authorName} saved version {newer.from} while you were
              writing. Your text isn't saved yet.
            </Note>
            <Disclosure name={`See version ${newer.from}`}>
              <SkillTexts content={newer.content} />
            </Disclosure>
            <Buttons>
              <Button
                onClick={() => {
                  forms.keepMine(key, newer.from, newer.content);
                  button.current?.focus();
                }}
              >
                Keep my text
              </Button>
              <Discard
                key={newer.from}
                label={`Use version ${newer.from}`}
                question={`Discard your changes and use version ${newer.from}?`}
                keep="Keep editing"
                when={changedSkill(draft)}
                onDiscard={() => {
                  forms.discard(key);
                  button.current?.focus();
                }}
              />
            </Buttons>
          </fieldset>
        )}
        {draft?.problem && !newer && (
          <Note kind="problem">{draft.problem}</Note>
        )}
        {nothing && <Note>You haven't changed anything yet.</Note>}
        <Buttons>
          <Button
            ref={button}
            type="submit"
            kind="main"
            aria-disabled={busy || !!problem || limits.invalid}
          >
            {skill ? "Save new version" : "Save skill"}
          </Button>
          {busy && <Waiting>Saving…</Waiting>}
          <CancelChanges
            changed={changedSkill(draft)}
            to={skill ? `${base}/skills/${skill.id}` : `${base}/skills`}
            onDiscard={() => forms.discard(key)}
          />
        </Buttons>
      </form>
    </>
  );
}
