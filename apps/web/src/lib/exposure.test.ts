import { expect, test } from "bun:test";
import type { Entry } from "@keyfold/vault-core";
import { scanExposures } from "./exposure";

test("exposures deduplicate lookups and discard results when locked", async () => {
  const entries = ["a", "b"].map((id) => ({ id, item: { kind: "login", value: "fixture" } }) as Entry);
  let calls = 0;
  const findings = await scanExposures(
    entries,
    () => true,
    async () => ++calls,
  );
  expect(calls).toBe(1);
  expect([...(findings?.keys() ?? [])]).toEqual(["a", "b"]);
  expect(
    await scanExposures(
      entries,
      () => false,
      async () => ++calls,
    ),
  ).toBeNull();
  expect(calls).toBe(1);
  let unlocked = true;
  expect(
    await scanExposures(
      entries,
      () => unlocked,
      async () => {
        unlocked = false;
        return 1;
      },
    ),
  ).toBeNull();
  await expect(
    scanExposures(
      entries,
      () => true,
      async () => {
        throw new Error("failed");
      },
    ),
  ).rejects.toThrow("failed");
});
