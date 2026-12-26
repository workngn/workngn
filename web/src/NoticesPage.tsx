import { useEffect, useState } from "react";
import { Button, Buttons, Card, Note } from "./design";
import { followFocus } from "./focus";
import {
  askForPermission,
  isPaused,
  morningAfter,
  type NoticeChoice,
  type Permission,
  permissionNow,
  type SetNotices,
} from "./notices";
import { useReturn } from "./useReturn";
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
      <title>Notifications – Workngn</title>
      <h1>Notifications</h1>
      <p>
        A notification tells you about mentions, direct messages and work that
        waits for you, while {permission === "app" ? "the app" : "Workngn"} is
        open{permission === "app" ? "" : " in a tab"}. Your inbox keeps
        everything, with or without notifications.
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
            Browsers show notifications only over HTTPS, and this server uses
            plain HTTP.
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

const until = new Intl.DateTimeFormat(undefined, {
  weekday: "long",
  hour: "numeric",
  minute: "2-digit",
});

export function Pause(props: Props & { choice: NoticeChoice }) {
  const { choice, send, onSaved } = props;
  const [sending, setSending] = useState<NoticeChoice>(); // shown at once
  const [problem, setProblem] = useState("");
  const [now, setNow] = useState(Date.now);
  const paused = isPaused(choice, Math.max(now, Date.now()));
  useEffect(() => {
    if (!choice.pausedUntil) return;
    const left = Date.parse(choice.pausedUntil) - Date.now();
    if (left <= 0) return;
    const timer = setTimeout(() => setNow(Date.now()), left + 100);
    return () => clearTimeout(timer);
  }, [choice.pausedUntil]);

  async function choose(next: NoticeChoice) {
    if (sending) return;
    setSending(next);
    setProblem("");
    const result = await send(next);
    if (result.ok) onSaved(next);
    setSending(undefined);
    if (!result.ok) setProblem(result.message);
  }
  const [button] = useState(followFocus);
  const { hideText } = choice;

  return (
    <div className="stack">
      <h2>Settings for all your devices</h2>
      <p role="status">
        {choice.off && "Notifications from this workspace are off."}
        {!choice.off &&
          (paused && choice.pausedUntil
            ? `Paused until ${until.format(new Date(choice.pausedUntil))}.`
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
          checked={!(sending ?? choice).hideText}
          onChange={() => choose({ ...choice, hideText: !hideText })}
        />
        <span>
          Show the message in notifications
          <span className="quiet">
            Without it, they say only “New message in Workngn”.
          </span>
        </span>
      </label>
      {problem && <Note kind="problem">{problem}</Note>}
    </div>
  );
}
