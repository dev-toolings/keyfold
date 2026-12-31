import { expect, test } from "bun:test";
import { Client, session } from "./client";
import fixtures from "./fixtures.json";

test("typed restricted session fixtures", () => {
  for (const fixture of fixtures) {
    if (fixture.status === "ok") expect(session(fixture.reply).profile).toBe("demo");
    else expect(() => session(fixture.reply)).toThrow(fixture.status);
  }
});
test("no ambient fallback or unbounded operation", async () => {
  expect(() => new Client("relative")).toThrow("invalid");
  const client = new Client("/nonexistent/keyfold-test-socket");
  await expect(client.session()).rejects.toThrow("unavailable");
  await expect(client.invoke("demo.plan", AbortSignal.abort())).rejects.toThrow("cancelled");
  await expect(client.invoke("")).rejects.toThrow("invalid");
});
