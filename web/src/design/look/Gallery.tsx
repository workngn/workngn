import { type ReactNode, useState } from "react";
import {
  AddFiles,
  AgentSign,
  AgentUse,
  AgentUses,
  AgentWord,
  Blocked,
  Board,
  BoardCard,
  BoardColumn,
  BrokenLine,
  Button,
  Buttons,
  Card,
  ChannelName,
  ChoiceField,
  ConnectionState,
  type ConnectionStateName,
  chooseFiles,
  connectionStates,
  Disclosure,
  DropLine,
  DropPlace,
  EmptyState,
  ErrorState,
  Fact,
  Field,
  FindRows,
  GroupSign,
  HiddenBlocker,
  holdsWords,
  Icon,
  InboxList,
  InboxRow,
  iconNames,
  Label,
  LinesChanged,
  LinkedTicket,
  LinkedTickets,
  ListRow,
  LoadingLines,
  LoadingState,
  Logo,
  LongField,
  Mention,
  MessageFiles,
  MessageLink,
  MoveMenu,
  NameList,
  NeedsYouCard,
  NeedsYouCount,
  NewLine,
  Note,
  NothingWaits,
  PeopleChoice,
  PersonSign,
  PhoneBar,
  PictureView,
  Priority,
  type PriorityLevel,
  priorities,
  Question,
  RunFold,
  RunHead,
  RunLimit,
  RunLine,
  RunLog,
  RunResult,
  RunState,
  type RunStateName,
  runStates,
  Scene,
  SendButton,
  SentPart,
  type ShownFile,
  SideHeading,
  SideList,
  SidePanel,
  Step,
  Steps,
  Tag,
  TagChoice,
  type TagColor,
  TagColorChoice,
  type TagOne,
  Tags,
  TalkToResult,
  TicketLink,
  WaitingFile,
  WaitingFiles,
  Wordmark,
} from "../index";
import deskByWindow from "../scenes/desk-by-window.webp";
import emptyBoard from "../scenes/empty-board.webp";
import emptyTray from "../scenes/empty-tray.webp";
import roomAtDusk from "../scenes/room-at-dusk.webp";

/** Opens the large view over the page, as a click on a picture in a message does. */
function LargePicture() {
  const pictures = [sampleFiles.sketch, sampleFiles.room, sampleFiles.board];
  const [at, setAt] = useState<number>();
  const open = at === undefined ? undefined : pictures[at];
  return (
    <>
      <Button onClick={() => setAt(0)}>Show a picture large</Button>
      {open && at !== undefined && (
        <PictureView
          file={open}
          large={open.picture.src}
          place={`${at + 1} of ${pictures.length}`}
          onClose={() => setAt(undefined)}
          onPrevious={at > 0 ? () => setAt(at - 1) : undefined}
          onNext={at < pictures.length - 1 ? () => setAt(at + 1) : undefined}
        />
      )}
    </>
  );
}

function Part(props: { name: string; children: ReactNode }) {
  return (
    <section className="look-part">
      <h2 className="look-name">{props.name}</h2>
      <div className="look-show">{props.children}</div>
    </section>
  );
}

const nothing = () => {};

const sampleFiles = {
  sketch: {
    id: "f1",
    name: "board-sketch.png",
    size: 348_160,
    type: "image/png",
    href: "#file",
    picture: {
      src: deskByWindow,
      width: 1120,
      height: 630,
      text: "A desk by a window",
    },
  },
  room: {
    id: "f2",
    name: "room.jpg",
    size: 2_306_867,
    type: "image/jpeg",
    href: "#file",
    picture: { src: roomAtDusk, width: 880, height: 1320 },
  },
  board: {
    id: "f3",
    name: "empty-board.webp",
    size: 81_920,
    type: "image/webp",
    href: "#file",
    picture: { src: emptyBoard, width: 640, height: 400 },
  },
  tray: {
    id: "f4",
    name: "a-very-long-name-for-a-picture-of-a-tray.png",
    size: 512_000,
    type: "image/png",
    href: "#file",
    picture: { src: emptyTray, width: 640, height: 400 },
  },
  notes: {
    id: "f5",
    name: "workshop-notes.pdf",
    size: 1_258_291,
    type: "application/pdf",
    href: "#file",
  },
  export: {
    id: "f6",
    name: "export-2026-12.zip",
    size: 18_874_368,
    type: "application/zip",
    href: "#file",
  },
  gone: {
    id: "f7",
    name: "old-plan.docx",
    size: 40_960,
    type: "application/msword",
    href: "#file",
    gone: true,
  },
  long: {
    id: "f8",
    name: "a-very-long-name-that-does-not-fit-into-one-line-of-a-row.csv",
    size: 900,
    type: "text/csv",
    href: "#file",
  },
} satisfies Record<string, ShownFile>;

const tenFiles: ShownFile[] = [
  ...[1, 2, 3, 4, 5, 6, 7].map((n) => ({
    ...[sampleFiles.sketch, sampleFiles.board, sampleFiles.room][n % 3],
    id: `t${n}`,
    name: `picture-${n}.png`,
  })),
  { ...sampleFiles.notes, id: "t8" },
  { ...sampleFiles.export, id: "t9" },
  { ...sampleFiles.long, id: "t10" },
] as ShownFile[];

const twins = [
  { id: "6", name: "Sam Okoro", note: "sam@example.com" },
  { id: "7", name: "Sam Okoro", note: "s.okoro@example.org" },
];

const named = [
  { id: "3", name: "Chidi Adeyemi" },
  { id: "4", name: "Claude", agent: true, note: "Agent" },
  { id: "all", name: "channel", everyone: true, note: "Everyone here" },
];

const team = [
  { id: "1", name: "Ana Pereira", note: "You" },
  { id: "2", name: "Bo Lindqvist" },
  { id: "3", name: "Chidi Adeyemi" },
  { id: "4", name: "Claude", agent: true, note: "Agent" },
  { id: "5", name: "Dana Okafor" },
];

/** Every part in all its states. The page shows this twice: in light and in dark. */
export function Parts() {
  return (
    <>
      <Part name="Logo and name">
        <Logo size={56} />
        <span style={{ fontSize: "2rem" }}>
          <Wordmark />
        </span>
        <Wordmark />
      </Part>

      <Part name="Buttons">
        <Buttons>
          <Button kind="main">Create ticket</Button>
          <Button>Show steps</Button>
          <Button kind="quiet">5 replies</Button>
          <Button kind="main" aria-disabled="true">
            Sending
          </Button>
          <Button aria-disabled="true">Stop run</Button>
          <Button kind="main" large>
            See what works today
          </Button>
          <Button large>Read the changelog</Button>
        </Buttons>
        <Buttons>
          <Button>Keep Bo</Button>
          <Button kind="danger">Remove Bo</Button>
          <a className="w-button w-button-quiet" href="#people">
            Show people
          </a>
          <Disclosure name="Channel settings" open>
            <Button>Archive channel</Button>
          </Disclosure>
        </Buttons>
        <div style={{ width: "11rem" }}>
          <Button>A button whose words need more than one line</Button>
        </div>
      </Part>

      <Part name="Send button and question">
        <div className="look-column">
          <SendButton
            send={async () => ({
              ok: false as const,
              message: "The server can't be reached. Try again.",
            })}
            onDone={() => {}}
          >
            Join the channel
          </SendButton>
          <Question
            text="Remove Bo from Acme? They lose access at once. Their messages stay."
            keep="Keep Bo"
            onKeep={() => {}}
          >
            <Button>Remove Bo</Button>
          </Question>
        </div>
      </Part>

      <Part name="Fields">
        <div className="look-column">
          <Field label="Name of the channel" defaultValue="app" />
          <Field
            label="Email"
            hint="We only use it to sign you in."
            placeholder=""
          />
          <Field
            label="Password"
            type="password"
            defaultValue="short"
            problem="Use at least 12 characters."
          />
          <div style={{ width: "11rem" }}>
            <Field
              label="Name"
              defaultValue="Release notes!"
              problem="Use only letters, numbers and the signs - and _."
            />
          </div>
          <ChoiceField label="Colors" defaultValue="system">
            <option value="system">Same as computer</option>
            <option value="light">Light</option>
            <option value="dark">Dark</option>
          </ChoiceField>
          <LongField label="Comment" hint="Needed to send a result back." />
        </div>
      </Part>

      <Part name="Labels">
        <Label icon="ticket">Todo</Label>
        <Label kind="active" icon="working">
          In progress
        </Label>
        <Label kind="good" icon="finished">
          Works today
        </Label>
        <Label kind="problem" icon="failed">
          Not sent
        </Label>
        <Label kind="needs-you" icon="needs-you">
          Needs you
        </Label>
        <Label>Owner</Label>
      </Part>

      <Part name="Connected or not">
        {(Object.keys(connectionStates) as ConnectionStateName[]).map(
          (state) => (
            <ConnectionState key={state} state={state} />
          ),
        )}
      </Part>

      <Part name="States of a run">
        {(Object.keys(runStates) as RunStateName[]).map((state) => (
          <RunState key={state} state={state} />
        ))}
      </Part>

      <Part name="Board">
        <div className="look-wide">
          <div className="look-row">
            {(Object.keys(priorities) as PriorityLevel[]).map((level) => (
              <Priority key={level} level={level} />
            ))}
          </div>
          <BoardExample />
          <div className="look-menu-open">{move("APP-12", "Todo", true)}</div>
        </div>
      </Part>

      <Part name="Steps">
        <div className="look-column look-wide">
          <Card>
            <Steps>
              <Step name="Connect a computer" state="done" />
              <Step name="Bring the computer online" state="done" />
              <Step name="Install Git and Claude Code" state="next">
                <p>
                  Claude Code is missing on this computer. Install it, then type
                  this there: <code>workbench-runner check</code>
                </p>
                <p>
                  <a href="#computers">See your computers</a>
                </p>
              </Step>
              <Step name="Approve a folder for a project" state="later">
                <p>Nobody reads this yet.</p>
              </Step>
              <Step name="Save an API key for Claude Code" state="later" />
            </Steps>
          </Card>
        </div>
      </Part>

      <Part name="A ticket in a message">
        <div className="look-column look-wide">
          <div className="look-message">
            <p>
              Three belong together:{" "}
              <TicketLink
                number="APP-12"
                title="Login fails for me"
                status="In progress"
                stage="going"
                assignee={{
                  name: "Ana",
                  sign: <PersonSign name="Ana" small />,
                }}
                href="#app-12"
              />
              , then{" "}
              <TicketLink
                number="APP-15"
                title="Search takes several seconds when the project has more than a thousand tickets, and the page shows nothing"
                status="Todo"
                stage="waiting"
                href="#app-15"
              />{" "}
              and{" "}
              <TicketLink
                number="LONGPREFIX-10482"
                title="Write the release notes"
                status="Done"
                stage="done"
                assignee={{
                  name: "Claude",
                  sign: <AgentSign name="Claude" small />,
                }}
                href="#long"
              />
              . Ana explains it in{" "}
              <MessageLink name="Message in # shop" href="#message" />. We
              dropped{" "}
              <TicketLink
                number="APP-9"
                title="Old sign-in page"
                status="Cancelled"
                stage="cancelled"
                href="#app-9"
              />{" "}
              last week.
            </p>
            <p>
              Somebody who may not see the ticket reads only what was typed:
              PAY-7 is next.
            </p>
          </div>
        </div>
      </Part>

      <Part name="Linked tickets">
        <div className="look-column look-wide">
          <p>
            <Blocked /> stands on a card, in a row and beside the status.
          </p>
          <LinkedTickets name="Sub-tickets">
            <LinkedTicket
              number="APP-13"
              title="Find out which browsers fail"
              status="Done"
              stage="done"
              assignee={{ name: "Ana", sign: <PersonSign name="Ana" small /> }}
              href="#app-13"
              onRemove={() => {}}
            />
            <LinkedTicket
              number="APP-14"
              title="Repair the cookie that the login sets, also for people who come back after a long time away"
              status="In progress"
              stage="going"
              assignee={{
                name: "Claude",
                sign: <AgentSign name="Claude" small />,
              }}
              href="#app-14"
              onRemove={() => {}}
            />
          </LinkedTickets>
          <LinkedTickets name="Blocked by">
            <LinkedTicket
              number="OPS-4"
              title="Renew the certificate"
              status="Todo"
              stage="waiting"
              href="#ops-4"
              onRemove={() => {}}
            />
            <HiddenBlocker />
          </LinkedTickets>
          <LinkedTickets name="Related">
            <LinkedTicket
              number="APP-9"
              title="Old sign-in page"
              status="Cancelled"
              stage="cancelled"
              href="#app-9"
            />
          </LinkedTickets>
        </div>
      </Part>

      <Part name="Search in a list">
        <FindExample />
      </Part>
      <Part name="Labels of tickets">
        <div className="look-column look-wide">
          <Tags>
            {sampleTags.map((one) => (
              <Tag key={one.id} name={one.name} color={one.color} />
            ))}
            <Tag
              name="a-label-with-a-very-long-name-that-somebody-typed-without-any-space"
              color="gray"
            />
          </Tags>
          <TagsExample />
        </div>
      </Part>

      <Part name="A run of an agent">
        <div className="look-wide">
          <Question
            text="Start Claude on APP-12?"
            detail={
              <>
                <span>
                  It gets the ticket and 6 messages by Sam, Ana and Bo.
                </span>
                <Button kind="quiet">See the text</Button>
                <span>
                  It works on Sams-MacBook, for up to 60 minutes or about US$10.
                </span>
              </>
            }
            keep="Cancel"
            onKeep={nothing}
          >
            <Button kind="main">Start</Button>
          </Question>

          <RunHead
            agent="Claude"
            number={1}
            state="working"
            detail="for 4 min"
            actions={<Button>Stop</Button>}
          >
            <span>Started by Sam on Sams-MacBook</span>
            <Button kind="quiet">What Claude received</Button>
          </RunHead>
          <RunLimit name="Time" share={4 / 60}>
            4 of 60 minutes
          </RunLimit>
          <RunLimit name="Cost, estimated" share={0.85}>
            US$8.50 of US$10
          </RunLimit>
          <RunLog name="Log of run 1">
            <RunLine kind="note" time="14:02">
              Made a copy of web-app, from main at 3f2a91c
            </RunLine>
            <RunLine kind="said" time="14:03">
              The email is compared with its capital letters. I’ll fix that.
            </RunLine>
            <RunLine kind="read" time="14:03">
              login.go
            </RunLine>
            <RunLine
              kind="changed"
              time="14:03"
              result={<LinesChanged added={3} removed={1} />}
            >
              login.go
            </RunLine>
            <RunLine
              kind="ran"
              time="14:04"
              result={
                <Label kind="problem" icon="failed">
                  failed
                </Label>
              }
              more={
                "--- FAIL: TestLogin (0.01s)\n    login_test.go:42: want ok, got 401\nFAIL"
              }
            >
              go test ./...
            </RunLine>
            <RunLine kind="refused" time="14:05" result="not on Sam’s list">
              curl example.com
            </RunLine>
          </RunLog>
          <Disclosure name="Claude used the workspace, 12 requests" open>
            <AgentUses name="What Claude wrote">
              <AgentUse
                kind="commented"
                time="14:06"
                result={<a href="#uses">Open</a>}
              >
                on APP-12
              </AgentUse>
              <AgentUse
                kind="created"
                time="14:07"
                result={<a href="#uses">Open</a>}
              >
                APP-31 Old accounts exist twice
              </AgentUse>
            </AgentUses>
            <Disclosure name="10 more requests" open>
              <AgentUses name="What Claude read">
                <AgentUse kind="searched" time="14:03" result="8 found">
                  messages for “login email”
                </AgentUse>
                <AgentUse kind="read" time="14:04">
                  a thread in #support
                </AgentUse>
                <AgentUse kind="refused" time="14:05" result="over the limit">
                  a search for tickets
                </AgentUse>
              </AgentUses>
            </Disclosure>
          </Disclosure>

          <RunHead
            agent="Claude"
            number={2}
            state="waiting"
            reason="It waits because Sams-MacBook is offline."
            actions={<Button>Stop</Button>}
          />
          <RunHead
            agent="Claude"
            number={3}
            state="interrupted"
            detail="after 12 min, about US$1.40"
            reason="It finished while the computer was disconnected."
            actions={<Button>Retry</Button>}
          >
            <span>The work so far is on the branch agent/app-12-3.</span>
          </RunHead>

          <SentPart title="The ticket" by="APP-12, by Sam">
            {
              "Login fails for me\n\nWhen my email has a capital letter, I can’t sign in."
            }
          </SentPart>
          <SentPart
            title="Message"
            by="Ana, 09:12, edited"
            action={<Button kind="quiet">Remove the old version</Button>}
            note="The agent has read the old version, and the log may still quote it."
          >
            It happens with Ana@example.com too.
          </SentPart>
          <SentPart
            title="Message"
            by="Bo, 09:15"
            removed="This message was deleted, so its text is gone here too."
          />
          <Note>
            Claude Code adds its own instructions, which we can’t show.
          </Note>
        </div>
      </Part>

      <Part name="The result of a run, and older runs">
        <div className="look-column look-wide">
          <RunFold
            agent="Claude"
            number={4}
            state="waiting"
            detail="for 2 min"
            reason="It waits because Sams-MacBook is offline."
            fixed
          />
          <RunHead agent="Claude" number={3} state="finished" detail="today">
            <span>Started by Sam on Sams-MacBook</span>
          </RunHead>
          <RunResult
            facts={[
              { name: "Branch", value: "agent/APP-12-3", copy: true },
              { name: "Folder", value: "APP-12-3" },
              { name: "Computer", value: "Sams-MacBook" },
            ]}
            warning="Git starts changed files by itself. Read the changes before you open the folder."
            note="Read the changes before you run them. Running them gives them your rights."
          >
            Changed 2 files. Nothing is merged yet.
          </RunResult>
          <RunFold
            agent="Claude"
            number={2}
            state="stopped"
            detail="yesterday"
            reason="Somebody stopped it."
            more="Started by Sam on Sams-MacBook"
          />
          <RunFold
            agent="Claude"
            number={1}
            state="failed"
            detail="on Monday"
            reason="It ended with a problem."
            more="Started by Sam on Sams-MacBook"
            open
          >
            <RunResult
              facts={[
                {
                  name: "Branch",
                  value: "agent/APP-12-1",
                  copy: true,
                },
                {
                  name: "Computer",
                  value: "sams-macbook-pro-16-inch-2026-with-a-very-long-name",
                },
                { name: "Folder", value: "APP-12-1" },
              ]}
            >
              Changed nothing.
            </RunResult>
          </RunFold>
        </div>
      </Part>
      <Part name="Person and agent signs">
        <span className="look-pair">
          <PersonSign name="Sam" /> Sam
        </span>
        <span className="look-pair">
          <PersonSign name="Ana" /> Ana
        </span>
        <span className="look-pair">
          <PersonSign name="Dee" /> Dee
        </span>
        <span className="look-pair">
          <PersonSign name="Lin" /> Lin
        </span>
        <span className="look-pair">
          <AgentSign name="Claude" /> Claude <AgentWord />
        </span>
        <span className="look-pair">
          <PersonSign name="Sam" small /> Sam
        </span>
        <span className="look-pair">
          <AgentSign name="Claude" small /> Claude <AgentWord />
        </span>
        <span className="look-pair">
          <Logo size={22} /> Workngn
        </span>
      </Part>

      <Part name="Messages of one person">
        <ul className="look-messages">
          <li className="w-message-row">
            <PersonSign name="Ana" />
            <p>
              <strong>Ana</strong> <time>14:02</time>
            </p>
            <p>The login fails again on the test server.</p>
          </li>
          <li className="w-message-row w-message-row-follows">
            <time className="w-message-time" dateTime="2026-12-24T14:03">
              14:03
            </time>
            <p>
              Only for people whose email has a capital letter.{" "}
              <span className="w-message-edited">(edited)</span>
            </p>
            <div className="look-under">
              <Label>👍 2</Label>
              <a href="#replies">3 replies</a>
            </div>
          </li>
          <li className="w-message-row w-message-row-follows">
            <time className="w-message-time" dateTime="2026-12-24T14:05">
              14:05
            </time>
            <p>
              I wrote it down as a ticket, with the steps to see it and the two
              accounts that I tried, so nobody has to ask me again tomorrow.
            </p>
          </li>
          <li className="w-message-row">
            <PersonSign name="Bo" />
            <p>
              <strong>Bo</strong> <time>14:06</time>
            </p>
            <p>Thanks, I take it.</p>
          </li>
          <li className="w-message-row w-message-row-follows">
            <time className="w-message-time" dateTime="2026-12-24T14:06">
              14:06
            </time>
            <p>Give me an hour.</p>
          </li>
        </ul>
      </Part>

      <Part name="Needs you">
        <span className="look-pair">
          Needs you <NeedsYouCount count={1} />
        </span>
        <span className="look-pair">
          Needs you <NeedsYouCount count={12} />
        </span>
        <div className="look-column">
          <NeedsYouCard
            title="Claude asks to run a command"
            actions={
              <>
                <Button kind="main">Allow once</Button>
                <Button>Allow for this run</Button>
                <Button>Refuse</Button>
              </>
            }
          >
            <Fact name="Command">
              <code>psql app_test -f migrations/0014_lowercase_emails.sql</code>
            </Fact>
            <Fact name="Where">On your computer, in the test database</Fact>
            <Fact name="What follows, says Claude">
              The emails of 3 test accounts become lowercase. Nothing else
              changes.
            </Fact>
            <Fact name="Without an answer">
              It’s refused at 10:05, and Claude is told.
            </Fact>
          </NeedsYouCard>
        </div>
      </Part>

      <Part name="Cards">
        <div className="look-column">
          <Card>
            <strong>APP-12</strong> Login fails when the email has a capital
            letter
          </Card>
          <Card soft>
            <Fact name="Priority">High</Fact>
          </Card>
        </div>
      </Part>

      <Part name="List rows">
        <div className="look-column">
          <ListRow href="#general">
            <Icon name="channel" /> general
          </ListRow>
          <ListRow href="#app" current>
            <Icon name="channel" /> app
          </ListRow>
          <ListRow href="#ana" end={<NeedsYouCount count={2} />}>
            <PersonSign name="Ana" small /> Ana
          </ListRow>
          <ListRow href="#release" unread>
            <Icon name="channel" /> release
          </ListRow>
          <NewLine />
        </div>
        <div className="look-column">
          <SideList name="Example of the side list">
            <ListRow href="#needs" end={<NeedsYouCount count={1} />}>
              <Icon name="needs-you" /> Needs you
            </ListRow>
            <SideHeading>Channels</SideHeading>
            <ListRow href="#general2">
              <Icon name="channel" /> general
            </ListRow>
            <ListRow href="#app2" current>
              <Icon name="channel" /> app
            </ListRow>
            <ListRow href="#release2" unread>
              <Icon name="channel" /> release
            </ListRow>
            <ListRow href="#support2" unread mention>
              <Icon name="channel" /> support
            </ListRow>
            <ListRow href="#owners">
              <Icon name="private" />
              <span className="w-hidden-text">Private</span> owners
            </ListRow>
            <SideHeading
              end={
                <a
                  className="w-side-add"
                  href="#new"
                  aria-label="New message"
                  title="New message"
                >
                  <Icon name="add" />
                </a>
              }
            >
              Direct messages
            </SideHeading>
            <ListRow href="#claude">
              <AgentSign name="Claude" small /> Claude
            </ListRow>
            <ListRow href="#bo" unread>
              <PersonSign name="Bo Lindqvist" small /> Bo Lindqvist
            </ListRow>
            <ListRow href="#three">
              <GroupSign count={3} small /> Ana, Bo, Chidi
            </ListRow>
            <ListRow href="#dana" quiet end="Closed">
              <PersonSign name="Dana Okafor" small /> Dana Okafor
            </ListRow>
          </SideList>
        </div>
      </Part>

      <Part name="Choice of people">
        <div className="look-wide">
          <PeopleChoice
            label="Write to"
            hint="Up to 7 people."
            people={team}
            chosen={team.slice(1, 4)}
            onChange={nothing}
          />
          <div className="look-open-list">
            <PeopleChoice
              label="Add people"
              people={team}
              chosen={[]}
              onChange={nothing}
              startText="a"
            />
          </div>
          <PeopleChoice
            label="Two with the same name"
            people={twins}
            chosen={twins.slice(0, 1)}
            onChange={nothing}
          />
          <PeopleChoice
            label="Reviewers"
            people={team}
            chosen={team.slice(1, 3)}
            onChange={nothing}
            most={2}
          />
        </div>
      </Part>

      <Part name="Mentions">
        <div className="look-wide">
          <p>
            <Mention href="#bo2">@Bo Lindqvist</Mention> can you check this with{" "}
            <Mention kind="me">@Ana Pereira</Mention> and{" "}
            <Mention kind="agent">@Claude</Mention>? Telling{" "}
            <Mention kind="everyone">@channel</Mention> too.{" "}
            <Mention kind="gone">@Dana Okafor</Mention> wrote the first plan.
          </p>
          <div className="w-people-place look-names-above">
            <NameList
              id="look-names"
              label="People to mention"
              people={named}
              active={named[1]}
              onPick={nothing}
              above
            />
            <LongField label="Message" rows={1} defaultValue="Thanks @c" />
          </div>
        </div>
      </Part>

      <Part name="Inbox">
        <div className="look-wide">
          <InboxList name="Example of an inbox">
            <InboxRow
              sign={<PersonSign name="Bo Lindqvist" />}
              who="Bo Lindqvist"
              what="mentioned you"
              where={<a href="#release3">#release</a>}
              when="09:31"
              action={<Button>Done</Button>}
            >
              Can you look at the notes before we ship on Thursday?
            </InboxRow>
            <InboxRow
              sign={<AgentSign name="Claude" />}
              who="Claude"
              what="replied in a thread"
              where={<a href="#app3">#app</a>}
              when="Yesterday"
              action={<Button>Done</Button>}
            >
              The tests pass now. One question is left for you.
            </InboxRow>
            <InboxRow
              sign={<GroupSign count={3} />}
              who="Ana Pereira"
              what="wrote to you, Bo and Chidi"
              when="Monday"
              done
              action={<Button kind="quiet">Take back</Button>}
            >
              Lunch at one?
            </InboxRow>
          </InboxList>
        </div>
      </Part>

      <Part name="Bar on a phone">
        <div className="look-wide">
          <PhoneBar
            place="general"
            waiting={3}
            open={false}
            menuId="look-menu"
            onMenu={nothing}
          />
          <PhoneBar
            place="A channel with a very long name that does not fit"
            open
            menuId="look-menu"
            onMenu={nothing}
          />
        </div>
      </Part>

      <Part name="Channel names">
        <ChannelName name="general" />
        <ChannelName name="plans" private />
        <h2>
          <ChannelName name="a-channel-with-a-long-name" />
        </h2>
      </Part>

      <Part name="Side panel">
        <SidePanel
          title="Thread"
          onClose={nothing}
          top={
            <>
              <Button>Sum up this thread</Button>
              <Note>This place under the title stays in view.</Note>
            </>
          }
          foot={<Field label="Reply in thread" />}
        >
          <p>Login fails when the email has a capital letter.</p>
          <Note>Ana added Bo’s point to APP-12 at 9:18.</Note>
        </SidePanel>
        <SidePanel title="Talk about this ticket">
          <p>Always open, so it has no Close button.</p>
        </SidePanel>
      </Part>

      <Part name="Files in a message">
        <div className="look-column look-wide">
          <div className="look-message">
            <p>Here is the sketch for the new board.</p>
            <MessageFiles files={[sampleFiles.sketch]} />
          </div>
          <div className="look-message">
            <p>Four pictures from the workshop, and the notes.</p>
            <MessageFiles
              files={[
                sampleFiles.sketch,
                sampleFiles.room,
                sampleFiles.board,
                sampleFiles.tray,
                sampleFiles.notes,
                sampleFiles.export,
              ]}
            />
          </div>
          <div className="look-message">
            <MessageFiles
              files={[sampleFiles.notes, sampleFiles.gone, sampleFiles.long]}
            />
          </div>
          <div className="look-message">
            <p>Ten files, the most a message can have.</p>
            <MessageFiles files={tenFiles} />
          </div>
        </div>
      </Part>
      <Part name="A picture, large">
        <LargePicture />
      </Part>
      <Part name="Files in the box to write in">
        <div className="look-column look-wide">
          <DropPlace onFiles={nothing}>
            <div className="look-write">
              <WaitingFiles>
                <WaitingFile
                  name="board-sketch.png"
                  size={348_160}
                  type="image/png"
                  state="ready"
                  preview={sampleFiles.sketch.picture?.src}
                  onRemove={nothing}
                />
                <WaitingFile
                  name="workshop-notes.pdf"
                  size={1_258_291}
                  type="application/pdf"
                  state="uploading"
                  done={0.42}
                  onRemove={nothing}
                />
                <WaitingFile
                  name="export-2026-12.zip"
                  size={18_874_368}
                  type="application/zip"
                  state="failed"
                  onRemove={nothing}
                  onRetry={nothing}
                />
              </WaitingFiles>
              <Note kind="problem">
                {
                  chooseFiles(
                    [{ name: "recording.mov", size: 31 * 1024 * 1024 }],
                    3,
                  ).problems[0]
                }
              </Note>
              <div className="look-write-line">
                <AddFiles onFiles={nothing} />
                <textarea
                  className="w-field-input"
                  aria-label="Message #general"
                  placeholder="Message #general"
                  rows={1}
                />
                <Button kind="main">Send</Button>
              </div>
            </div>
          </DropPlace>
          <DropPlace onFiles={nothing} showDrop>
            <div className="look-write">
              <div className="look-write-line">
                <AddFiles onFiles={nothing} />
                <textarea
                  className="w-field-input"
                  aria-label="While files are dragged over it"
                  placeholder="Message #general"
                  rows={1}
                />
                <Button kind="main">Send</Button>
              </div>
            </div>
          </DropPlace>
          <DropPlace>
            <div className="look-write">
              <div className="look-write-line">
                <textarea
                  className="w-field-input"
                  aria-label="Where files are turned off"
                  placeholder="Where files are turned off, the button isn't there"
                  rows={1}
                />
                <Button kind="main">Send</Button>
              </div>
            </div>
          </DropPlace>
        </div>
      </Part>
      <Part name="Notes">
        <div className="look-column">
          <Note>Only people in this channel can read it.</Note>
          <Note kind="good">Saved.</Note>
          <Note kind="problem">
            The message was not sent. Check your connection and send it again.
          </Note>
        </div>
      </Part>

      <Part name="Painted scenes">
        <Scene name="empty-board" size="small" />
        <Scene name="empty-tray" size="small" />
        <Scene name="loose-cable" size="small" />
        <Scene name="side-desk" size="small" />
        <Scene name="closed-toolbox" size="small" />
        <Scene name="clear-desk" size="small" />
        <Scene name="empty-shelf" size="small" />
        <Scene name="two-chairs" size="small" />
        <Scene name="desk-by-window" size="wide" />
        <Scene name="room-at-dusk" size="tall" />
      </Part>

      <Part name="Empty and error states">
        <EmptyState
          picture={<NothingWaits width={200} />}
          title="Nothing waits for you"
          action={<Button>Go to # app</Button>}
        >
          When an agent needs your OK or a result is ready, you find it here.
        </EmptyState>
        <ErrorState
          title="This channel could not be loaded"
          action={<Button kind="main">Try again</Button>}
        >
          The server did not answer. Your messages are safe.
        </ErrorState>
        <ErrorState align="left" title="The skills can't be shown">
          The server can't be reached. This page keeps trying.
        </ErrorState>
        <LoadingState align="left">Loading…</LoadingState>
        <LoadingState>Loading Acme…</LoadingState>
        <div className="w-side-list">
          <LoadingLines />
        </div>
      </Part>

      <Part name="Icons">
        {iconNames.map((name) => (
          <span className="look-pair" key={name}>
            <Icon name={name} /> {name}
          </span>
        ))}
      </Part>

      <Part name="Line drawings">
        <TalkToResult width={360} />
        <NothingWaits width={220} />
        <BrokenLine width={220} />
      </Part>
    </>
  );
}

/** The whole page: every part in light, and beside it in dark. */
const columns = [
  "Backlog",
  "Todo",
  "In progress",
  "In review",
  "Done",
  "Cancelled",
];
const moves = (from: string) => [
  {
    name: "To another column",
    choices: columns
      .filter((name) => name !== from)
      .map((name) => ({ id: name, name })),
  },
  {
    name: "In this column",
    choices: [
      { id: "up", name: "Up", disabled: true },
      { id: "down", name: "Down" },
      { id: "top", name: "To the top", disabled: true },
      { id: "bottom", name: "To the bottom" },
    ],
  },
];
const move = (card: string, from: string, startOpen = false) => (
  <MoveMenu
    card={card}
    groups={moves(from)}
    onMove={nothing}
    startOpen={startOpen}
  />
);
const sampleTags: TagOne[] = [
  { id: "1", name: "bug", color: "pink" },
  { id: "2", name: "design", color: "purple" },
  { id: "3", name: "customer", color: "teal" },
  { id: "4", name: "docs", color: "olive" },
  { id: "5", name: "later", color: "gray" },
  { id: "6", name: "server", color: "blue" },
  { id: "7", name: "hardware", color: "brown" },
  { id: "8", name: "security", color: "teal" },
  { id: "9", name: "accessibility", color: "purple" },
  { id: "10", name: "translations", color: "pink" },
];

/** The field above a long list. Type something to see the line below it change. */
function FindExample() {
  const [typed, setTyped] = useState("");
  const [archived, setArchived] = useState(false);
  const all = ["release-notes", "error-texts", "database-changes"];
  return (
    <FindRows
      label="Find a skill"
      value={typed}
      onType={setTyped}
      count={all.filter((name) => holdsWords(name, typed.trim())).length}
      all={all.length}
      words={["skill", "skills"]}
      onClear={
        typed || archived
          ? () => {
              setTyped("");
              setArchived(false);
            }
          : undefined
      }
    >
      <ChoiceField
        label="Show"
        value={archived ? "archived" : "all"}
        onChange={(event) => setArchived(event.target.value === "archived")}
      >
        <option value="all">All</option>
        <option value="archived">Archived</option>
      </ChoiceField>
    </FindRows>
  );
}

/** The labels of a ticket, the filter above a board, and the colors of a new label. */
function TagsExample() {
  const [onTicket, setOnTicket] = useState(["1", "3"]);
  const [filter, setFilter] = useState(["2"]);
  const [color, setColor] = useState<TagColor>("teal");
  return (
    <>
      <TagChoice
        name="Labels"
        all={sampleTags}
        chosen={onTicket}
        onChange={setOnTicket}
      />
      <TagColorChoice name="Color" value={color} onChange={setColor} />
      <div style={{ paddingBottom: "19rem" }}>
        <TagChoice
          name="Filter by label"
          all={sampleTags}
          chosen={filter}
          onChange={setFilter}
          onClear={() => setFilter([])}
          startOpen
        />
      </div>
    </>
  );
}

const who = (name: string) => (
  <>
    <PersonSign name={name} small /> {name}
  </>
);

/** The board of a project, with every state of a card. Also a page of its own. */
export function BoardExample() {
  return (
    <Board name="Board of Web app">
      <BoardColumn
        name="Backlog"
        count={0}
        action={<Button kind="quiet">Add</Button>}
      />
      <BoardColumn
        name="Todo"
        count={4}
        shown
        action={<Button kind="quiet">Add</Button>}
      >
        <BoardCard
          number="APP-12"
          title="Login fails for me"
          href="#app-12"
          priority={<Priority level="high" />}
          assignee={who("Ana")}
          menu={move("APP-12", "Todo")}
          draggable
        />
        <BoardCard
          number="APP-15"
          title="Search takes several seconds when the project has more than a thousand tickets, and the page shows nothing while it waits for the answer of the server"
          href="#app-15"
          priority={<Priority level="urgent" />}
          marks={
            <Label kind="problem" icon="stopped">
              Blocked
            </Label>
          }
          menu={move("APP-15", "Todo")}
          draggable
        />
        <BoardCard
          number="LONGPREFIX-10482"
          title="Donaudampfschifffahrtsgesellschaftskapitänsmützenabzeichen"
          href="#long"
          priority={<Priority level="none" />}
          assignee={
            <>
              <AgentSign name="Claude" small /> Claude <AgentWord />
            </>
          }
          menu={move("LONGPREFIX-10482", "Todo")}
          draggable
        />
        <BoardCard
          number="APP-18"
          title="Write the release notes"
          href="#app-18"
          priority={<Priority level="low" />}
          assignee={who("Bo")}
          menu={move("APP-18", "Todo")}
          state="picked"
          draggable
        />
      </BoardColumn>
      <BoardColumn name="In progress" count={3}>
        <BoardCard
          number="APP-9"
          title="Faster search"
          href="#app-9"
          priority={<Priority level="medium" />}
          assignee={who("Sam")}
          menu={move("APP-9", "In progress")}
          state="moving"
        />
        <DropLine />
        <BoardCard
          number="APP-20"
          title="Show the number of unread threads"
          href="#app-20"
          priority={<Priority level="medium" />}
          assignee={who("Chidi")}
          menu={move("APP-20", "In progress")}
          state="saving"
        />
        <BoardCard
          number="APP-21"
          title="Rename the project"
          href="#app-21"
          priority={<Priority level="low" />}
          assignee={who("Dana")}
          menu={move("APP-21", "In progress")}
          state="back"
          problem="Bo moved it to Done just before you."
        />
      </BoardColumn>
      <BoardColumn name="In review" count={0} target empty="Drop it here" />
      <BoardColumn
        name="Done"
        count={1}
        older={<Button kind="quiet">Show older ones</Button>}
      >
        <BoardCard
          number="APP-3"
          title="Invite people by link"
          href="#app-3"
          priority={<Priority level="high" />}
          assignee={who("Ana")}
          menu={move("APP-3", "Done")}
        />
      </BoardColumn>
      <BoardColumn name="Cancelled" count={0} />
    </Board>
  );
}

export function Gallery() {
  return (
    <main className="look">
      <h1 className="look-title">Workngn design system: every part</h1>
      <p className="look-intro">
        For looking and testing. This page is not part of the built product.
      </p>
      <div className="look-halves">
        <div className="look-half w-light" data-look="light">
          <Parts />
        </div>
        <div className="look-half w-dark" data-look="dark">
          <Parts />
        </div>
      </div>
    </main>
  );
}
