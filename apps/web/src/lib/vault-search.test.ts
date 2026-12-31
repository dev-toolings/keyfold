import { expect, test } from "bun:test";
import type { Entry, Kind } from "@keyfold/vault-core";
import { matchesVaultQuery } from "./vault-search";

const entry = {
  item: {
    name: "École du soir",
    username: "Example",
    urls: ["https://login.example.test/a", "broken"],
    value: "sensitive",
    totp: "sensitive",
    fields: [{ name: "secret", value: "sensitive", hidden: true }],
    kind: "login",
    note: "description",
    folder: "My folder",
    project: "Demo",
  },
} as Entry;
const match = (query: string) => matchesVaultQuery(query, { login: "Connexion" } as Record<Kind, string>)(entry);
test("combine scoped exact and substring searches without indexing secrets", () => {
  expect(match('domain=login.example.test username:EX folder="my folder" project=demo')).toBe(true);
  expect(match("domain=example.test")).toBe(false);
  expect(match("username=ex")).toBe(false);
  expect(match("sensitive")).toBe(false);
  expect(match("E\u0301cole du soir")).toBe(true);
  expect(match("")).toBe(true);
});
