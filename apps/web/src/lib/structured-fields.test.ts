import { expect, test } from "bun:test";
import { changeField, invalidCardField, removeAddress, structuredLabels } from "./structured-fields";

test("structured editing keeps unknown and hidden identity fields", () => {
  const existing = [
    { name: "custom", value: "synthetic", hidden: true },
    { name: "firstName", value: "old", hidden: true },
  ];
  const changed = changeField(existing, "identity", "firstName", "Zoé");
  expect(changed[0]).toEqual(existing[0]);
  expect(changed[1]).toEqual({ name: "firstName", value: "Zoé", hidden: true });
  expect(changeField(changed, "identity", "firstName", "")).toEqual(existing.slice(0, 1));
  expect(structuredLabels("identity", true).get("city")).toBe("Ville");
});
test("card fields are masked and month and year must form a pair", () => {
  const card = changeField([], "card", "number", "0000 0000 0000 0000");
  expect(card[0].hidden).toBe(true);
  expect(invalidCardField(card)).toBeUndefined();
  expect(invalidCardField(changeField(card, "card", "expMonth", "13"))).toBe("expMonth");
  expect(invalidCardField(changeField(card, "card", "expMonth", "12"))).toBe("expYear");
  expect(invalidCardField(changeField(card, "card", "code", "1"))).toBe("code");
});

test("removing one imported URL keeps the other website's exclusion in place", () => {
  const fields = [
    { name: "keyfold:uri-match:1", value: "5" },
    { name: "label", value: "example" },
  ];
  const changed = removeAddress(["https://first.example", "https://second.example"], fields, 0);
  expect(changed.urls).toEqual(["https://second.example"]);
  expect(changed.fields).toEqual([{ name: "keyfold:uri-match:0", value: "5" }, fields[1]]);
});
