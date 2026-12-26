import {
  type ReactNode,
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useLocation, useMatch, useNavigate } from "react-router";
import { AccountMenu } from "./AccountMenu";
import { connection } from "./api/client";
import {
  Button,
  ChoiceField,
  Note,
  PhoneBar,
  SideList,
  Wordmark,
} from "./design";
import { exampleName } from "./ExamplePage";
import { loadHealth } from "./health";
import { oldSince, oldText, watchOld } from "./lastSeen";
import { newsOf } from "./menuFacts";
import { keepsTrying } from "./NotLoaded";
import { focusOnTitle, opensPage, skipToPage, useNewPage } from "./newPage";
import { unreachable } from "./replies";
import { SideLink } from "./SideLink";
import type { Account, Session } from "./session";
import { useHealth } from "./useHealth";
import { createVersionNotice, staleText, watchStale } from "./versionNotice";
import type { Workspace } from "./workspaces";

// Moving between workspaces can mount a new frame without reloading the page.
const notice = createVersionNotice();

type Props = {
  account: Account;
  session: Session;
  workspaces: Workspace[];
  onSignedOut: () => void; // the person chose to
  onSignOutRefused: () => void; // they chose to, but someone else is signed in, or nobody
  links?: ReactNode; // what the open workspace adds to the sidebar
  late: boolean; // live updates have been away for a while
  children: ReactNode;
};

/** The dark side list, with the current page next to it. */
export function Frame(props: Props) {
  const { account, session, workspaces } = props;
  const [problem, setProblem] = useState("");
  const [signingOut, setSigningOut] = useState(false);
  const health = useHealth();
  const [recent, setRecent] = useState(false);
  useEffect(() => {
    setRecent(health?.kind === "ok" && navigator.onLine);
    const lost = () => setRecent(false);
    connection.addEventListener("lost", lost);
    window.addEventListener("offline", lost);
    // Health normally answers every three seconds. Don't rely on it through a stalled request.
    const timer = window.setTimeout(lost, 5000);
    return () => {
      connection.removeEventListener("lost", lost);
      window.removeEventListener("offline", lost);
      window.clearTimeout(timer);
    };
  }, [health]);

  // The connection can drop while the button is already on screen.
  async function reload() {
    const answer = await loadHealth(window.location.origin);
    if (answer.kind === "ok" && navigator.onLine) window.location.reload();
    else setRecent(false);
  }

  const old = useSyncExternalStore(watchOld, oldSince, oldSince);
  const stale = useSyncExternalStore(watchStale, staleText, staleText);
  const [update, setUpdate] = useState<string>();
  useEffect(() => {
    if (health) setUpdate(notice.check(health, !!stale));
  }, [health, stale]);

  // The channel heading and fixed panels need the height even after the page scrolls.
  const status = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const strip = status.current;
    const main = strip?.parentElement;
    if (!strip || !main) return;
    const size = new ResizeObserver(([entry]) => {
      if (entry)
        main.style.setProperty(
          "--notice-height",
          `${entry.contentRect.height}px`,
        );
    });
    size.observe(strip);
    return () => size.disconnect();
  }, []);

  async function signOut() {
    if (signingOut) return;
    setSigningOut(true);
    setProblem("");
    const result = await session.signOut(account.id, props.onSignOutRefused);
    if (result.ok) props.onSignedOut();
    else {
      setSigningOut(false);
      setProblem(
        result.message === unreachable
          ? "No reply from the server. You may still be signed in. Reload the page. If you're still signed in, sign out again."
          : result.message,
      );
    }
  }

  // On a narrow screen the menu is closed, and opens over the page.
  const menuId = useId();
  const menu = useRef<HTMLElement>(null);
  const menuButton = useRef<HTMLButtonElement>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const { place, waiting, unread, unsent } = useMenuFacts(menu);
  const open = useMatch("/w/:workspaceId/*")?.params.workspaceId;
  const workspace = workspaces.find((one) => one.id === open);

  function closeMenu() {
    setMenuOpen(false);
    menuButton.current?.focus();
  }
  useEffect(() => {
    if (!menuOpen) return;
    menu.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing) return;
      // A window above the menu closes first.
      if (event.target instanceof Element && event.target.closest("dialog"))
        return;
      // So does what the person's name opened.
      if (menu.current?.querySelector('.account[aria-expanded="true"]')) return;
      // Only the menu closes, not a thread or a question behind it.
      event.preventDefault();
      setMenuOpen(false);
      menuButton.current?.focus();
    };
    // On a wide screen the menu stands at the side, and nothing is open.
    const narrow = window.matchMedia(narrowScreen);
    const onWidth = () => narrow.matches || setMenuOpen(false);
    window.addEventListener("keydown", onKey, true);
    narrow.addEventListener("change", onWidth);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      narrow.removeEventListener("change", onWidth);
    };
  }, [menuOpen]);
  // Choosing a place closes the menu.
  const { key: visit, pathname } = useLocation();
  const lastVisit = useRef(visit);
  useEffect(() => {
    if (lastVisit.current === visit) return;
    lastVisit.current = visit;
    if (!menuOpen) return;
    setMenuOpen(false);
    menuButton.current?.focus();
  }, [visit, menuOpen]);
  useMenuEdge(menu, visit);
  // The new page starts at its title. Otherwise a screen reader says nothing about it.
  useNewPage("inside");
  const chosen = useRef(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: every visit can come from a link
  useEffect(() => {
    if (!chosen.current) return;
    chosen.current = false;
    return focusOnTitle();
  }, [visit]);

  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: it only notes that a link was used
    // biome-ignore lint/a11y/useKeyWithClickEvents: Enter on a link sends a click too
    <div
      className="frame w-phone-frame"
      onClick={(event) => {
        // A link that opens elsewhere, such as in a new tab, isn't prevented.
        if (!event.defaultPrevented || !(event.target instanceof Element))
          return;
        const link = event.target.closest("a");
        chosen.current =
          opensPage(link, pathname) || menu.current?.contains(link) === true;
      }}
    >
      {/* biome-ignore lint/a11y/useValidAnchor: it goes to a place on this page, as the rule wants */}
      <a
        className="skip-link w-button"
        href="#page"
        onClick={(event) => {
          event.preventDefault(); // the address stays as it is
          skipToPage();
        }}
      >
        Skip to the page
      </a>
      <PhoneBar
        phoneOnly
        place={place || workspace?.name || "Workngn"}
        waiting={waiting}
        unread={unread}
        unsent={unsent}
        open={menuOpen}
        menuId={menuId}
        onMenu={() => (menuOpen ? closeMenu() : setMenuOpen(true))}
        buttonRef={menuButton}
      />
      <header
        className={
          menuOpen
            ? "sidebar w-phone-menu w-phone-menu-open"
            : "sidebar w-phone-menu"
        }
        id={menuId}
        ref={menu}
        tabIndex={-1}
      >
        <p className="wordmark">
          <Wordmark />
        </p>
        {workspaces.length > 0 && <Switcher workspaces={workspaces} />}
        {/* Inside a workspace, "All workspaces" above leads there. A line here would empty the menu. */}
        {!workspace && (
          <SideList name="Main">
            <SideLink to="/" end>
              Home
            </SideLink>
          </SideList>
        )}
        {props.links}
        <AccountMenu
          account={account}
          onSignOut={signOut}
          signingOut={signingOut}
          own={
            // Only the person who made the workspace has one. The menu itself has no room for a line.
            workspace?.example && (
              <SideList name="Example">
                <SideLink to={`/w/${workspace.id}/example`}>
                  {exampleName}
                </SideLink>
              </SideList>
            )
          }
        >
          {problem && <Note kind="problem">{problem}</Note>}
        </AccountMenu>
      </header>
      {/* biome-ignore lint/a11y/noStaticElementInteractions: Escape and the Menu button close it too */}
      {/* biome-ignore lint/a11y/useKeyWithClickEvents: see above */}
      <div className="w-phone-shade" onClick={closeMenu} />
      <main id="page" inert={menuOpen}>
        <div role="status" ref={status}>
          {old !== undefined ? (
            <p className="problem">{oldText(old)}</p>
          ) : health?.kind === "problem" ? (
            <p className="problem">{health.message} Trying again…</p>
          ) : (stale || update) && !recent ? (
            <p className="problem">{keepsTrying(unreachable)}</p>
          ) : props.late ? (
            <p className="problem">
              New messages may be late. Connecting again…
            </p>
          ) : null}
          {/* Without a connection, a reload would only show the browser's own error. */}
          {(stale || update) &&
            !props.late &&
            recent &&
            health?.kind === "ok" && (
              <div className="version-notice">
                <span key={update}>
                  {update && "Workngn was updated. "}
                  {stale &&
                    `${stale} Reload the page to see the latest changes.`}
                </span>
                <Button kind="quiet" onClick={reload}>
                  Reload page
                </Button>
                {update && !stale && (
                  <Button
                    kind="quiet"
                    onClick={() => {
                      notice.dismiss(update);
                      setUpdate(undefined);
                    }}
                  >
                    Dismiss
                  </Button>
                )}
              </div>
            )}
        </div>
        {props.children}
      </main>
    </div>
  );
}

const narrowScreen = "(max-width: 48rem)"; // as in design/parts.css

/**
 * What the slim bar says about the menu: the name of the open place, how much waits for the person,
 * whether something is new, and whether a message wasn't sent. It reads them from the menu itself, so each team's rows count
 * without telling the frame.
 */
function useMenuFacts(menu: { current: HTMLElement | null }) {
  const [facts, setFacts] = useState({
    place: "",
    waiting: 0,
    unread: false,
    unsent: false,
  });
  useEffect(() => {
    const list = menu.current;
    if (!list) return;
    const read = () => {
      const row = list.querySelector('a[aria-current="page"]')?.cloneNode(true);
      if (row instanceof Element) {
        for (const extra of row.querySelectorAll(
          ".w-row-end, .w-hidden-text, .w-sign",
        ))
          extra.remove();
      }
      // Search, for example, has no line in the menu. Then the page's own title names it.
      const place =
        row?.textContent?.trim() || document.title.replace(/ – Workngn$/, "");
      const { waiting, unread } = newsOf(
        [...list.querySelectorAll(".w-row")].map((line) => ({
          unread: line.classList.contains("w-row-unread"),
          waiting: Number.parseInt(
            line.querySelector(".w-needs-count")?.textContent ?? "0",
            10,
          ),
        })),
      );
      const unsent = list.querySelector(".not-sent") !== null;
      setFacts((old) =>
        old.place === place &&
        old.waiting === waiting &&
        old.unread === unread &&
        old.unsent === unsent
          ? old
          : { place, waiting, unread, unsent },
      );
    };
    read();
    const watch = new MutationObserver(read);
    watch.observe(list, {
      subtree: true,
      childList: true,
      characterData: true,
      attributeFilter: ["aria-current", "class"],
    });
    watch.observe(document.head, {
      subtree: true,
      childList: true,
      characterData: true,
    });
    return () => watch.disconnect();
  }, [menu]);
  return facts;
}

/**
 * The menu's foot stays in view while the list above it scrolls. This marks the menu while
 * there is more below, so that a soft edge can say so, and brings the open place into view
 * when it lies under the foot or above the top.
 */
function useMenuEdge(menu: { current: HTMLElement | null }, visit: string) {
  useEffect(() => {
    const list = menu.current;
    if (!list) return;
    const read = () =>
      list.toggleAttribute(
        "data-more",
        list.scrollHeight - list.scrollTop - list.clientHeight > 1,
      );
    read();
    list.addEventListener("scroll", read, { passive: true });
    const size = new ResizeObserver(read);
    size.observe(list);
    const rows = new MutationObserver(read);
    rows.observe(list, { subtree: true, childList: true });
    return () => {
      list.removeEventListener("scroll", read);
      size.disconnect();
      rows.disconnect();
    };
  }, [menu]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: every visit can change the open place
  useEffect(() => {
    const list = menu.current;
    const row = list?.querySelector('a[aria-current="page"]');
    if (!list || !row || list.scrollHeight <= list.clientHeight) return;
    const foot = list.querySelector(".person");
    const stays = foot && getComputedStyle(foot).position === "sticky";
    const top = list.getBoundingClientRect().top;
    const bottom = stays
      ? foot.getBoundingClientRect().top
      : list.getBoundingClientRect().bottom;
    const { top: rowTop, bottom: rowBottom } = row.getBoundingClientRect();
    const edge = 32; // the soft edge above the foot, see styles.css
    if (rowBottom > bottom - edge) list.scrollTop += rowBottom - bottom + edge;
    else if (rowTop < top) list.scrollTop -= top - rowTop + 8;
  }, [menu, visit]);
}

const all = "all"; // no workspace has this ID

/** Moves between workspaces, and to the page with all of them, where people create another one. */
function Switcher({ workspaces }: { workspaces: Workspace[] }) {
  const navigate = useNavigate();
  const open = useMatch("/w/:workspaceId/*")?.params.workspaceId;
  const known = workspaces.some((workspace) => workspace.id === open);
  const home = useMatch("/") !== null;
  const value = known ? open : home ? all : "";
  return (
    <ChoiceField
      label="Workspace"
      value={value}
      onChange={({ target }) =>
        navigate(target.value === all ? "/" : `/w/${target.value}`)
      }
    >
      {!value && (
        <option value="" disabled>
          Choose one
        </option>
      )}
      {workspaces.map((workspace) => (
        <option key={workspace.id} value={workspace.id}>
          {workspace.name}
        </option>
      ))}
      <option value={all}>All workspaces</option>
    </ChoiceField>
  );
}
