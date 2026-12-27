import {
  type ReactNode,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  useLocation,
  useMatch,
  useNavigate,
  useNavigationType,
} from "react-router";
import { AccountMenu } from "./AccountMenu";
import { connection } from "./api/client";
import { CopyDetails } from "./CopyDetails";
import { useCloseWithBack } from "./closeWithBack";
import {
  Button,
  ChoiceField,
  Note,
  PhoneBar,
  SideList,
  Wordmark,
} from "./design";
import { loadHealth } from "./health";
import { oldSince, oldText, watchOld } from "./lastSeen";
import { namedPlace, newsOf } from "./menuFacts";
import { keepsTrying } from "./NotLoaded";
import { focusOnTitle, opensPage, skipToPage, useNewPage } from "./newPage";
import { unreachable } from "./replies";
import { SideLink } from "./SideLink";
import type { Account, Session } from "./session";
import { useHealth } from "./useHealth";
import { createVersionNotice, staleText, watchStale } from "./versionNotice";
import { exampleName, type Workspace } from "./workspaces";

// Moving between workspaces can mount a new frame without reloading the page.
const notice = createVersionNotice();

/** Lives above the routes so loading a workspace can replace the frame. */
export function usePhoneMenu() {
  const [menuOpen, setMenuOpen] = useState(false);
  const lastVisit = useRef(useLocation().key);
  const menuButton = useRef<HTMLButtonElement>(null);
  const hadFocus = useRef(false); // the button, when the frame was last taken away
  const closeMenu = useCallback(() => {
    setMenuOpen(false);
    menuButton.current?.focus();
  }, []);
  useCloseWithBack(menuOpen, closeMenu);
  return { menuOpen, setMenuOpen, closeMenu, lastVisit, menuButton, hadFocus };
}

type Props = {
  phoneMenu: ReturnType<typeof usePhoneMenu>;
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

  const warning =
    old !== undefined
      ? oldText(old)
      : health?.kind === "problem"
        ? `${health.message} Trying again…`
        : (stale || update) && !recent
          ? keepsTrying(unreachable)
          : undefined;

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
  const { menuOpen, setMenuOpen, closeMenu, lastVisit, menuButton, hadFocus } =
    props.phoneMenu;
  // The frame is made anew when the workspaces arrive. Whoever is about to press "Menu" stays on it.
  useLayoutEffect(() => {
    const button = menuButton.current;
    if (hadFocus.current) button?.focus();
    return () => {
      hadFocus.current = !!button && document.activeElement === button;
    };
  }, [menuButton, hadFocus]);
  const open = useMatch("/w/:workspaceId/*")?.params.workspaceId;
  const workspace = workspaces.find((one) => one.id === open);
  const workspaceName = workspaces.length > 1 ? workspace?.name : undefined;
  const { place, waiting, unread, unsent } = useMenuFacts(menu, workspaceName);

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
      closeMenu();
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
  }, [menuOpen, setMenuOpen, closeMenu]);
  // Choosing a place closes the menu.
  const { key: visit, pathname, state } = useLocation();
  const navigation = useNavigationType();
  const chosen = useRef(false);
  useEffect(() => {
    if (lastVisit.current === visit) return;
    lastVisit.current = visit;
    if (!menuOpen) return;
    // Opening the default workspace and channel replaces the address automatically.
    if (navigation === "REPLACE" && !chosen.current) return;
    closeMenu();
  }, [visit, menuOpen, lastVisit, navigation, closeMenu]);
  const scroll = useRef<HTMLDivElement>(null);
  const { above, below, fromMenu } = useMenuEdge(scroll, visit, menuOpen);
  // The new page starts at its title. Otherwise a screen reader says nothing about it.
  useNewPage("inside");
  // biome-ignore lint/correctness/useExhaustiveDependencies: every visit can come from a link
  useEffect(() => {
    // A project can lead on to its board at once. That second visit would take the focus away again.
    const ledOn = navigation === "REPLACE" && state?.ledOn === true;
    if (!chosen.current && !ledOn) return;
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
        fromMenu.current = !!link && menu.current?.contains(link) === true;
        chosen.current = opensPage(link, pathname) || fromMenu.current;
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
        {above}
        <div className="menu-scroll" ref={scroll}>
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
        </div>
        {below}
      </header>
      {/* biome-ignore lint/a11y/noStaticElementInteractions: Escape and the Menu button close it too */}
      {/* biome-ignore lint/a11y/useKeyWithClickEvents: see above */}
      <div className="w-phone-shade" onClick={closeMenu} />
      <main id="page" inert={menuOpen} aria-label={workspaceName}>
        <div role="status" ref={status}>
          {warning ? (
            <p className="problem">
              {warning} {/* A short break isn't worth a report. */}
              <span className="version-notice">
                <CopyDetails message={warning} after={60_000} />
              </span>
            </p>
          ) : props.late ? (
            <p className="problem">
              New messages may be late. Connecting again… If this stays, ask
              whoever runs the server to let WebSocket connections through its
              proxy.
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
function useMenuFacts(
  menu: { current: HTMLElement | null },
  workspace?: string,
) {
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
      const label = row?.textContent?.trim();
      const place = label
        ? namedPlace(label, workspace)
        : document.title.replace(/ – Workngn$/, "");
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
  }, [menu, workspace]);
  return facts;
}

/** The buttons stand outside the scrolling list, so they never cover a link. */
function useMenuEdge(
  menu: { current: HTMLElement | null },
  visit: string,
  open: boolean,
) {
  const fromMenu = useRef(false);
  const [counts, setCounts] = useState({ above: 0, below: 0 });
  const targets = useRef<{ above?: HTMLElement; below?: HTMLElement }>({});
  // Each visit gets one chance to reveal its row, including lists that arrive late.
  // biome-ignore lint/correctness/useExhaustiveDependencies: a visit or opening the phone menu starts a new search
  useLayoutEffect(() => {
    const list = menu.current;
    if (!list) return;
    let reveal = !fromMenu.current;
    fromMenu.current = false;
    let frame = 0;
    const read = () => {
      const box = list.getBoundingClientRect();
      if (!box.height) return;
      const foot = list.querySelector(".person");
      const bottom =
        foot && getComputedStyle(foot).position === "sticky"
          ? foot.getBoundingClientRect().top
          : box.bottom;
      if (reveal) {
        const current = list.querySelector('a[aria-current="page"]');
        if (current) {
          // An edge button appearing in the same visit also changes the available height.
          if (!frame)
            frame = requestAnimationFrame(() => {
              read();
              reveal = false;
            });
          const rect = current.getBoundingClientRect();
          if (rect.bottom > bottom - 32)
            list.scrollTop += rect.bottom - bottom + 32;
          else if (rect.top < box.top) list.scrollTop += rect.top - box.top;
        }
      }
      list.toggleAttribute(
        "data-more",
        list.scrollHeight - list.scrollTop - list.clientHeight > 1,
      );
      let above = 0;
      let below = 0;
      targets.current = {};
      for (const row of list.querySelectorAll<HTMLElement>(
        "a.w-row-unread, a.new-replies, a:has(.w-row-mention, .w-needs-count, .not-sent)",
      )) {
        const rect = row.getBoundingClientRect();
        if (rect.top < box.top - 0.5) {
          above++;
          targets.current.above = row;
        } else if (rect.bottom > bottom + 0.5) {
          below++;
          targets.current.below ??= row;
        }
      }
      setCounts((old) =>
        old.above === above && old.below === below ? old : { above, below },
      );
    };
    read();
    list.addEventListener("scroll", read, { passive: true });
    const size = new ResizeObserver(read);
    size.observe(list);
    const rows = new MutationObserver(read);
    rows.observe(list, {
      subtree: true,
      childList: true,
      characterData: true,
      attributeFilter: ["class", "aria-current"],
    });
    return () => {
      cancelAnimationFrame(frame);
      list.removeEventListener("scroll", read);
      size.disconnect();
      rows.disconnect();
    };
  }, [menu, visit, open]);

  function edge(side: "above" | "below") {
    if (!counts[side]) return null;
    return (
      <button
        type="button"
        className="menu-edge"
        onClick={() => {
          const link = targets.current[side];
          const list = menu.current;
          if (!link || !list) return;
          link.focus({ preventScroll: true });
          const row = link.getBoundingClientRect();
          const box = list.getBoundingClientRect();
          list.scrollTop += row.top - box.top + (row.height - box.height) / 2;
        }}
      >
        {counts[side]} new {side}
      </button>
    );
  }
  return { above: edge("above"), below: edge("below"), fromMenu };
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
