import { expect, test } from "bun:test";
import type { Entry } from "@keyfold/vault-core";
import { addressStatus, insecureEntries, readDirectory, upgradeCandidates } from "./site-checks";

test("insecure sites count mixed login records once and ignore local addresses", () => {
  const record = {
    item: { kind: "login", urls: ["https://example.test", "http://example.test", "http://second.test"] },
  } as Entry;
  expect(insecureEntries([record])).toEqual([record]);
  expect(insecureEntries([])).toEqual([]);
  record.item.urls = ["https://example.test"];
  expect(insecureEntries([record])).toEqual([]);
  expect(addressStatus("http://127.0.0.1:8000")).toBe("local");
  expect(addressStatus("http://127.example.test")).toBe("http");
  expect(addressStatus("bad")).toBe("invalid");
});
test("passkey directory matching is local, exact and skips existing passkeys", () => {
  const directory = readDirectory('{"date":"2025-01-01","domains":["example.test"]}');
  const record = { item: { kind: "login", urls: ["https://example.test"] } } as Entry;
  expect(upgradeCandidates([record], directory)).toHaveLength(1);
  expect(
    upgradeCandidates([{ ...record, item: { ...record.item, urls: ["https://notexample.test"] } }], directory),
  ).toHaveLength(0);
  expect(upgradeCandidates([{ ...record, item: { ...record.item, passkeys: [{}] } } as Entry], directory)).toHaveLength(
    0,
  );
  expect(() => readDirectory('{"date":"bad","domains":[]}')).toThrow();
});
