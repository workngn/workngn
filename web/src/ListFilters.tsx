import {
  Component,
  type ReactNode,
  type Ref,
  useEffect,
  useState,
} from "react";
import { ChoiceField, Field } from "./design";

export function ListFilters(props: {
  field: Ref<HTMLInputElement>;
  label: string;
  search: string;
  choiceLabel: string;
  choice: string;
  onChange: (search: string, choice: string) => void;
  children: ReactNode;
  result: string;
  extra?: ReactNode;
  extraValue?: string;
}) {
  const {
    field,
    label,
    search,
    choiceLabel,
    choice,
    onChange,
    children,
    result,
  } = props;
  const [announced, setAnnounced] = useState("");
  // biome-ignore lint/correctness/useExhaustiveDependencies: wait for the last keystroke even when the count stays the same
  useEffect(() => {
    setAnnounced("");
    const timer = window.setTimeout(() => setAnnounced(result), 350);
    return () => window.clearTimeout(timer);
  }, [result, search, choice, props.extraValue]);
  return (
    <>
      <div className="channel-filters">
        <Field
          label={label}
          type="search"
          autoComplete="off"
          ref={field}
          value={search}
          onChange={(event) => onChange(event.target.value, choice)}
        />
        <ChoiceField
          label={choiceLabel}
          value={choice}
          onChange={(event) => onChange(search, event.target.value)}
        >
          {children}
        </ChoiceField>
        {props.extra}
      </div>
      <div role="status" className="quiet channel-count">
        {announced === result && result}
      </div>
    </>
  );
}

// As in StillView, measure just before a live update changes the list.
export class KeepListRow extends Component<{ items: unknown[] }> {
  override getSnapshotBeforeUpdate(old: { items: unknown[] }) {
    if (old.items === this.props.items) return null;
    const row = document.activeElement?.closest<HTMLElement>(
      ":is(.channel-list, .direct-list) [data-list-row]",
    );
    if (!row) return null;
    return {
      id: row.dataset.listRow,
      index: Number(row.dataset.index),
      top: row.getBoundingClientRect().top,
    };
  }
  override componentDidUpdate(
    _: unknown,
    __: unknown,
    before: ReturnType<KeepListRow["getSnapshotBeforeUpdate"]>,
  ) {
    if (!before) return;
    const rows = [
      ...document.querySelectorAll<HTMLElement>(
        ":is(.channel-list, .direct-list) [data-list-row]",
      ),
    ];
    // The row may have changed sections or disappeared entirely.
    const row =
      rows.find((one) => one.dataset.listRow === before.id) ??
      rows[Math.min(before.index, rows.length - 1)];
    if (document.activeElement === document.body) {
      const next =
        row?.querySelector<HTMLElement>("a, button[data-start]") ??
        document.querySelector<HTMLInputElement>(".channel-filters input");
      next?.focus({ preventScroll: !!row });
    }
    if (row?.contains(document.activeElement))
      window.scrollBy(0, row.getBoundingClientRect().top - before.top);
  }
  override render() {
    return null;
  }
}
