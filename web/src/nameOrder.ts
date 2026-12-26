const names = new Intl.Collator(undefined, {
  sensitivity: "accent",
  numeric: true,
});

// A model's name is also its identifier.
type Named = { name: string; id?: string };

export function byName(a: Named, b: Named) {
  const order = names.compare(a.name, b.name);
  if (order) return order;
  const left = a.id ?? a.name;
  const right = b.id ?? b.name;
  return left < right ? -1 : left > right ? 1 : 0;
}
