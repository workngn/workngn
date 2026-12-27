import {
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useSyncExternalStore,
} from "react";
import { createPortal, flushSync } from "react-dom";
import { useCloseWithBack } from "./closeWithBack";
import { Button } from "./design";
import { insideApp } from "./desktopApp";
import { useJump } from "./QuickSwitcher";
import {
  type Action,
  capsOf,
  groups,
  hint,
  isSingle,
  matchKey,
  nextUnread,
  onMac,
  shortcuts,
  singleKeys,
} from "./shortcuts";
import { useOpenOverPage, visitNow } from "./useOpenOverPage";
import "./shortcuts.css";

/** The row of the menu with the next conversation that has something new. */
function unreadLink(step: number) {
  const links = Array.from(
    document.querySelectorAll<HTMLAnchorElement>(
      '.sidebar a.w-row[href*="/c/"]',
    ),
  );
  const rows = links.map((link) => ({
    href: link.pathname,
    unread:
      link.matches(".w-row-unread, .new-replies") ||
      !!link.querySelector(".w-row-mention"),
  }));
  const current = links.findLast(
    (link) => link.getAttribute("aria-current") === "page",
  );
  const open = rows.some((row) => row.href === location.pathname)
    ? location.pathname
    : (current?.pathname ?? "");
  return nextUnread(rows, open, step);
}

/** Does what the control with this shortcut does. False if this page has none, or not now. */
function press(id: Action) {
  const target = document.querySelector<HTMLElement>(`[data-shortcut="${id}"]`);
  if (
    !target ||
    target.closest('[inert], [hidden], :disabled, [aria-disabled="true"]')
  )
    return false;
  if (id === "search") {
    // On a narrow screen the field is in the menu, which is closed.
    const menu = document.querySelector<HTMLButtonElement>(
      '.w-phone-bar button[aria-expanded="false"]',
    );
    if (menu?.getClientRects().length) flushSync(() => menu.click());
  } else if (!target.closest(".sidebar") && isCovered(target)) return false;
  // Its button goes away after that, so the keyboard stays where it is.
  if (id !== "take") target.focus();
  if (!target.matches("input, select")) target.click();
  return true;
}

/** On a narrow screen a panel covers the page, and nobody would see what happens below it. */
function isCovered(target: HTMLElement) {
  const panel = document.querySelector(".w-panel");
  if (!panel || panel.contains(target)) return false;
  return (
    getComputedStyle(target).visibility !== "visible" ||
    getComputedStyle(panel).position === "fixed"
  );
}

const fields =
  'input, textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"], [role="combobox"]';
const lists =
  'dialog[open], [role="dialog"], [role="alertdialog"], [role="listbox"], [role="menu"], .w-tag-menu[open], .w-move-list, .reaction-picker, .message-actions-open';

/** What the keyboard is busy with when a key goes down, before anything answers it. */
function lookAround(target: Element) {
  const box = target.closest<HTMLTextAreaElement>(".channel .write textarea");
  const written = [
    ...document.querySelectorAll<HTMLTextAreaElement>("main textarea"),
  ].some((one) => one.value);
  return {
    writing: !!target.closest(fields),
    // A question that waits elsewhere, such as an agent's, leaves the keys alone.
    busy: !!target.closest(".w-question") || !!document.querySelector(lists),
    mayRead:
      (!target.closest(fields) || !!box) &&
      !written &&
      !document.querySelector(
        ".w-question, .w-panel, .w-phone-menu-open, .write .w-waiting",
      ),
  };
}

/**
 * The keys that work on every page, and the window that shows them. It is there even while the
 * account's menu is closed, and draws its button there once it's open.
 */
export function ShortcutWindow({ menuOpen }: { menuOpen: boolean }) {
  const enabled = useSyncExternalStore(
    singleKeys.subscribe,
    singleKeys.on,
    singleKeys.on,
  );
  const [open, setOpen] = useOpenOverPage();
  useCloseWithBack(open, () => setOpen(false));
  const jump = useJump();
  const go = useRef(jump);
  useEffect(() => {
    go.current = jump;
  });

  useEffect(() => {
    let until = 0; // how long the second of two keys may take
    let visit: unknown; // where the first one was pressed. Going on to another page forgets it
    let around: ReturnType<typeof lookAround> | undefined;
    function forget() {
      until = 0;
    }
    // Before anything closes on this key. Otherwise Escape would close a list, and then find
    // nothing open and mark the conversation as read too.
    function before(event: KeyboardEvent) {
      around =
        event.target instanceof Element ? lookAround(event.target) : undefined;
    }
    function onKey(event: KeyboardEvent) {
      if (!around || event.key === "Shift") return;
      const second = performance.now() < until && visitNow() === visit;
      forget();
      const { writing, busy, mayRead } = around;
      const id = matchKey(
        event,
        second,
        enabled,
        writing && !(event.key === "Escape" && mayRead),
      );
      if (!id || busy || (menuOpen && id !== "help")) return;
      if (id === "prefix") {
        until = performance.now() + 1200;
        visit = visitNow();
      } else if (id === "help") setOpen(true);
      else if (id === "read") {
        // The open conversation listens. It cancels this if there was something to read.
        const asked = new Event("mark-conversation-read", { cancelable: true });
        if (!mayRead || window.dispatchEvent(asked)) return;
      } else if (id === "next" || id === "previous") {
        const to = unreadLink(id === "next" ? 1 : -1);
        if (!to) return;
        go.current(to);
      } else if (!press(id)) return;
      event.preventDefault();
    }
    window.addEventListener("keydown", before, true);
    window.addEventListener("keydown", onKey);
    window.addEventListener("blur", forget);
    // Not when the focus moves: a page that arrives gives it to its heading.
    window.addEventListener("pointerdown", forget, true);
    return () => {
      window.removeEventListener("keydown", before, true);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("blur", forget);
      window.removeEventListener("pointerdown", forget, true);
    };
  }, [enabled, menuOpen, setOpen]);

  return (
    <>
      {menuOpen && (
        <Button
          {...hint("help", "Keyboard shortcuts")}
          className="shortcuts-opener"
          aria-haspopup="dialog"
          onClick={() => setOpen(true)}
        >
          Keyboard shortcuts
        </Button>
      )}
      {open &&
        createPortal(
          <List enabled={enabled} onClose={() => setOpen(false)} />,
          document.body,
        )}
    </>
  );
}

function List(props: { enabled: boolean; onClose: () => void }) {
  const { enabled, onClose } = props;
  const agent = navigator.userAgent;
  const showOptionTab =
    agent.includes("Macintosh") &&
    (insideApp() || /Version\/\d+.* Safari\//.test(agent));
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    const box = dialog.current;
    if (box && !box.open) box.showModal();
    title.current?.focus();
    return () => box?.close();
  }, []);
  return (
    <dialog
      ref={dialog}
      className="shortcuts"
      aria-label="Keyboard shortcuts"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onKeyDown={(event) => {
        if (event.key === "Escape") event.stopPropagation(); // a thread behind it stays open
      }}
      onMouseDown={(event) => event.target === event.currentTarget && onClose()}
    >
      <div className="shortcuts-inside">
        <div className="shortcuts-head">
          <h2 ref={title} tabIndex={-1}>
            Keyboard shortcuts
          </h2>
          <Button onClick={onClose}>Close</Button>
        </div>
        {showOptionTab && (
          <p className="w-field-hint">
            Press Option+Tab to reach links and buttons.
          </p>
        )}
        <div className="shortcuts-groups">
          {groups.map((group) => (
            <section key={group}>
              <h3>{group}</h3>
              <ul>
                {shortcuts
                  .filter((one) => one.group === group)
                  .map(({ id, what }) => (
                    <li
                      key={id}
                      className={
                        !enabled && isSingle(id) ? "shortcut-off" : undefined
                      }
                    >
                      <span>{what}</span>
                      <Caps id={id} />
                    </li>
                  ))}
              </ul>
            </section>
          ))}
        </div>
        <div className="shortcuts-switch">
          <label>
            <input
              type="checkbox"
              checked={enabled}
              aria-describedby="shortcuts-switch-hint"
              onChange={(event) => singleKeys.turn(event.target.checked)}
            />
            Use single keys on this device
          </label>
          <p className="w-field-hint" id="shortcuts-switch-hint">
            Switch them off if you speak to your computer, or press them by
            accident. Those with {onMac ? "⌘ or ⌥" : "Ctrl or Alt"} still work,
            and this window stays in your account's menu.
          </p>
        </div>
      </div>
    </dialog>
  );
}

function Caps({ id }: { id: Action }) {
  const { between, chords } = capsOf(id);
  return (
    <span className="shortcut-keys">
      <span className="w-hidden-text">
        {chords
          .map((caps) => caps.map(({ word }) => word).join(" "))
          .join(` ${between} `)}
      </span>
      {chords.map((caps, i) => (
        <Fragment key={caps.map(({ word }) => word).join()}>
          {i > 0 && between === "then" && <span aria-hidden>then</span>}
          {caps.map(({ sign }) => (
            <kbd key={sign} aria-hidden>
              {sign}
            </kbd>
          ))}
        </Fragment>
      ))}
    </span>
  );
}
