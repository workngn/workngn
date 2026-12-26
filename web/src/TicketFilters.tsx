import {
  type ReactNode,
  type RefObject,
  useMemo,
  useRef,
  useState,
} from "react";
import { useLocation, useNavigate } from "react-router";
import {
  Button,
  ChoiceField,
  Disclosure,
  foundWords,
  TagChoice,
} from "./design";
import type { TicketLabel } from "./labels";
import {
  assigneesOf,
  type Filter,
  isFiltered,
  nobody,
  noFilter,
  readFilter,
  sortWords,
  writeFilter,
} from "./ticketFilter";
import type { Priority, Status, Ticket } from "./tickets";
import { priorityWords, statusWords } from "./ticketWords";
import { useNarrow } from "./useNarrow";
import "./labels.css";

export const ticketsAtOnce = 50;

/** The filter in the address of the page, so that people can share what they see. */
export function useFilter(labels: TicketLabel[] | undefined) {
  const { search, state, key } = useLocation();
  const navigate = useNavigate();
  const filter = useMemo(() => {
    const read = readFilter(new URLSearchParams(search));
    // A label that somebody deleted would hide every ticket, and nothing on the page would say why.
    const there = (id: string) => labels?.some((one) => one.id === id) ?? true;
    return { ...read, labels: read.labels.filter(there) };
  }, [search, labels]);
  // The address changes a moment later. Until then, a box that was just ticked would jump back.
  const [chosen, setChosen] = useState<{ before: string; filter: Filter }>();
  function change(next: Filter) {
    setChosen({ before: key, filter: next });
    const address = writeFilter(new URLSearchParams(search), next);
    // Filtering is no step to go back to. An open ticket stays as it is, see useOpenCard.
    navigate(
      { search: address.toString() },
      {
        replace: true,
        state: {
          opened: state?.opened ?? key,
          ticketList: state?.ticketList,
          direction: state?.direction,
        },
      },
    );
  }
  return [chosen?.before === key ? chosen.filter : filter, change] as const;
}

type Props = {
  filter: Filter;
  onChange: (filter: Filter) => void;
  tickets: Ticket[];
  shown: number; // how many of the tickets fit the filter
  labels: TicketLabel[] | undefined;
  /** For the list. The board has a column for each status, and its own order. */
  withStatus?: boolean;
};

/**
 * Which tickets to show. It works at once, because the page has all of them. On a phone the fields
 * wait behind one button. What is set shows in any case, so nobody wonders where the tickets went.
 */
export function TicketFilters(props: Props) {
  const { filter, onChange, tickets, shown, labels = [], withStatus } = props;
  const first = useRef<HTMLSelectElement>(null);
  const people = assigneesOf(tickets);
  const { assignee } = filter;
  const isUnknown =
    assignee && assignee !== nobody && !people.some((p) => p.id === assignee);
  const { status, priority } = filter;
  const set = [status, assignee, priority, ...filter.labels].filter(Boolean);
  const fields = (
    <>
      {withStatus && (
        <ChoiceField
          ref={first}
          label="Status"
          value={filter.status}
          onChange={(event) =>
            onChange({ ...filter, status: event.target.value as Status })
          }
        >
          <option value="">Any</option>
          {options(statusWords)}
        </ChoiceField>
      )}
      <ChoiceField
        ref={withStatus ? undefined : first}
        label="Assignee"
        value={assignee}
        onChange={(event) =>
          onChange({ ...filter, assignee: event.target.value })
        }
      >
        <option value="">Any</option>
        <option value={nobody}>Nobody</option>
        {people.map((one) => (
          <option key={one.id} value={one.id}>
            {one.name}
          </option>
        ))}
        {isUnknown && (
          <option value={assignee}>Someone without tickets here</option>
        )}
      </ChoiceField>
      <ChoiceField
        label="Priority"
        value={filter.priority}
        onChange={(event) =>
          onChange({ ...filter, priority: event.target.value as Priority })
        }
      >
        <option value="">Any</option>
        {options(priorityWords)}
      </ChoiceField>
      <TagChoice
        name="Filter by label"
        all={labels}
        chosen={filter.labels}
        onChange={(ids) => onChange({ ...filter, labels: ids })}
        empty="This project has no labels yet."
      />
      {withStatus && (
        <ChoiceField
          label="Sort by"
          value={filter.sort}
          onChange={(event) =>
            onChange({ ...filter, sort: event.target.value as Filter["sort"] })
          }
        >
          <option value="">Newest</option>
          {options(sortWords)}
        </ChoiceField>
      )}
    </>
  );
  return (
    <section className="ticket-filters" aria-label="Filters">
      <FilterControls
        first={first}
        count={set.length}
        className="ticket-filters-fields"
        onClear={() => onChange({ ...noFilter, sort: filter.sort })}
      >
        {fields}
      </FilterControls>
      <p className="ticket-filters-count" aria-live="polite">
        {isFiltered(filter)
          ? foundWords(shown, ["ticket", "tickets"], true, tickets.length)
          : withStatus && shown > ticketsAtOnce && `${shown} tickets`}
      </p>
    </section>
  );
}

const options = (words: Record<string, string>) =>
  Object.entries(words).map(([value, word]) => (
    <option key={value} value={value}>
      {word}
    </option>
  ));

/** On a phone the clear button stays within reach even when the fields are closed. */
export function FilterControls(props: {
  first: RefObject<HTMLSelectElement | null>;
  count: number;
  className: string;
  onClear: () => void;
  children: ReactNode;
}) {
  const { first, count, children } = props;
  const narrow = useNarrow();
  const disclosure = useRef<HTMLDetailsElement>(null);
  return (
    <>
      {narrow ? (
        <Disclosure
          ref={disclosure}
          name={count > 0 ? `Filters, ${count} set` : "Filters"}
        >
          <div className={props.className}>{children}</div>
        </Disclosure>
      ) : (
        children
      )}
      {count > 0 && (
        <Button
          kind="quiet"
          onClick={(event) => {
            props.onClear();
            if (event.detail === 0) {
              if (disclosure.current) disclosure.current.open = true;
              first.current?.focus();
            }
          }}
        >
          Clear filters
        </Button>
      )}
    </>
  );
}
