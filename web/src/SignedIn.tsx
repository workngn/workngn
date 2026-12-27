import {
  type ComponentProps,
  type ReactNode,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useReducer,
  useState,
} from "react";
import {
  Navigate,
  Route,
  Routes,
  useLocation,
  useNavigate,
  useParams,
} from "react-router";
import { afterNaming, firstPage, startPage } from "./arrival";
import { LoadingLines } from "./design";
import { Frame, usePhoneMenu } from "./Frame";
import { focusOn } from "./focus";
import { JoinAsMyself } from "./JoinPages";
import { KeptText } from "./KeptText";
import { loadPage, useIdlePages } from "./loadPage";
import { NotLoaded } from "./NotLoaded";
import { openLeftOutboxes } from "./openOutbox";
import { Home, NotFound } from "./pages";
import { HomeSwitcher } from "./QuickSwitcher";
import { remembered } from "./remembered";
import { SafetyNet, type Unsent, UnsentContext } from "./SafetyNet";
import type { Account, Session } from "./session";
import { type Own, onLateSave, typedIn } from "./unsaved";
import { useAnswer } from "./useAnswer";
import { WorkspaceArea, WorkspaceNotFound } from "./WorkspaceArea";
import {
  createWorkspaces,
  type ListResult,
  type Workspace,
} from "./workspaces";

const PasswordPage = loadPage(() =>
  import("./PasswordPage").then((m) => m.PasswordPage),
);
const NamePage = loadPage(() => import("./NamePage").then((m) => m.NamePage));
const DeleteAccount = loadPage(() =>
  import("./DeleteAccount").then((m) => m.DeleteAccount),
);
const ConfirmEmail = loadPage(() =>
  import("./ConfirmEmail").then((m) => m.ConfirmEmail),
);

type Props = {
  account: Account;
  session: Session;
  onNameSaved: (account: Account) => void;
  unsaved: Own;
  onSessionEnded: (accountId: string) => void; // the server says so
  onSignedOut: (accountId: string, refused: boolean) => void; // the person chose to
  onChanged: (account: Account) => void;
  onDeleted: (accountId: string) => void; // the whole account
};

const isProblem = (result: ListResult) => !result.ok;

/** Everything a signed-in person sees. It keeps the list of their workspaces. */
export function SignedIn({ account, session, unsaved, ...props }: Props) {
  useIdlePages();
  const navigate = useNavigate();
  // An answer can come so late that someone else is signed in. It must not sign them out.
  const onSessionEnded = useCallback(
    () => props.onSessionEnded(account.id),
    [props.onSessionEnded, account.id],
  );
  useLayoutEffect(() => {
    const touched = new Set<HTMLInputElement | HTMLTextAreaElement>();
    const remember = ({ target }: Event) => {
      if (
        (target instanceof HTMLInputElement ||
          target instanceof HTMLTextAreaElement) &&
        target.type !== "password" &&
        !target.hasAttribute("data-settings-draft")
      )
        touched.add(target);
    };
    document.addEventListener("input", remember);
    unsaved.arrive(() => typedIn(touched, labelOf));
    // This runs just before the page disappears, so its forms still have their texts.
    return () => {
      document.removeEventListener("input", remember);
      unsaved.leave(typedIn(touched, labelOf));
    };
  }, [unsaved]);
  const [, redraw] = useReducer((n: number) => n + 1, 0);
  const unsent = useMemo<Unsent>(
    () => ({
      isEmpty: unsaved.isEmpty,
      canReload: unsaved.canReload,
      beforeBreak() {
        const keep = unsaved.beforeBreak();
        return () => {
          keep();
          redraw(); // KeptText shows it
        };
      },
    }),
    [unsaved],
  );
  function discardTyped() {
    unsaved.discardTyped();
    redraw();
    focusOn(document.querySelector("main")); // the button is gone
  }
  const api = useMemo(
    () => createWorkspaces(window.location.origin, account.id, onSessionEnded),
    [account.id, onSessionEnded],
  );
  const [result, setResult, reload] = useAnswer<ListResult>(
    api.list,
    isProblem,
  );
  useEffect(() => onLateSave(reload), [reload]); // it may be a new workspace
  const list = result?.ok ? result.workspaces : undefined;
  // Someone who left a workspace, or was removed, keeps nothing of it here.
  useEffect(() => {
    if (!list) return;
    const open = new Set(list.map(({ id }) => id));
    unsaved.storeOnly(
      open,
      new Set(list.filter((one) => one.role === "owner").map((one) => one.id)),
    );
    remembered.forget(
      ({ accountId, workspaceId }) =>
        accountId === account.id && !open.has(workspaceId),
    );
    openLeftOutboxes(unsaved, list, account.id, onSessionEnded);
  }, [list, account.id, unsaved, onSessionEnded]);

  // Decided once, with the first list. Later, Home is always Home, also with the back button.
  const location = useLocation();
  const [start, setStart] = useState<{ from: string; to?: string }>();
  if (list && !start) {
    const to = startPage(location, list);
    setStart({ from: location.key, ...(to && { to }) });
  }

  /** Puts a new or renamed workspace in the list. */
  function save(workspace: Workspace) {
    setResult((old) => {
      const others = old?.ok ? old.workspaces : [];
      const workspaces = others
        .filter((other) => other.id !== workspace.id)
        .concat(workspace)
        .sort((a, b) => a.name.localeCompare(b.name));
      return { ok: true, workspaces };
    });
    // The answer may be late, and someone else renamed it in the meantime.
    reload();
  }

  function saveAndOpen(workspace: Workspace, page: string) {
    save(workspace);
    navigate(page);
  }

  const phoneMenu = usePhoneMenu();
  const frame = (links: ReactNode, page: ReactNode, late = false) => (
    <UnsentContext value={unsent}>
      <Frame
        phoneMenu={phoneMenu}
        account={account}
        session={session}
        workspaces={list ?? []}
        onSignedOut={() => props.onSignedOut(account.id, false)}
        onSignOutRefused={() => props.onSignedOut(account.id, true)}
        links={
          <SafetyNet name="the menu" size="line" place={location.key}>
            {links ?? <HomeSwitcher workspaces={list ?? []} />}
          </SafetyNet>
        }
        late={late}
      >
        <KeptText texts={unsaved.typed()} onDiscard={discardTyped} />
        <SafetyNet name="a page" place={location.key}>
          {page}
        </SafetyNet>
      </Frame>
    </UnsentContext>
  );
  if (!list)
    return frame(
      result ? null : <LoadingLines />,
      <>
        <title>Workngn</title>
        <NotLoaded
          loading="Loading…"
          title="Your workspaces can't be shown"
          problem={result?.ok === false ? result : undefined}
          onTry={reload}
        />
      </>,
    );
  if (start?.to && start.from === location.key)
    return frame(null, <Navigate to={start.to} replace />);
  return (
    <Routes>
      <Route path="/sign-in" element={<Navigate to="/" replace />} />
      <Route path="/sign-up" element={<Navigate to="/" replace />} />
      <Route
        index
        element={frame(
          null,
          <Home
            account={account}
            workspaces={list}
            api={api}
            onCreated={(made) =>
              saveAndOpen(made, afterNaming(made, window.location.hostname))
            }
            onRestored={(back) => saveAndOpen(back, `/w/${back.id}`)}
          />,
        )}
      />
      <Route
        path="/w/:workspaceId/*"
        element={
          <OpenWorkspace
            accountId={account.id}
            accountName={account.name}
            hasPassword={account.email !== ""}
            unsaved={unsaved}
            workspaces={list}
            api={api}
            onSaved={save}
            onSessionEnded={onSessionEnded}
            onStale={reload}
            frame={frame}
          />
        }
      />
      <Route
        path="/account/name"
        element={frame(
          null,
          <NamePage
            name={account.name}
            send={(name) =>
              session.changeName(account.id, onSessionEnded, name)
            }
            onSaved={props.onNameSaved}
          />,
        )}
      />
      <Route
        path="/join"
        element={frame(
          null,
          <JoinAsMyself
            account={account}
            onSessionEnded={onSessionEnded}
            onJoined={(joined) => saveAndOpen(joined, firstPage(joined))}
          />,
        )}
      />
      <Route
        path="/password"
        element={frame(
          null,
          <PasswordPage
            account={account}
            session={session}
            onChanged={props.onChanged}
            onSessionEnded={onSessionEnded}
          />,
        )}
      />
      <Route
        path="/confirm-email"
        element={frame(
          null,
          <ConfirmEmail
            account={account}
            session={session}
            onChanged={props.onChanged}
            onSessionEnded={onSessionEnded}
          />,
        )}
      />
      <Route
        path="/account/delete"
        element={frame(
          null,
          <DeleteAccount
            account={account}
            session={session}
            onDeleted={() => props.onDeleted(account.id)}
            onSessionEnded={onSessionEnded}
          />,
        )}
      />
      <Route path="*" element={frame(null, <NotFound />)} />
    </Routes>
  );
}

const labelOf = (field: HTMLInputElement | HTMLTextAreaElement) =>
  field.getAttribute("aria-label") ?? field.labels?.[0]?.textContent ?? "Text";

type OpenProps = Omit<
  ComponentProps<typeof WorkspaceArea>,
  "workspace" | "others"
> & {
  workspaces: Workspace[];
};

/** Finds the workspace in the address. */
function OpenWorkspace({ workspaces, ...rest }: OpenProps) {
  const { workspaceId } = useParams();
  const workspace = workspaces.find((one) => one.id === workspaceId);
  const [last, setLast] = useState(workspace);
  if (workspace && workspace !== last) setLast(workspace);
  if (!workspace)
    return rest.frame(
      null,
      <WorkspaceNotFound
        was={last?.id === workspaceId ? last?.name : undefined}
      />,
    );
  return (
    <WorkspaceArea
      key={workspace.id}
      workspace={workspace}
      others={workspaces.filter((one) => one !== workspace)}
      {...rest}
    />
  );
}
