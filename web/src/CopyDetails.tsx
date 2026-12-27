import { useEffect, useState } from "react";
import { useCopyButton } from "./CopyLink";
import { Button } from "./design";
import { appVersion, details, helpFor } from "./details";

type Props = {
  message: string;
  /** Milliseconds that a problem has to last first, where it often goes away by itself. */
  after?: number;
};

export function CopyDetails({ message, after = 0 }: Props) {
  const help = helpFor(message);
  if (!help) return null;
  const reason = help.show ? `${help.sentence} ` : "";
  return (
    <Copy
      key={help.sentence}
      message={message}
      after={after}
      instruction={`${reason}Give these details to ${help.recipient}.`}
    />
  );
}

const aMinute = 60_000;

/**
 * Beside a field or a button. After a lost answer people can try again at once, so the details only come
 * if that lasts.
 */
export function HelpBeside({ message }: { message: string }) {
  const lost = /The server can't be reached\.|No reply from the server\./;
  return (
    <CopyDetails message={message} after={lost.test(message) ? aMinute : 0} />
  );
}

function Copy(props: Required<Props> & { instruction: string }) {
  // Keep the time and connection of the failure, even if the next retry is much later.
  const [lines, setLines] = useState(() =>
    details(
      props.message,
      {
        pathname: globalThis.location?.pathname ?? "/",
        userAgent: globalThis.navigator?.userAgent ?? "",
        onLine: globalThis.navigator?.onLine,
      },
      new Date(),
    ),
  );
  useEffect(() => {
    appVersion().then((version) => {
      if (version)
        setLines((lines) =>
          lines?.replace("Desktop app: unknown", `Desktop app: ${version}`),
        );
    });
  }, []);
  const [blocked, setBlocked] = useState(false);
  const { after } = props;
  const [due, setDue] = useState(after === 0);
  useEffect(() => {
    if (after === 0) return;
    const timer = setTimeout(() => setDue(true), after);
    return () => clearTimeout(timer);
  }, [after]);
  const { press, word, status } = useCopyButton(
    lines ?? "",
    () => setBlocked(true),
    "Copy details",
  );
  if (!due) return null;
  return (
    <span className="copy-details w-small">
      <span>{props.instruction}</span>
      {blocked ? (
        <>
          <span role="alert">
            Copying was blocked. Copy the selected lines.
          </span>
          <textarea
            className="w-field-input"
            aria-label="Error details"
            readOnly
            rows={7}
            value={lines}
            ref={selectLines}
          />
        </>
      ) : (
        <Button kind="quiet" onClick={press}>
          {word}
        </Button>
      )}
      {status}
    </span>
  );
}

function selectLines(field: HTMLTextAreaElement | null) {
  field?.focus();
  field?.select();
}
