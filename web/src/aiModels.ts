import type { AIModel, AIService } from "./ai";

/** The cheapest first, because the first one is chosen until an owner takes another. Those without a price come last. */
export function byPrice(models: AIModel[]): AIModel[] {
  const cost = ({ price }: AIModel) =>
    price ? price.input + price.output : Number.POSITIVE_INFINITY;
  return [...models].sort((a, b) =>
    cost(a) === cost(b) ? a.name.localeCompare(b.name) : cost(a) - cost(b),
  );
}

/** The model that worked in the last test, or the first one that didn't fail in it. */
export function firstChoice(
  models: AIModel[],
  lastTest: AIService["lastTest"],
): string | undefined {
  const tested = models.find(({ name }) => name === lastTest?.model);
  if (tested && lastTest?.works) return tested.name;
  return (models.find((one) => one !== tested) ?? tested)?.name;
}
