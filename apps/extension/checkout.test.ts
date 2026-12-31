import { expect, test } from "bun:test";
import { checkout } from "./checkout";

test("checkout previews are masked and ambiguous fields excluded", () => {
  const choices = checkout("card", [
    { name: "number", value: "4111111111111111" },
    { name: "code", value: "000" },
    { name: "notes", value: "hidden" },
  ]);
  expect(choices.map((c) => c.label)).toEqual(["Card ending in 1111", "Security code"]);
  expect(choices.map((c) => c.field)).toEqual(["cc-number", "cc-csc"]);
  expect(
    checkout("identity", [
      { name: "email", value: "first" },
      { name: "email", value: "other" },
    ]),
  ).toEqual([]);
  expect(checkout("identity", [{ name: "address1", value: "Home" }])[0].label).toBe("Street address");
});
