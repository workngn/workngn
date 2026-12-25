import { expect, test } from "vitest";
import { about, dollars, priceText, tooFine, toUnits } from "./money";

const dollar = 1_000_000_000;

test("typed money becomes a whole number", () => {
  // As a floating-point number, 1.005 * 1000 is 1004.9999999999999.
  expect(toUnits("1.005", 3)).toBe(1005);
  expect(toUnits("50", 2)).toBe(5000);
  expect(toUnits(" $12.5 ", 2)).toBe(1250);
  expect(toUnits("0", 3)).toBe(0);
  expect(toUnits("1000000", 2)).toBe(100_000_000);
});

test("what isn't clearly money is refused", () => {
  for (const text of ["", "-1", "1,50", "1,000", "1.234", "1e3", ".", "ten"])
    expect(toUnits(text, 2), text).toBeUndefined();
});

test("an amount with too many digits is told apart from nonsense", () => {
  expect(tooFine("0.0375", 3)).toBe(true);
  expect(tooFine("12.505", 2)).toBe(true);
  for (const text of ["0.038", "4", "", "1,5", "ten", "-0.0375"])
    expect(tooFine(text, 3), text).toBe(false);
});

test("money is shown in dollars and cents", () => {
  expect(dollars(0)).toBe("$0.00");
  expect(dollars(50 * dollar)).toBe("$50.00");
  expect(dollars(1234.5 * dollar)).toBe("$1,234.50");
  expect(dollars(1_000_000 * dollar)).toBe("$1,000,000.00");
  expect(dollars(12_404_999_999)).toBe("$12.40");
  expect(dollars(12_405_000_000)).toBe("$12.41");
});

test("an estimate says that it is one", () => {
  expect(about(0)).toBe("$0.00");
  expect(about(1)).toBe("less than $0.01");
  expect(about(9_999_999)).toBe("less than $0.01");
  expect(about(12_400_000_000)).toBe("about $12.40");
});

test("prices keep their third digit", () => {
  expect(priceText(4000)).toBe("4.00");
  expect(priceText(750)).toBe("0.75");
  expect(priceText(125)).toBe("0.125");
  expect(priceText(5)).toBe("0.005");
  expect(priceText(0)).toBe("0.00");
  for (const price of [0, 5, 125, 750, 4000, 10_000_000])
    expect(toUnits(priceText(price), 3)).toBe(price);
});
