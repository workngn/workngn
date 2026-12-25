// A small live page for people.test.ts: a choice of people under the title of a side panel,
// inside a form, and a box to write in with the list of names for "@". It counts how often the panel was closed and the form was sent.
import { useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  Button,
  type Choosable,
  PeopleChoice,
  SidePanel,
  useMentionList,
} from "../index";

const team: Choosable[] = [
  { id: "1", name: "Ana Pereira" },
  { id: "2", name: "Bo Lindqvist" },
  { id: "3", name: "Chidi Adeyemi" },
  { id: "4", name: "Claude", agent: true, note: "Agent" },
  { id: "5", name: "Dana Okafor" },
];

function Try() {
  const [chosen, setChosen] = useState<Choosable[]>([]);
  const [closed, setClosed] = useState(0);
  const [sent, setSent] = useState(0);
  return (
    <SidePanel
      title="Try"
      onClose={() => setClosed((times) => times + 1)}
      top={
        <form
          onSubmit={(event) => {
            event.preventDefault();
            setSent((times) => times + 1);
          }}
        >
          <PeopleChoice
            label="Write to"
            people={team}
            chosen={chosen}
            onChange={setChosen}
            most={3}
          />
          <Button type="submit">Start</Button>
        </form>
      }
    >
      <p id="closed">{closed}</p>
      <p id="sent">{sent}</p>
      <Write onSend={() => setSent((times) => times + 1)} />
    </SidePanel>
  );
}

/** A box to write in, as in a channel: Enter sends, and "@" opens the list of names. */
function Write(props: { onSend: () => void }) {
  const box = useRef<HTMLTextAreaElement>(null);
  const [changes, setChanges] = useState(0);
  const names = useMentionList({
    field: box,
    people: [
      ...team,
      { id: "all", name: "channel", everyone: true, note: "Everyone here" },
    ],
  });
  return (
    <div className="w-people-place">
      {names.list}
      <textarea
        ref={box}
        className="w-field-input"
        aria-label="Message"
        rows={1}
        {...names.fieldProps}
        onChange={() => setChanges((times) => times + 1)}
        onKeyDown={(event) => {
          if (names.onKeyDown(event)) return;
          if (event.key === "Enter" && !event.shiftKey) {
            event.preventDefault();
            props.onSend();
          }
        }}
      />
      <p id="changes">{changes}</p>
    </div>
  );
}

const root = document.getElementById("root");
if (root) createRoot(root).render(<Try />);
