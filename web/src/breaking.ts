/** What a net knows about its part of the page. */
export type Net = {
  broken: boolean;
  /** When the person last chose "Try again", in milliseconds. */
  tried?: number | undefined;
  /** It broke again right after that, so trying once more would only go round in circles. */
  again: boolean;
};

export const whole: Net = { broken: false, again: false };
const atOnce = 10_000; // milliseconds. The part may load something first, and break on the answer

export const afterBreak = (net: Net, now: number): Net => ({
  broken: true,
  again: net.tried !== undefined && now - net.tried < atOnce,
});

export const afterTry = (now: number): Net => ({ ...whole, tried: now });

/**
 * One entry for the browser's console, so that a developer finds the place. An error's own message
 * can quote what people wrote, so it stays out. Nothing is sent anywhere.
 */
export function describeBreak(
  error: unknown,
  part = "the page",
  componentStack = "",
): string {
  const known = error instanceof Error;
  const stack = known ? (error.stack ?? "") : "";
  // Chrome puts the message in front of the places, and the other browsers don't.
  const places = known && error.message ? stack.replace(error.message, "") : "";
  const lines = (known && error.message ? places : stack)
    .split("\n")
    .filter((line) => /^\s*at .*:\d+:\d+\)?$|^[^\s]*@.*:\d+:\d+$/.test(line));
  return [
    `Something broke in ${part}: ${known ? error.name : "unknown error"}`,
    ...lines,
    componentStack.trim() && `Drawn by:\n${componentStack.replace(/^\n/, "")}`,
  ]
    .filter(Boolean)
    .join("\n");
}
