// The server counts money in whole billionths of a dollar, and prices in whole thousandths of a
// dollar for a million tokens. So nothing is ever rounded, except here, to show it.

/** Reads an amount such as 12.50 as a whole number: 1250 with 2 decimals. Undefined if it isn't one. */
export function toUnits(text: string, decimals: number): number | undefined {
  const found = /^\s*\$?\s*(\d{1,7})(?:\.(\d+))?\s*$/.exec(text);
  const [, whole = "", part = ""] = found ?? [];
  if (!found || part.length > decimals) return undefined;
  return Number(whole + part.padEnd(decimals, "0"));
}

/** Whether it is an amount, but with more digits after the point than we can count with. */
export const tooFine = (text: string, decimals: number): boolean =>
  toUnits(text, decimals) === undefined && toUnits(text, 100) !== undefined;

export const cent = 10_000_000; // in billionths of a dollar

/** $1,234.50 */
export function dollars(billionths: number): string {
  const cents = Math.round(billionths / cent);
  const whole = Math.floor(cents / 100).toLocaleString("en-US");
  return `$${whole}.${String(cents % 100).padStart(2, "0")}`;
}

/** The same for an estimate. */
export function about(billionths: number): string {
  if (billionths === 0) return "$0.00";
  return billionths < cent ? "less than $0.01" : `about ${dollars(billionths)}`;
}

/** A price as people write it, with a third digit only if it has one. */
export function priceText(thousandths: number): string {
  const part = String(thousandths % 1000).padStart(3, "0");
  return `${Math.floor(thousandths / 1000)}.${part.replace(/0$/, "")}`;
}
