import { expect, test, vi } from "vitest";
import { onFocusLost } from "./focus";

test("only replace focus when the focused button disappears", async () => {
  const body = {};
  const ownerDocument = { body, activeElement: body };
  const button = { ownerDocument, isConnected: true };
  const move = vi.fn();
  const detach = onFocusLost(button as HTMLButtonElement, move);

  ownerDocument.activeElement = button;
  detach?.();
  await Promise.resolve();
  expect(move).not.toHaveBeenCalled();

  detach?.();
  button.isConnected = false;
  ownerDocument.activeElement = {};
  await Promise.resolve();
  expect(move).not.toHaveBeenCalled();

  ownerDocument.activeElement = button;
  detach?.();
  ownerDocument.activeElement = body;
  await Promise.resolve();
  expect(move).toHaveBeenCalledOnce();
});
