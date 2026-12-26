import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { type ChangedFile, nextUnread, openAtFirst } from "./changes";
import { focusOn } from "./focus";
import { type Owner, remembered } from "./remembered";

function changed(set: Set<number>, number: number, on: boolean) {
  const next = new Set(set);
  if (on) next.add(number);
  else next.delete(number);
  return next;
}

function nameOf(file: HTMLElement) {
  return file.querySelector<HTMLElement>(
    ".changes-toggle, .changes-name-fixed",
  );
}

export function useFileReading(
  files: ChangedFile[],
  owner: Owner | undefined,
  run: string,
) {
  const bar = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  // A short file near the end may not have room to reach the top.
  const chosen = useRef<{ number: number; scroll: number } | undefined>(
    undefined,
  );
  const [saved] = useState(() => owner && remembered.reading(owner, run));
  const place = useRef({ file: saved?.file, offset: saved?.offset ?? 0 });
  const [read, setRead] = useState(
    () =>
      new Set(
        files
          .filter((file) => saved?.read.includes(file.number))
          .map((file) => file.number),
      ),
  );
  const [open, setOpen] = useState(() =>
    saved ? new Set(saved.open) : openAtFirst(files),
  );
  const [visited, setVisited] = useState(() => new Set(saved?.visited));
  // Files can be expanded automatically, far below the reader.
  useLayoutEffect(() => {
    if (!list.current) return;
    const watch = new IntersectionObserver((entries) => {
      const seen = entries
        .filter((entry) => entry.isIntersecting)
        .map((entry) => Number(entry.target.getAttribute("data-file")));
      if (seen.length) setVisited((before) => new Set([...before, ...seen]));
    });
    const rows = list.current.querySelectorAll<HTMLElement>("[data-file]");
    for (const row of rows) {
      const number = Number(row.dataset.file);
      if (
        open.has(number) &&
        !visited.has(number) &&
        row.querySelector(".changes-toggle")
      )
        watch.observe(row);
    }
    return () => watch.disconnect();
  }, [open, visited]);

  const fileAt = useCallback(
    (number: number) =>
      list.current?.querySelector<HTMLElement>(`[data-file="${number}"]`),
    [],
  );
  const top = useCallback(
    () => bar.current?.getBoundingClientRect().bottom ?? 0,
    [],
  );

  // The file at the top, also when the reader got there by scrolling.
  const current = useCallback(() => {
    if (chosen.current?.scroll === window.scrollY)
      return fileAt(chosen.current.number);
    const edge = top();
    if (!list.current || list.current.getBoundingClientRect().top > edge + 1)
      return;
    const rows = list.current.children;
    let lo = 0;
    let hi = rows.length - 1;
    while (lo < hi) {
      const mid = Math.floor((lo + hi) / 2);
      if ((rows[mid]?.getBoundingClientRect().bottom ?? 0) > edge) hi = mid;
      else lo = mid + 1;
    }
    return rows[lo]?.firstElementChild as HTMLElement | undefined;
  }, [top, fileAt]);

  useLayoutEffect(() => {
    const line = bar.current;
    if (!line) return;
    const measure = () =>
      line.parentElement?.style.setProperty(
        "--progress-height",
        `${line.offsetHeight}px`,
      );
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(line);
    const file = saved?.file !== undefined && fileAt(saved.file);
    if (file && !window.location.hash) {
      // Wrapped lines can be much taller than the estimate. Keep this place
      // inside the loading file until its own lines arrive.
      file.style.setProperty("--saved-offset", `${saved.offset}px`);
      focusOn(nameOf(file));
      window.scrollBy(
        0,
        file.getBoundingClientRect().top + saved.offset - line.offsetHeight,
      );
    }
    return () => watch.disconnect();
  }, [saved, fileAt]);

  useLayoutEffect(() => {
    if (!owner || !list.current) return;
    function save(event?: Event) {
      if (!owner) return;
      if (chosen.current?.scroll !== window.scrollY) chosen.current = undefined;
      const file = current();
      // Going up to the ticket link mustn't erase the last place in the files.
      if (!file && event) return;
      if (file) {
        place.current = {
          file: Number(file.dataset.file),
          offset: Math.round(top() - file.getBoundingClientRect().top),
        };
      }
      remembered.saveReading(owner, run, {
        read: [...read],
        open: [...open],
        visited: [...visited],
        ...place.current,
      });
    }
    save();
    window.addEventListener("scroll", save);
    return () => window.removeEventListener("scroll", save);
  }, [owner, run, read, open, visited, top, current]);

  function show(number: number) {
    flushSync(() => setOpen(changed(open, number, true)));
    const file = fileAt(number);
    if (!file) return;
    focusOn(nameOf(file));
    file.scrollIntoView();
    chosen.current = { number, scroll: window.scrollY };
  }

  function next() {
    const number = nextUnread(files, read, Number(current()?.dataset.file));
    if (number !== undefined) return show(number);
    const decision = document.getElementById("decide");
    focusOn(decision ?? document.querySelector<HTMLElement>("main h1"));
    if (decision) decision.scrollIntoView();
    else window.scrollTo(0, 0);
  }

  function toggle(number: number, mark: boolean) {
    const file = fileAt(number);
    const wasSticky = file && file.getBoundingClientRect().top < top();
    flushSync(() => {
      if (mark) setRead(changed(read, number, !read.has(number)));
      setOpen(
        changed(open, number, mark ? read.has(number) : !open.has(number)),
      );
    });
    if (wasSticky) file.scrollIntoView();
    chosen.current = { number, scroll: window.scrollY };
  }

  return { bar, list, read, open, visited, show, next, toggle, setOpen };
}
