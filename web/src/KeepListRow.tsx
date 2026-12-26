import { Component } from "react";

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
        document.querySelector<HTMLInputElement>(".w-find input");
      next?.focus({ preventScroll: !!row });
    }
    if (row?.contains(document.activeElement))
      window.scrollBy(0, row.getBoundingClientRect().top - before.top);
  }
  override render() {
    return null;
  }
}
