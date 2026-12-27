const english = new Intl.NumberFormat("en");
export const numberText = english.format;

export function count(amount: number, one: string, many = `${one}s`) {
  return `${numberText(amount)} ${amount === 1 ? one : many}`;
}

const decimal = new Intl.NumberFormat("en", {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

// Match sizeText in the runner. Move up a unit when rounding reaches 1,000.
export function fileSize(bytes: number): string {
  if (bytes < 1000) return count(bytes, "byte");
  const kb = Math.round(bytes / 1000);
  if (kb < 1000) return `${numberText(kb)} kB`;
  if (bytes < 999_950_000) return `${decimal.format(bytes / 1e6)} MB`;
  return `${decimal.format(bytes / 1e9)} GB`;
}
