import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { agentTextWarning } from "./agentTextWarning";
import { timeOf } from "./computers";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  Label,
  Note,
  nameInList,
  Question,
  SendButton,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { CantShow, Loading } from "./NotLoaded";
import { SkillChanges } from "./SkillChanges";
import { type SkillProps, SkillsProblem, useSkills } from "./SkillsPage";
import { SkillTexts, useVersion } from "./SkillTexts";
import type { Skill, SkillHistory, SkillStep } from "./skills";
import { useAlone } from "./useAlone";
import { useAnswer } from "./useAnswer";

const historyProblem = (result: SkillHistory) => !result.ok;

/** One skill, in its newest version or an earlier one. */
export function SkillPage(props: SkillProps) {
  const { base, workspace } = props;
  const { skillId = "", number, other } = useParams();
  const listPlace = useLocation().state?.listPlace;
  const against = other === undefined ? undefined : Number(other);
  const { result, reload } = useSkills(props);
  const skill = result?.ok && result.skills.find((one) => one.id === skillId);
  const wanted = number === undefined ? undefined : Number(number);
  const exists =
    skill &&
    (against === undefined ||
      (Number.isInteger(against) && against > 0 && against <= skill.version)) &&
    (wanted === undefined ||
      (Number.isInteger(wanted) && wanted > 0 && wanted <= skill.version));
  let title = skill ? nameInList(skill.name) : "Skill";
  if (exists && wanted !== undefined) {
    title += `, version ${wanted}`;
    if (against !== undefined) title += ` compared with version ${against}`;
  }
  return (
    <div className="stack skill-page">
      <title>{`${title} – ${nameInList(workspace.name)} – Workngn`}</title>
      {!result && <Loading />}
      {result && !result.ok && <SkillsProblem message={result.message} />}
      {result?.ok && !exists && (
        <FocusHeading>
          {skill ? "This version doesn't exist" : "This skill doesn't exist"}
        </FocusHeading>
      )}
      {exists && against !== undefined && wanted !== undefined && (
        <Comparison
          key={skill.id}
          api={props.api}
          skill={skill}
          page={`${base}/skills/${skill.id}`}
          number={wanted}
          against={against}
        />
      )}
      {exists && against === undefined && (
        <SkillView
          {...props}
          key={skill.id}
          skill={skill}
          number={wanted ?? skill.version}
          onChanged={reload}
        />
      )}
      <p>
        <Link
          className="w-button w-button-quiet"
          state={{ listPlace }}
          to={`${base}/skills`}
        >
          See all skills
        </Link>
      </p>
    </div>
  );
}

function Comparison({
  api,
  skill,
  page,
  number,
  against,
}: {
  api: SkillProps["api"];
  skill: Skill;
  page: string;
  number: number;
  against: number;
}) {
  const navigate = useNavigate();
  const { state } = useLocation();
  const target = `${page}/versions/${number}`;
  const before = useVersion(api, skill.id, against);
  const after = useVersion(api, skill.id, number);
  const problem = [before, after].find((answer) => answer && !answer.ok);
  const newest = Math.max(number, against);
  return (
    <>
      <FocusHeading>
        {skill.name}, version {number} compared with version {against}
      </FocusHeading>
      <ChoiceField
        label="Compare with"
        value={against}
        onChange={(e) =>
          navigate(`${target}/compare/${e.target.value}`, {
            replace: true,
            state,
          })
        }
      >
        {Array.from({ length: skill.version }, (_, i) => skill.version - i).map(
          (n) =>
            n !== number && (
              <option key={n} value={n}>
                Version {n}
              </option>
            ),
        )}
      </ChoiceField>
      <div role="status">
        {skill.version > newest && (
          <Note>
            There is a newer version.{" "}
            <Link state={state} to={page}>
              See version {skill.version}
            </Link>
            .
          </Note>
        )}
      </div>
      {problem && !problem.ok ? (
        <CantShow
          title="This version can't be shown"
          message={problem.message}
        />
      ) : before?.ok &&
        after?.ok &&
        before.version.step.number === against &&
        after.version.step.number === number ? (
        <>
          {[before.version.step, after.version.step].map(
            (step) =>
              step.restoredFrom && (
                <p key={step.number}>
                  Version {step.number} has the same content as version{" "}
                  {step.restoredFrom}.
                </p>
              ),
          )}
          <SkillChanges
            key={against}
            before={before.version.content}
            after={after.version.content}
          />
        </>
      ) : (
        <Loading />
      )}
      <p>
        <Link state={state} to={target}>
          Back to version {number}
        </Link>
      </p>
    </>
  );
}

type ViewProps = SkillProps & {
  skill: Skill;
  number: number; // the version to show
  onChanged: () => void;
};

function SkillView(props: ViewProps) {
  const alone = useAlone();
  const { api, base, forms, live, skill, number, onChanged } = props;
  const page = `${base}/skills/${skill.id}`;
  const old = number < skill.version;
  const heading = useRef<HTMLHeadingElement>(null);
  const navigate = useNavigate();
  const cameFrom: unknown = useLocation().state; // the form says what it did
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (typeof cameFrom !== "string") return;
    setMessage(cameFrom);
    navigate(".", { replace: true }); // the browser keeps it for a reload. By then it's old news
  }, [cameFrom, navigate]);
  const answer = useVersion(api, skill.id, number);
  const version =
    answer?.ok && answer.version.step.number === number
      ? answer.version
      : undefined;

  const ask = useCallback(() => api.history(skill.id), [api, skill.id]);
  const [history, , reload] = useAnswer<SkillHistory>(ask, historyProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["skills", "agents", "members", "reload", "back"].includes(news.kind)
        )
          reload();
      }),
    [live, reload],
  );

  function changed(what: string) {
    onChanged();
    reload();
    setMessage(what);
    heading.current?.focus(); // the button that had the focus is gone
  }

  return (
    <>
      <div className="skills-title">
        <FocusHeading ref={heading}>{skill.name}</FocusHeading>
        {skill.archived && (
          <Label kind="plain" icon="stopped">
            Archived
          </Label>
        )}
        {/* It's always here, so that a screen reader notices what appears in it. */}
        <div className="skills-message" aria-live="polite">
          {message && <Note kind="good">{message}</Note>}
        </div>
      </div>
      {old && (
        <Note>
          This is version {number}. The newest is{" "}
          <Link to={page}>version {skill.version}</Link>.
        </Note>
      )}
      {forms.read(skill.id) && !old && !skill.archived && (
        <Note>
          You have changes that aren't saved.{" "}
          <Link to={`${page}/edit`}>Go on editing</Link>
        </Note>
      )}
      {history?.ok && !history.agents.length && !skill.archived && !old && (
        <Note>
          No active agent has this skill yet.{" "}
          <Link to={`${base}/agents`}>Choose an agent you own</Link>, then
          select {skill.name} under “Give a skill” and choose “Read it”.
        </Note>
      )}
      {!answer && <Loading />}
      {answer && !answer.ok && (
        <CantShow
          title="This version can't be shown"
          message={answer.message}
        />
      )}
      {version && (
        <Card>
          <SkillTexts content={version.content} />
          <p className="skills-small quiet">{agentTextWarning(alone)}</p>
        </Card>
      )}
      {old && !skill.archived && version && (
        <SendButton
          key={number}
          kind="main"
          send={() => api.restoreVersion(skill.id, number, skill.version)}
          onDone={({ skill: now }) => {
            navigate(page);
            changed(
              now.version === skill.version
                ? `Version ${now.version} already has the same content.`
                : `Version ${now.version} has the content of version ${number} again.`,
            );
          }}
        >
          Restore version {number}
        </SendButton>
      )}
      {!old && (
        <Actions
          {...props}
          edit={`${page}/edit`}
          onAsk={() => setMessage("")}
          onDone={(now) =>
            changed(
              `You ${now.archived ? "archived" : "restored"} ${now.name}.`,
            )
          }
        />
      )}
      {history && !history.ok && (
        <CantShow
          title="The skill history can't be shown"
          message={history.message}
        />
      )}
      {history?.ok && history.agents.length > 0 && (
        <section className="skills-history" aria-label="Agents that have it">
          <h2>Agents that have it</h2>
          <ul className="rows skills-rows">
            {history.agents.map((agent) => (
              <li key={agent.agentId}>
                <div>
                  <Link to={`${base}/agents/${agent.agentId}`}>
                    {agent.agentName}
                  </Link>
                  <p className="skills-small quiet">
                    Version {agent.accepted}. The agent belongs to{" "}
                    {agent.ownerName}.
                  </p>
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}
      {history?.ok && (
        <section className="skills-history" aria-label="Versions">
          <h2>Versions</h2>
          <ul className="rows skills-rows">
            {history.versions.map((step) => (
              <Step key={step.number} step={step} page={page} shown={number} />
            ))}
          </ul>
        </section>
      )}
    </>
  );
}

function Step(props: { step: SkillStep; page: string; shown: number }) {
  const { step, page, shown } = props;
  const { state, pathname } = useLocation();
  const navigate = useNavigate();
  const name = `Version ${step.number}`;
  const how = step.restoredFrom
    ? `Same content as version ${step.restoredFrom}`
    : step.source && `Imported from ${step.source}`;
  return (
    <li>
      <div>
        {step.number === shown ? (
          <strong aria-current="page">{name}</strong>
        ) : (
          <Link state={state} to={`${page}/versions/${step.number}`}>
            {name}
          </Link>
        )}
        <p className="skills-small quiet">
          {step.authorName}, {timeOf(step.createdAt, new Date())}
        </p>
        {step.number > 1 && (
          <Link
            state={state}
            onClick={(event) => {
              // Back should still show this version if someone saves another one.
              if (
                pathname === page &&
                event.button === 0 &&
                !event.ctrlKey &&
                !event.metaKey &&
                !event.altKey &&
                !event.shiftKey
              )
                navigate(`${page}/versions/${shown}`, { replace: true, state });
            }}
            to={`${page}/versions/${step.number}/compare/${step.number - 1}`}
          >
            See what changed
            <span className="w-hidden-text"> in version {step.number}</span>
          </Link>
        )}
        {how && <p className="skills-small quiet">{how}</p>}
      </div>
    </li>
  );
}

function Actions(props: {
  api: SkillProps["api"];
  skill: Skill;
  edit: string;
  onAsk: () => void;
  onDone: (skill: Skill) => void;
}) {
  const { api, skill, onDone } = props;
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const answered = useRef(false);
  useEffect(() => {
    if (!asking && answered.current) opener.current?.focus();
    answered.current = asking;
  }, [asking]);
  if (skill.archived)
    return (
      <SendButton
        send={() => api.unarchive(skill.id)}
        onDone={({ skill: now }) => onDone(now)}
      >
        Restore skill
      </SendButton>
    );
  if (asking)
    return (
      <Question
        text={`Archive ${nameInList(skill.name)}?`}
        detail="Nobody can edit it or give it to an agent until someone restores it. Agents that have it keep it."
        keep="Keep skill"
        onKeep={() => setAsking(false)}
      >
        <SendButton
          kind="danger"
          send={() => api.archive(skill.id)}
          onDone={({ skill: now }) => {
            answered.current = false;
            setAsking(false);
            onDone(now);
          }}
        >
          Archive skill
        </SendButton>
      </Question>
    );
  return (
    <Buttons>
      <Link className="w-button" to={props.edit}>
        Edit skill
      </Link>
      <Button
        ref={opener}
        onClick={() => {
          props.onAsk();
          setAsking(true);
        }}
      >
        Archive skill
      </Button>
    </Buttons>
  );
}
