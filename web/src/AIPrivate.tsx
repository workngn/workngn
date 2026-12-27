import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { sentHere } from "./AIKinds";
import type { AI, AllowedAnswer } from "./ai";
import { Button, Buttons, Card, SendButton } from "./design";
import type { Live } from "./live";
import { useAnswer } from "./useAnswer";
import { useChosen } from "./useChosen";

const isProblem = (result: { ok: boolean }) => !result.ok;

function useAllowed(api: AI, live: Live) {
  const [result, change, reload] = useAnswer<AllowedAnswer>(
    api.privateAllowed,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  return { result, change, reload };
}

/** What every member may know: the workspace's choice, and never which channels use it. */
export function PrivateWords({ result }: { result: AllowedAnswer }) {
  if (!result.ok)
    return (
      <p>
        We can't tell right now whether private channels may use AI help. Direct
        messages are never sent.
      </p>
    );
  return (
    <p>
      {result.allowed
        ? "Private channels may use AI help. It's off in each of them until someone in that channel turns it on, and everyone there is told. Direct messages are never sent."
        : "Private channels are left out, and direct messages are never sent."}
    </p>
  );
}

export function PrivateForMembers({ api, live }: { api: AI; live: Live }) {
  const { result } = useAllowed(api, live);
  return result ? <PrivateWords result={result} /> : null;
}

/** Where owners decide whether private channels may use AI help. */
export function PrivateSection({ api, live }: { api: AI; live: Live }) {
  const { result, change, reload } = useAllowed(api, live);
  const [summaries] = useChosen(api, "summaries", live);
  const [drafts] = useChosen(api, "drafts", live);
  const heading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const [asking, setAsking] = useState(""); // the companies that the form named
  const [message, setMessage] = useState("");
  if (!result || !summaries || !drafts) return null;
  const allowed = result.ok && result.allowed;
  // Without both answers, the form couldn't say who gets the text.
  const known = result.ok && summaries.ok && drafts.ok;
  const sent = known
    ? [
        ...(summaries.use
          ? [sentHere("summaries", summaries.use.service)]
          : []),
        ...(drafts.use ? [sentHere("drafts", drafts.use.service)] : []),
      ]
    : [];
  const now = JSON.stringify(sent);
  // Another owner was faster, or chose another company. A click must not count for that one.
  if (asking && (allowed || !known || asking !== now)) setAsking("");

  function done(isAllowed: boolean, words: string) {
    flushSync(() => {
      setAsking("");
      change(() => ({ ok: true, allowed: isAllowed }));
      setMessage(words);
    });
    if (document.activeElement === document.body) heading.current?.focus();
    reload();
  }

  return (
    <section className="ai-group" aria-labelledby="ai-private">
      <h2 id="ai-private" ref={heading} tabIndex={-1}>
        Private channels
      </h2>
      <PrivateWords result={result} />
      {allowed && (
        <>
          <p className="w-quiet w-small">
            If you turn off summaries or ticket drafts, or choose another
            service, each private channel has to turn them on again. Leaving
            private channels out turns AI help off in all of them at once.
          </p>
          <Buttons>
            <SendButton
              send={() => api.allowPrivate(false)}
              onDone={() => done(false, "You left private channels out.")}
            >
              Leave private channels out
            </SendButton>
          </Buttons>
        </>
      )}
      {known && !allowed && !asking && (
        <Buttons>
          <Button
            ref={opener}
            onClick={() => {
              setMessage("");
              setAsking(now);
            }}
          >
            Allow private channels
          </Button>
        </Buttons>
      )}
      {known && !allowed && asking && (
        <Card soft>
          <AllowForm
            sent={sent}
            send={() => api.allowPrivate(true)}
            onCancel={() => {
              flushSync(() => setAsking(""));
              opener.current?.focus();
            }}
            onDone={() =>
              done(
                true,
                "You allowed AI help in private channels. A message in #general tells everyone.",
              )
            }
          />
        </Card>
      )}
      <p className="w-quiet w-small" aria-live="polite">
        {message}
      </p>
    </section>
  );
}

/** Says what allowing it means, before the button that does it. */
export function AllowForm(props: {
  /** One sentence for each kind of help that is on. */
  sent: string[];
  send: () => ReturnType<AI["allowPrivate"]>;
  onCancel: () => void;
  onDone: () => void;
}) {
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus(), []); // the button that led here is gone
  return (
    <div className="ai-form">
      <h3>Allow AI help in private channels?</h3>
      <ul>
        <li>
          This sends nothing yet. In each private channel, AI help stays off
          until someone in that channel turns it on.
        </li>
        {props.sent.map((words) => (
          <li key={words}>{words}</li>
        ))}
        {props.sent.length === 0 && (
          <li>
            Summaries and ticket drafts are off now. Once you turn one on, this
            page names the service that gets the text.
          </li>
        )}
        <li>
          Everyone in such a channel sees who turned it on, and which service
          gets the text. You don't see which private channels use it, unless
          you're in them.
        </li>
        <li>Direct messages are never sent.</li>
        <li>A message in #general tells everyone that you allowed it.</li>
      </ul>
      <Buttons>
        <SendButton kind="main" send={props.send} onDone={props.onDone}>
          Allow private channels
        </SendButton>
        <Button ref={cancel} onClick={props.onCancel}>
          Keep private channels out
        </Button>
      </Buttons>
    </div>
  );
}
