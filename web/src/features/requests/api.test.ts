import { expect, test } from "vitest";
import { respondHumanBody } from "../../generated/schemas";
import { validText } from "./api";

test("R07 and the generated validator count Unicode code points", () => {
  for (const [value, valid] of [
    ["🍎".repeat(1024), true],
    ["🍎".repeat(1024) + "a", false],
    ["\u0085　\n", false],
    ["\ud800", false],
    ["\udc00", false],
    [" a\n", true],
  ] as const) {
    expect(validText(value, 1024)).toBe(valid);
    expect(respondHumanBody.safeParse({ value }).success).toBe(valid);
  }
});
