import { excess } from "./excess";
import type { TicketLabel } from "./labels";

export type LabelDraft = Partial<Pick<TicketLabel, "name" | "color">>;

/** Untouched fields follow live changes. Keep the original if the label disappears. */
export function labelEdit(
  original: TicketLabel | undefined,
  latest: TicketLabel | undefined,
  draft: LabelDraft,
) {
  const saved = latest ?? original;
  const name = draft.name ?? saved?.name ?? "";
  const color = draft.color ?? saved?.color ?? "blue";
  const problem =
    original && !latest
      ? "Someone deleted this label. You can still copy the name you typed."
      : excess(name.trim(), "A label name", 30);
  if (problem) return { name, color, problem };
  const changes = {
    ...(name.trim() !== latest?.name && { name }),
    ...(color !== latest?.color && { color }),
  };
  return { name, color, changes };
}
