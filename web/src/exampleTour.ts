import type { ExampleDecision, Workspaces } from "./workspaces";

/** Tell other windows to ask again. Only the server knows the latest choice. */
export function exampleWindows(id: string, reload: () => void) {
  const channel =
    typeof BroadcastChannel === "undefined"
      ? undefined
      : new BroadcastChannel(`example-${id}`);
  if (channel) channel.onmessage = reload;
  return {
    changed: () => channel?.postMessage(null),
    close: () => channel?.close(),
  };
}

type Reply = { ok: true } | { ok: false; message: string; gone?: boolean };

/** A reply can get lost after the server saved the choice. Check before suggesting a retry. */
export async function saveExample(
  api: Workspaces,
  id: string,
  decision?: ExampleDecision,
): Promise<Reply> {
  const result = decision
    ? await api.decideExample(id, decision)
    : await api.removeExample(id);
  if (result.ok) return result;

  const list = await api.list();
  const current = list.ok && list.workspaces.find((one) => one.id === id);
  if (!current)
    return {
      ok: false,
      message: "We couldn't check what was saved. Try again.",
    };
  if (current.example === decision) return { ok: true };
  if (!current.example)
    return {
      ok: false,
      gone: true,
      message: "The example was removed in another window.",
    };
  const reason = decision
    ? "Your choice was not saved."
    : "The example was not removed.";
  return { ok: false, message: `${reason} ${result.message}` };
}
