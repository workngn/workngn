import {
  type ComponentType,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { Button, ErrorState, LoadingState } from "./design";
import { loadHealth } from "./health";
import { focusOnTitle } from "./newPage";
import { UnsentContext } from "./SafetyNet";

const ahead = new Set<() => Promise<unknown>>();

// Safari can't say when it has nothing to do. A short pause has to be enough there.
const whenIdle = (run: () => void) =>
  window.requestIdleCallback
    ? window.requestIdleCallback(run)
    : window.setTimeout(run, 200);
const stopWaiting = (id: number) =>
  window.cancelIdleCallback
    ? window.cancelIdleCallback(id)
    : window.clearTimeout(id);

const calm = 3000; // milliseconds without an answer from the server

/** Runs once the page on the screen has what it asked for. Before that, everything else only slows it down. */
function whenCalm(run: () => void) {
  let timer = window.setTimeout(done, calm);
  const watch = new PerformanceObserver(() => {
    window.clearTimeout(timer);
    timer = window.setTimeout(done, calm);
  });
  watch.observe({ type: "resource" });
  function done() {
    watch.disconnect();
    run();
  }
  return () => {
    watch.disconnect();
    window.clearTimeout(timer);
  };
}

// Give the visible page priority, and ask for only one more page each idle turn.
export function useIdlePages() {
  useEffect(() => {
    let stopped = false;
    let id = 0;
    function next() {
      const connection = (
        navigator as Navigator & { connection?: { saveData: boolean } }
      ).connection;
      if (stopped || connection?.saveData || !navigator.onLine) return;
      id = whenIdle(() => {
        const load = ahead.values().next().value;
        if (!load || connection?.saveData || !navigator.onLine) return;
        load().then(next, () => {});
      });
    }
    const stopCalm = whenCalm(next);
    return () => {
      stopped = true;
      stopCalm();
      stopWaiting(id);
    };
  }, []);
}

// Share the idle request with a visit. A failed import must not stay cached.
export function loadPage<P extends object>(
  load: () => Promise<ComponentType<P>>,
  whole = false,
) {
  let pending: Promise<ComponentType<P>> | undefined;
  let ready: ComponentType<P> | undefined;
  function read() {
    ahead.delete(read);
    pending ??= load()
      .then((page) => {
        ready = page;
        return page;
      })
      .catch((error) => {
        pending = undefined;
        throw error;
      });
    return pending;
  }
  ahead.add(read);
  return (props: P) => (
    <Page read={read} initial={ready} props={props} whole={whole} />
  );
}

function Page<P extends object>({
  read,
  initial,
  props,
  whole,
}: {
  read: () => Promise<ComponentType<P>>;
  initial?: ComponentType<P>;
  props: P;
  whole: boolean;
}) {
  const [Content, show] = useState(() => initial);
  const [failed, fail] = useState(false);
  const [attempt, retry] = useState(0);
  useEffect(() => {
    if (Content || failed) return;
    let here = true;
    read().then(
      (page) => {
        if (here) show(() => page);
      },
      () => {
        if (here) fail(true);
      },
    );
    return () => {
      here = false;
    };
  }, [Content, failed, read]);
  useEffect(() => {
    if (attempt && document.activeElement === document.body)
      return focusOnTitle();
  }, [attempt]);
  if (Content) return <Content {...props} />;
  const state = failed ? (
    <LoadProblem
      onTry={() => {
        fail(false);
        retry(attempt + 1);
      }}
    />
  ) : (
    <LoadingState>Loading page…</LoadingState>
  );
  return whole ? (
    <main className="notice">
      <title>Workngn</title>
      {state}
    </main>
  ) : (
    state
  );
}

function LoadProblem({ onTry }: { onTry: () => void }) {
  const unsent = useContext(UnsentContext);
  const [online, setOnline] = useState(false);
  const here = useRef(false);
  useEffect(() => {
    here.current = true;
    loadHealth(window.location.origin).then((answer) =>
      setOnline(answer.kind === "ok" && navigator.onLine),
    );
    return () => {
      here.current = false;
    };
  }, []);
  const safe = unsent.canReload ?? unsent.isEmpty;
  const [blocked, setBlocked] = useState(false);
  async function reload() {
    const answer = await loadHealth(window.location.origin);
    if (!here.current) return; // The menu still works while the server answers.
    if (answer.kind !== "ok" || !navigator.onLine) setOnline(false);
    else if (!safe()) setBlocked(true);
    else window.location.reload();
  }
  return (
    <ErrorState
      level={2}
      title="This page couldn't load"
      action={
        <>
          <Button onClick={onTry}>Try again</Button>
          {online && <Button onClick={reload}>Reload</Button>}
        </>
      }
    >
      {!online
        ? "Check your connection and try again."
        : blocked
          ? "Save or send what you typed before reloading."
          : "Workngn may have been updated. Reload to get the latest page."}
    </ErrorState>
  );
}
