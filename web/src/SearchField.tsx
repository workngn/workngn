import { useEffect, useMemo, useRef } from "react";
import { useLocation, useNavigate } from "react-router";
import { Field } from "./design";
import { limitInput } from "./excess";
import { type Owner, remembered } from "./remembered";
import { mostSigns, readSearch, type Search } from "./search";
import { hint } from "./shortcuts";
import "./search.css";

/** The field at the top of the menu. It opens the page of the search. */
export function SearchField(props: Owner & { base: string }) {
  const [search, open] = useSearch(props);
  const [form] = useFields(search);
  return (
    <search>
      <form
        ref={form}
        className="side-search"
        onSubmit={(event) => {
          event.preventDefault();
          open(readForm(event.currentTarget));
        }}
      >
        <Field
          label="Search"
          {...hint("search")}
          type="search"
          name="words"
          enterKeyHint="search"
          autoComplete="off"
          onChange={({ currentTarget }) => limitInput(currentTarget, mostSigns)}
          defaultValue={search.words}
        />
      </form>
    </search>
  );
}

/**
 * The search of the open page, and what opens another one. Going back brings it back, and so does a
 * reload. The address and the state of the page only have an ID, because the browser keeps those in
 * its history, where the next person could read them.
 */
export function useSearch({
  base,
  accountId,
  workspaceId,
}: Owner & { base: string }) {
  const { state, pathname } = useLocation();
  const navigate = useNavigate();
  const id = state?.search;
  const search = useMemo<Search>(
    () => readSearch(remembered.page({ accountId, workspaceId }, id)),
    [accountId, workspaceId, id],
  );
  const open = (next: Search) =>
    navigate(`${base}/search`, {
      replace: pathname === `${base}/search` && next.words === search.words,
      state: { search: remembered.savePage({ accountId, workspaceId }, next) },
    });
  return [search, open] as const;
}

/**
 * Shows another search in the fields of a form, for example after going back. The fields stay the
 * same ones, so the keyboard keeps its place when somebody searches.
 */
export function useFields(search: Search) {
  const form = useRef<HTMLFormElement>(null);
  const sent = useRef<Search>(undefined);
  useEffect(() => {
    // This form sent it, so its choices are there already. By now somebody may type the next day.
    const own = JSON.stringify(sent.current) === JSON.stringify(search);
    if (!own) sent.current = undefined;
    for (const [name, value] of Object.entries(search)) {
      if (own && name !== "words") continue;
      const field = form.current?.elements.namedItem(name);
      if (
        field instanceof HTMLInputElement ||
        field instanceof HTMLSelectElement
      )
        field.value = value;
    }
  }, [search]);
  return [form, sent] as const;
}

export function readForm(form: HTMLFormElement): Search {
  return readSearch(Object.fromEntries(new FormData(form)));
}
