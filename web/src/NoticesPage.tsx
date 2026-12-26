import { useEffect, useState } from "react";
import { Button, Buttons, Card, Note } from "./design";
import { followFocus } from "./focus";
import { localFormat } from "./localTime";
import {
  askForPermission,
  isPaused,
  morningAfter,
  type NoticeChoice,
  type Permission,
  permissionNow,
  type SetNotices,
} from "./notices";
import { useSaveChoice } from "./SaveFeedback";
import { SideLink } from "./SideLink";
import { useReturn } from "./useReturn";
import { WorkspaceTitle } from "./WorkspaceTitle";
import "./notices.css";

type Props = {
  choice: NoticeChoice | undefined;
  send: SetNotices;
  onSaved: (choice: NoticeChoice) => void;
};

/** Where people allow system notifications in this browser, pause them or turn them off. */
export function NoticesPage(props: Props) {
  const [permission, setPermission] = useState(permissionNow);
  useReturn(() => setPermission(permissionNow())); // they may have changed it in the browser
  return (
    <div className="stack">
      <WorkspaceTitle>Notifications</WorkspaceTitle>
      <h1>Notifications</h1>
      <p>
        A notification tells you about mentions, direct messages and work that
        waits for you, while {permission === "app" ? "the app" : "Workngn"} is
        open{permission === "app" ? "" : " in a tab"}. Your inbox keeps
        everything, with or without notifications, also when an agent needs your
        permission or has a question.
      </p>
      <Card>
        <ThisBrowser
          permission={permission}
          onAsk={async () => setPermission(await askForPermission())}
        />
      </Card>
      {props.choice && (
        <Card>
          <Pause {...props} choice={props.choice} />
        </Card>
      )}
    </div>
  );
}

export function ThisBrowser(props: {
  permission: Permission;
  onAsk: () => void;
}) {
  if (props.permission === "app")
    return (
      <div className="stack">
        <h2>In this app</h2>
        <p>
          The app shows them. Before the first one, your computer asks whether
          it may. If none appear, allow them for Workngn in your computer’s
          settings.
        </p>
      </div>
    );
  return (
    <div className="stack">
      <h2>In this browser</h2>
      <div role="status">
        {props.permission === "ask" && (
          <p>Your browser will ask you once more. Choose “Allow” there.</p>
        )}
        {props.permission === "granted" && (
          <Note kind="good">This browser may show notifications.</Note>
        )}
        {props.permission === "denied" && (
          <Note>
            This browser blocks notifications from Workngn. To get them, allow
            them for this site in the browser’s settings.
          </Note>
        )}
        {props.permission === "insecure" && (
          <Note>
            This connection isn't secure. Open Workngn at an address that starts
            with https:// to get browser notifications.
          </Note>
        )}
        {props.permission === "missing" && (
          <Note>
            This browser can’t show notifications. To get them, use a browser on
            a computer or the desktop app.
          </Note>
        )}
      </div>
      {props.permission === "ask" && (
        <Buttons>
          <Button kind="main" onClick={props.onAsk}>
            Allow notifications
          </Button>
        </Buttons>
      )}
    </div>
  );
}

const minutes = (count: number) => () => new Date(Date.now() + count * 60_000);
const pauses = [
  { name: "30 minutes", end: minutes(30) },
  { name: "1 hour", end: minutes(60) },
  { name: "4 hours", end: minutes(240) },
  { name: "Until tomorrow, 8:00", end: () => morningAfter(new Date()) },
];

function usePaused(choice: NoticeChoice) {
  const [, setNow] = useState(Date.now);
  useReturn(() => setNow(Date.now()));
  useEffect(() => {
    if (!choice.pausedUntil) return;
    const left = Date.parse(choice.pausedUntil) - Date.now();
    if (left <= 0) return;
    const timer = setTimeout(() => setNow(Date.now()), left + 100);
    return () => clearTimeout(timer);
  }, [choice.pausedUntil]);
  return !choice.off && isPaused(choice, Date.now());
}

export function PauseLink(props: { base: string; choice: NoticeChoice }) {
  return usePaused(props.choice) ? (
    <SideLink to={`${props.base}/notifications`}>Notifications paused</SideLink>
  ) : null;
}

export function Pause(props: Props & { choice: NoticeChoice }) {
  const { choice, send, onSaved } = props;
  const paused = usePaused(choice);
  const { pending, choose, status, problem } = useSaveChoice(
    async (next: NoticeChoice) => {
      const result = await send(next);
      if (result.ok) onSaved(next);
      return result;
    },
  );
  const [button] = useState(followFocus);
  const current = pending ?? choice;
  const { hideText } = current;

  return (
    <div className="stack">
      <h2>Settings for all your devices</h2>
      <p>
        {choice.off && "Notifications from this workspace are off."}
        {!choice.off &&
          (paused && choice.pausedUntil
            ? `Paused until ${localFormat("pause").format(new Date(choice.pausedUntil))}.`
            : "Notifications from this workspace are on.")}
      </p>
      {choice.off || paused ? (
        <Buttons>
          <Button ref={button} onClick={() => choose({ off: false, hideText })}>
            Turn on again
          </Button>
        </Buttons>
      ) : (
        <>
          <h3>Pause for a time</h3>
          <Buttons>
            {pauses.map(({ name, end }) => (
              <Button
                ref={button}
                key={name}
                onClick={() =>
                  choose({
                    off: false,
                    hideText,
                    pausedUntil: end().toISOString(),
                  })
                }
              >
                {name}
              </Button>
            ))}
          </Buttons>
          <Buttons>
            <Button
              ref={button}
              onClick={() => choose({ off: true, hideText })}
            >
              Turn off
            </Button>
          </Buttons>
        </>
      )}
      <label className="notices-text">
        <input
          type="checkbox"
          checked={!hideText}
          onChange={() => choose({ ...current, hideText: !hideText })}
        />
        <span>
          Show the message in notifications
          <span className="quiet">
            Without it, they say “New message in Workngn” or how many new things
            are in your inbox.
          </span>
        </span>
      </label>
      {status}
      {problem && <Note kind="problem">{problem}</Note>}
    </div>
  );
}
