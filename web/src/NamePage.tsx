import { Card } from "./design";
import { NameForm } from "./NameForm";
import type { Account, SignInResult } from "./session";

export function NamePage(props: {
  name: string;
  send: (name: string) => Promise<SignInResult>;
  onSaved: (account: Account) => void;
}) {
  return (
    <div className="stack">
      <title>Your name – Workngn</title>
      <h1>Your name</h1>
      <Card>
        <NameForm
          title="In all your workspaces"
          startName={props.name}
          hint="Old notices like “Ana added Bo.”, inbox entries and what agents received in earlier runs keep your old name."
          button="Save name"
          savedMessage="Name saved."
          checkName={() => undefined}
          send={props.send}
          onDone={({ account }) => props.onSaved(account)}
        />
      </Card>
    </div>
  );
}
