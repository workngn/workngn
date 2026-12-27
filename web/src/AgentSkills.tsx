import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { Link } from "react-router";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import { toolNames } from "./computers";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  Label,
  NeedsYouCard,
  Note,
  SendButton,
} from "./design";
import { SkillChanges } from "./SkillChanges";
import { useSkills } from "./SkillsPage";
import { SkillTexts, useVersion } from "./SkillTexts";
import {
  changedParts,
  createSkills,
  type GivenList,
  type GivenSkill,
  type Skills,
} from "./skills";
import "./skills.css";
import { useAnswer } from "./useAnswer";

type Props = AgentProps & { agent: Agent };

function SkillTiming({ agent }: { agent: Agent }) {
  if (agent.tool !== "claude")
    return (
      <Note>
        {toolNames[agent.tool]} can't use workspace skills. Giving one to{" "}
        {agent.name} won't change its runs.
      </Note>
    );
  return (
    <p className="quiet">
      New runs use what you change here, also when you continue earlier work. A
      run that has already begun or waits keeps its versions. But if you take a
      skill away, no run can fetch it any more.
    </p>
  );
}

const givenProblem = (result: GivenList) => !result.ok;

/** A version that the owner is reading. It stays the same, also if somebody saves a newer one. */
type Reading = { skillId: string; name: string; version: number };

/** Everyone sees which skills an agent has. Only its owner decides, and reads all of it before. */
export function AgentSkills(props: Props) {
  const { agent, accountId, base, live, workspace, onSessionEnded } = props;
  const mine = agent.ownerId === accountId;
  const api = useMemo(
    () =>
      createSkills(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const ask = useCallback(() => api.ofAgent(agent.id), [api, agent.id]);
  const [result, setResult, reload] = useAnswer<GivenList>(ask, givenProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["skills", "reload", "back"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useState("");
  const [reading, setReading] = useState<Reading>();

  function read(next: Reading) {
    setMessage("");
    setReading(next);
  }
  function stopReading() {
    setReading(undefined);
    heading.current?.focus(); // what was pressed is gone
  }
  function changed(now: GivenList, what: string) {
    setResult(() => now);
    setMessage(what);
    stopReading();
  }
  const given = result?.ok ? result.skills : [];
  const current = given.find((one) => one.skill.id === reading?.skillId);
  const archived = current?.skill.archived;
  useEffect(() => {
    if (archived) {
      setReading(undefined);
      heading.current?.focus();
    }
  }, [archived]);

  return (
    <section className="skills-given" aria-labelledby={id}>
      <h2 id={id} ref={heading} tabIndex={-1}>
        Skills
      </h2>
      {!reading && ((mine && !agent.archived) || agent.tool !== "claude") && (
        <SkillTiming agent={agent} />
      )}
      {!mine && !agent.archived && (
        <p className="quiet">
          Only {agent.ownerName} can decide which skills {agent.name} uses.
        </p>
      )}
      <div className="skills-message" aria-live="polite">
        {message && <Note kind="good">{message}</Note>}
      </div>
      {result && !result.ok && <Note kind="problem">{result.message}</Note>}
      {result?.ok && given.length === 0 && (
        <p className="quiet">{agent.name} has no skills.</p>
      )}
      {given.length > 0 && (
        <Card>
          <ul className="rows skills-rows">
            {given.map((one) => (
              <Row
                key={one.skill.id}
                {...{ api, base, agent, mine }}
                given={one}
                reading={reading?.skillId === one.skill.id}
                onRead={read}
                onTaken={changed}
              />
            ))}
          </ul>
        </Card>
      )}
      {reading && !archived && (
        <Review
          key={`${reading.skillId} ${reading.version}`}
          api={api}
          agent={agent}
          reading={reading}
          given={current}
          onStop={stopReading}
          onGiven={changed}
        />
      )}
      {mine && !agent.archived && result?.ok && !reading && (
        <Choose {...props} skills={api} given={given} onRead={read} />
      )}
    </section>
  );
}

function Row(props: {
  api: Skills;
  base: string;
  agent: Agent;
  mine: boolean;
  given: GivenSkill;
  reading: boolean;
  onRead: (reading: Reading) => void;
  onTaken: (now: GivenList, what: string) => void;
}) {
  const { api, agent, mine, given } = props;
  const { skill, accepted } = given;
  // Nobody can accept a version of an archived skill.
  const waits = skill.version > accepted && !skill.archived;
  return (
    <li>
      <div>
        <Link to={`${props.base}/skills/${skill.id}/versions/${accepted}`}>
          {skill.name}
        </Link>
        <p className="skills-small quiet">
          Version {accepted}
          <span aria-live="polite">
            {skill.archived &&
              `. This skill is archived. ${agent.name} keeps version ${accepted}. ${mine ? "You" : agent.ownerName} can still take it away.`}
          </span>
        </p>
        {waits && (
          <p className="skills-small skills-waits">
            {mine && !agent.archived && !props.reading && (
              <Label kind="needs-you" icon="needs-you">
                Needs you
              </Label>
            )}
            <span>
              Version {skill.version} is waiting for{" "}
              {mine ? "your yes" : `a yes from ${agent.ownerName}`}.
            </span>
          </p>
        )}
      </div>
      {mine && (
        <div className="skills-actions">
          {waits && !agent.archived && !props.reading && (
            <Button
              onClick={() =>
                props.onRead({
                  skillId: skill.id,
                  name: skill.name,
                  version: skill.version,
                })
              }
            >
              <span>
                Read version {skill.version}
                <span className="w-hidden-text"> of {skill.name}</span>
              </span>
            </Button>
          )}
          <SendButton
            send={() => api.take(agent.id, skill.id)}
            onDone={(now) =>
              props.onTaken(
                now,
                `${agent.name} doesn't have ${skill.name} any more.`,
              )
            }
          >
            <span>
              Take away
              <span className="w-hidden-text"> {skill.name}</span>
            </span>
          </SendButton>
        </div>
      )}
    </li>
  );
}

/** Shows everything that a yes is about, and only then the button for it. */
function Review(props: {
  api: Skills;
  agent: Agent;
  reading: Reading;
  given?: GivenSkill;
  onStop: () => void;
  onGiven: (now: GivenList, what: string) => void;
}) {
  const { api, agent, reading, given } = props;
  const before = given?.accepted;
  const { skillId, name, version } = reading;
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  const answer = useVersion(api, skillId, version);
  const content = answer?.ok ? answer.version.content : undefined;
  const has = before !== undefined && before !== version;
  const problem = answer && !answer.ok && (
    <Note kind="problem">{answer.message}</Note>
  );
  const first = "Read all of it first, including any files.";
  const actions = (
    <>
      {content && (
        <SendButton
          kind="main"
          send={() => api.give(agent.id, skillId, version)}
          onDone={(now) =>
            props.onGiven(
              now,
              `${agent.name} has version ${version} of ${name}.`,
            )
          }
        >
          {has ? `Use version ${version}` : `Give it to ${agent.name}`}
        </SendButton>
      )}
      <Button onClick={props.onStop}>
        {has ? `Keep version ${before}` : "Cancel"}
      </Button>
    </>
  );
  if (has)
    return (
      <NeedsYouCard
        title={`Use version ${version} of ${name}?`}
        titleRef={heading}
        actions={actions}
      >
        <div className="skills-review">
          {problem}
          <div className="skills-message" aria-live="polite">
            {given && given.skill.version > version && (
              <Note>
                Version {given.skill.version} is newer. Your yes only covers
                version {version}.
              </Note>
            )}
          </div>
          {content && (
            <>
              <Changes {...{ api, skillId, before }} now={content} />
              <div>
                <SkillTexts content={content} open />
              </div>
              <p className="skills-remark">{first}</p>
              <SkillTiming agent={agent} />
            </>
          )}
        </div>
      </NeedsYouCard>
    );
  return (
    <section className="skills-review" aria-labelledby={id}>
      <h3 id={id} ref={heading} tabIndex={-1}>
        {name}, version {version}
      </h3>
      {problem}
      {content && (
        <>
          <Card>
            <SkillTexts content={content} open />
          </Card>
          <Note>{first}</Note>
          <SkillTiming agent={agent} />
        </>
      )}
      <Buttons>{actions}</Buttons>
    </section>
  );
}

function Changes(props: {
  api: Skills;
  skillId: string;
  before: number;
  now: Parameters<typeof changedParts>[1];
}) {
  const old = useVersion(props.api, props.skillId, props.before);
  if (!old) return null;
  if (!old.ok) return <Note kind="problem">{old.message}</Note>;
  if (old.version.step.number !== props.before) return null;
  const parts = changedParts(old.version.content, props.now);
  return (
    <>
      <p className="skills-remark">
        {parts.length > 0
          ? `Different from version ${props.before}: ${parts.join(", ")}.`
          : `The content is the same as in version ${props.before}.`}
      </p>
      {parts.length > 0 && (
        <SkillChanges before={old.version.content} after={props.now} />
      )}
    </>
  );
}

function Choose(
  props: Props & {
    skills: Skills;
    given: GivenSkill[];
    onRead: (reading: Reading) => void;
  },
) {
  const { base, given, live, skills } = props;
  const { result } = useSkills({ api: skills, live });
  const [picked, setPicked] = useState("");
  if (!result) return null;
  if (!result.ok) return <Note kind="problem">{result.message}</Note>;
  const free = result.skills.filter(
    (skill) =>
      !skill.archived && !given.some((one) => one.skill.id === skill.id),
  );
  if (free.length === 0)
    return (
      <p className="quiet">
        {result.skills.length === 0 ? (
          <>
            This workspace has no skills yet.{" "}
            <Link to={`${base}/skills`}>Write one</Link>
          </>
        ) : (
          "There is no other skill to give."
        )}
      </p>
    );
  const skill = free.find((one) => one.id === picked);
  return (
    <div className="skills-give">
      <ChoiceField
        label="Give a skill"
        hint="You read all of it before the agent gets it."
        value={skill?.id ?? ""}
        onChange={(event) => setPicked(event.target.value)}
      >
        <option value="">Choose a skill</option>
        {free.map((one) => (
          <option key={one.id} value={one.id}>
            {one.name}
          </option>
        ))}
      </ChoiceField>
      <Button
        aria-disabled={!skill}
        onClick={() => {
          if (skill)
            props.onRead({
              skillId: skill.id,
              name: skill.name,
              version: skill.version,
            });
        }}
      >
        Read it
      </Button>
    </div>
  );
}
