import { type FormEvent, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { agentTextWarning } from "./agentTextWarning";
import {
  Button,
  Buttons,
  Card,
  Fact,
  Field,
  Note,
  nameInList,
  Waiting,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { newId } from "./messages";
import { skillNameProblem } from "./nameProblem";
import { unreachable } from "./replies";
import { descriptionHint, nameHint, SkillTotal } from "./SkillForm";
import { type SkillProps, useSkills } from "./SkillsPage";
import { SkillFiles } from "./SkillTexts";
import { showHidden } from "./showHidden";
import {
  type FolderResult,
  isScript,
  readFolder,
  readGitHub,
  type SkillFolder,
} from "./skillFolder";
import { skillLimits, skillProblems } from "./skillForms";
import { useAlone } from "./useAlone";
import { useOpen } from "./useOpen";

type Picked = {
  id: string;
  found: SkillFolder;
  source: string;
  /** Only from GitHub: the address with the exact commit. */
  from?: string;
};

/**
 * Reads a skill from a folder on this computer or on GitHub. A folder from here doesn't leave the
 * browser before the person saves it.
 */
export function SkillImport(props: SkillProps) {
  const { api, base, workspace } = props;
  const [picked, setPicked] = useState<Picked>();
  const [problem, setProblem] = useState("");
  const [address, setAddress] = useState("");
  const [asking, setAsking] = useState(false);
  const newest = useRef(0); // a slow folder never replaces one that was picked later

  function show(result: FolderResult, from?: string) {
    setProblem(result.ok ? "" : result.message);
    if (!result.ok) return;
    const { found } = result;
    const source = from ?? `the folder ${found.folder}`.slice(0, 300);
    setPicked({ id: newId(), found, source, from });
  }

  async function ask(event: FormEvent) {
    event.preventDefault();
    if (asking) return;
    setAsking(true);
    setProblem("");
    const mine = ++newest.current;
    const reply = await api.fromGitHub(address.trim());
    const result = reply.ok ? await readGitHub(reply.found) : reply;
    setAsking(false);
    if (mine !== newest.current) return;
    show(result, reply.ok ? reply.found.source : undefined);
  }

  function choose() {
    const input = document.createElement("input");
    input.type = "file";
    input.webkitdirectory = true;
    input.onchange = async () => {
      const files = [...(input.files ?? [])].map((file) => ({
        path: file.webkitRelativePath,
        size: file.size,
        read: () => file.arrayBuffer(),
      }));
      if (files.length === 0) return;
      const mine = ++newest.current;
      const result = await readFolder(files);
      if (mine !== newest.current) return;
      show(result);
    };
    input.click();
  }

  return (
    <div className="stack">
      <title>{`Import a skill into ${nameInList(workspace.name)} – Workngn`}</title>
      <FocusHeading>Import a skill</FocusHeading>
      <p className="skills-lead">
        A skill is a folder with a file SKILL.md at its top. You see everything
        before it's saved, and nothing in it is run. {skillLimits}
      </p>
      <Buttons>
        <Button kind={picked ? "plain" : "main"} onClick={choose}>
          {picked ? "Choose another folder" : "Choose a folder"}
        </Button>
      </Buttons>
      <form className="skills-form" onSubmit={ask}>
        <Field
          label="Or an address on GitHub"
          hint="Such as https://github.com/owner/project/tree/main/skills/name. The project must be public."
          value={address}
          onChange={(event) => setAddress(event.target.value)}
          maxLength={300}
          inputMode="url"
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
          required
        />
        <Buttons>
          <Button type="submit" aria-disabled={asking}>
            {asking ? "Reading from GitHub…" : "Read from GitHub"}
          </Button>
          {!picked && (
            <Link className="w-button" to={`${base}/skills`}>
              Cancel
            </Link>
          )}
        </Buttons>
      </form>
      <div aria-live="polite">
        {problem && <Note kind="problem">{problem}</Note>}
      </div>
      {picked && <Review {...props} key={picked.id} {...picked} />}
    </div>
  );
}

/** Shows everything that was read. The person can save it once they opened each script. */
function Review(props: SkillProps & Picked) {
  const alone = useAlone();
  const { api, base, id, found, source, from } = props;
  const { content, leftOut, unused } = found;
  const { result } = useSkills(props);
  const navigate = useNavigate();
  const open = useOpen();
  const [name, setName] = useState(found.name);
  const [description, setDescription] = useState(content.description);
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const lost = useRef(false); // whether an answer never came
  const nameError = skillNameProblem(name);
  const limits = skillProblems({ ...content, description });
  const known =
    !nameError &&
    result?.ok &&
    result.skills.find((skill) => skill.name === name.trim());
  const unread = content.files.filter(
    (file) => isScript(file) && !opened.has(file.path),
  );

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (nameError || limits.invalid || busy || unread.length > 0) return;
    setBusy(true);
    setProblem("");
    const all = { ...content, description };
    // The version is the one that this page names above the button.
    let saved = await (known
      ? api.edit(known.id, { from: known.version, content: all, source })
      : api.create({ id, name, content: all, source }));
    // The first try may have made it, with an older description. The same content adds nothing.
    if (saved.ok && !known && lost.current)
      saved = await api.edit(saved.skill.id, { from: 1, content: all, source });
    if (!saved.ok && saved.message === unreachable) lost.current = true;
    if (!open.current) return;
    setBusy(false);
    if (!saved.ok) return setProblem(saved.message);
    const { skill } = saved;
    const state =
      known && skill.version === known.version
        ? `Version ${skill.version} already has the same content.`
        : `Version ${skill.version} is saved.`;
    navigate(`${base}/skills/${skill.id}`, { state });
  }

  return (
    <form className="skills-form" onSubmit={submit}>
      <Field
        label="Name"
        hint={nameHint}
        value={name}
        readOnly={busy}
        onChange={(event) => setName(event.target.value)}
        problem={nameError}
        autoCapitalize="none"
        autoComplete="off"
        spellCheck={false}
        required
      />
      <Field
        label="When to use it"
        hint={descriptionHint}
        value={description}
        readOnly={busy}
        onChange={(event) => setDescription(event.target.value)}
        problem={
          limits.description ??
          (showHidden(description) !== description
            ? `There are hidden signs in this sentence: ${showHidden(description)}`
            : undefined)
        }
        autoComplete="off"
        required
      />
      <Card>
        {from && <Fact name="From">{from}</Fact>}
        <Fact name="Instructions">
          <span className="skills-text">
            {showHidden(content.instructions)}
          </span>
        </Fact>
        <SkillFiles
          files={content.files}
          onOpen={(path) => setOpened((old) => new Set(old).add(path))}
        />
      </Card>
      {unused.length > 0 && (
        <Note>Left out from the top of SKILL.md: {unused.join(", ")}.</Note>
      )}
      {leftOut.length > 0 && (
        <Note>
          These files are left out:
          <ul className="skills-left-out">
            {leftOut.map(({ path, why }) => (
              <li key={path}>
                {showHidden(path)} ({why})
              </li>
            ))}
          </ul>
        </Note>
      )}
      {limits.all && <SkillTotal problem={limits.all} />}
      <Note>{agentTextWarning(alone)}</Note>
      {known && !known.archived && (
        <Note>
          {known.name} is already here. Saving adds version {known.version + 1}.
        </Note>
      )}
      {unread.length > 0 && (
        <Note>
          Open each script before you save. Still to open:{" "}
          {unread.map((file) => file.path).join(", ")}
        </Note>
      )}
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button
          type="submit"
          kind="main"
          aria-disabled={
            busy || !!nameError || limits.invalid || unread.length > 0
          }
        >
          {known && !known.archived ? "Save new version" : "Save skill"}
        </Button>
        {busy && <Waiting>Saving…</Waiting>}
        <Link className="w-button" to={`${base}/skills`}>
          Cancel
        </Link>
      </Buttons>
    </form>
  );
}
