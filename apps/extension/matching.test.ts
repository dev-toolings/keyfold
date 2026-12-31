import { expect, test } from "bun:test";
import { matches, serverOrigin } from "./matching";

test("exact HTTPS origin includes ports and rejects ambiguous or invalid inputs", () => {
  const stored = "https://login.example.co.uk/account";
  expect(matches(stored, "https://login.example.co.uk/other")).toBe(true);
  for (const target of [
    "https://example.co.uk",
    "https://login.example.co.uk.evil.test",
    "http://login.example.co.uk",
    "https://login.example.co.uk:444/",
    "https://name@login.example.co.uk",
    "about:blank",
  ])
    expect(matches(stored, target)).toBe(false);
  expect(matches("https://co.uk", "https://shop.co.uk")).toBe(false);
  expect(matches("https://alice.github.io", "https://bob.github.io")).toBe(false);
  expect(matches(stored, stored, "never")).toBe(false);
  expect(matches(stored, `${stored}?redirect`, "url")).toBe(false);
  expect(matches(stored, stored, "url")).toBe(true);
});
test("configure a single HTTPS origin including custom port", () => {
  expect(serverOrigin("https://VAULT.example.test:8443/")).toBe("https://vault.example.test:8443");
  for (const bad of [
    "http://localhost",
    "https://u@vault.test",
    "https://vault.test/x",
    "https://*.test",
    "https://vault.test/?x",
    "file:///tmp/x",
  ])
    expect(() => serverOrigin(bad)).toThrow();
});

test("save decisions distinguish excluded and ambiguous entries", async () => {
  const { saveDecision } = await import("./matching");
  const login = { id: "1", username: "a", value: "v", allowed: true };
  expect(saveDecision([login], "a", "v")).toBe("unchanged");
  expect(saveDecision([login], "a", "new")).toBe(login);
  expect(saveDecision([login], "b", "v")).toBe("create");
  expect(saveDecision([{ ...login, allowed: false }], "a", "new")).toBe("excluded");
  expect(saveDecision([login, login], "a", "new")).toBe("ambiguous");
});

test("domain opt-in uses public and private suffix boundaries and keeps port", () => {
  const a = "https://login.example.co.uk:9443/";
  expect(matches(a, "https://shop.example.co.uk:9443/", "domain")).toBe(true);
  expect(matches(a, "https://shop.example.co.uk:9443/", "origin")).toBe(false);
  expect(matches(a, "https://shop.example.co.uk/", "domain")).toBe(false);
  expect(matches("https://a.github.io", "https://b.github.io", "domain")).toBe(false);
  expect(matches("https://a.github.io", "https://sub.a.github.io", "domain")).toBe(true);
  expect(matches("https://co.uk", "https://a.co.uk", "domain")).toBe(false);
  expect(matches("https://dev.team.local", "https://evil.team.local", "domain")).toBe(false);
  expect(matches("https://localhost:9000", "https://localhost:9000/path", "domain")).toBe(true);
  expect(matches("https://127.0.0.1", "https://127.0.0.2", "domain")).toBe(false);
});

test("imported match rules cap every local option", async () => {
  const { matchesItem } = await import("./matching");
  const urls = ["https://account.example.com/path"];
  const item = (value: string) => ({ urls, fields: [{ name: "keyfold:uri-match:0", value }] });
  for (const value of ["2", "4", "5", "-1", "unknown", ""]) {
    expect(matchesItem(item(value), urls[0], "domain")).toBe(false);
  }
  expect(matchesItem(item("0"), "https://other.example.com/", "origin")).toBe(false);
  expect(matchesItem(item("0"), "https://other.example.com/", "domain")).toBe(true);
  expect(matchesItem(item("1"), "https://other.example.com/", "domain")).toBe(false);
  expect(matchesItem(item("3"), urls[0], "origin")).toBe(true);
  expect(matchesItem(item("3"), `${urls[0]}/other`, "domain")).toBe(false);
  expect(
    matchesItem({ ...item("5"), urls: [...urls, "https://other.example.org"] }, "https://other.example.org", "origin"),
  ).toBe(true);
  expect(matchesItem({ urls, fields: [...item("0").fields, ...item("5").fields] }, urls[0], "origin")).toBe(false);
});
