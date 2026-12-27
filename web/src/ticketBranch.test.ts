import { expect, test } from "vitest";
import { ticketBranch } from "./ticketWords";

test("a branch keeps plain letters and digits with single dashes", () => {
  expect(ticketBranch("PAY-12", "¡Über / café... 2 + 東京 now!")).toBe(
    "pay-12-uber-cafe-2-now",
  );
  expect(ticketBranch("PAY-12", "Cafe\u0301s")).toBe("pay-12-cafes");
});

test("a branch stops at the last whole word that fits in 60 characters", () => {
  const word = "x".repeat(53);
  expect(ticketBranch("PAY-12", `${word} more`)).toBe(`pay-12-${word}`);
  expect(ticketBranch("PAY-12", `Fix ${word} now`)).toBe("pay-12-fix");
  expect(ticketBranch("PAY-12", `${word}x`)).toBe("pay-12");
});

test("the number alone works when no words remain", () => {
  for (const title of ["مرحبا", "🎉🚲", "?!", ""]) {
    expect(ticketBranch("PAY-12", title)).toBe("pay-12");
  }
});

test("letters without an accent to take away stay in their word", () => {
  expect(ticketBranch("PAY-12", "Größe in Łódź, smørrebrød, Æra")).toBe(
    "pay-12-grosse-in-lodz-smorrebrod-aera",
  );
});
