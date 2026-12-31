import { expect, test } from "bun:test";
import type { Entry } from "@keyfold/vault-core";
import { applyBatch } from "./batch";

test("batch edit never replays confirmed writes or replaces a concurrent change", async () => {
  const selected = ["a", "b", "c", "d", "e"].map(
    (id) => ({ id, etag: "1", item: { name: id, favorite: id === "b", reprompt: id === "e" } }) as Entry,
  );
  const fresh = selected.map((e) => (e.id === "c" ? { ...e, etag: "2" } : e));
  const calls: string[] = [];
  const result = await applyBatch(selected, fresh, { favorite: true }, async (e) => {
    calls.push(e.id);
    if (e.id === "d") throw new Error();
  });
  expect(calls).toEqual(["a", "d"]);
  expect(result.saved).toBe(1);
  expect(result.skipped).toBe(1);
  expect(result.failed.map((e) => e.id)).toEqual(["c", "d", "e"]);
  await applyBatch(result.failed, fresh, { favorite: true }, async (e) => calls.push(e.id));
  expect(calls).toEqual(["a", "d", "d"]);
});
