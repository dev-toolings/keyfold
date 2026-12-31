import { expect, test } from "bun:test";
import { type DeviceCopy, deviceSupported, openDevice, removeStaleEnrollment, wrapDevice } from "./device-unlock";

const copy = (): DeviceCopy => ({
  recipient: "recipient",
  wrapped: "wrapper",
  hours: 0,
  expires: 0,
  items: [],
  pending: [],
});

test("incompatible platform falls back to master password", async () => {
  expect(await deviceSupported()).toBe(false);
});
test("wrapped device key survives restart but never a changed or removed wrapper", async () => {
  const state = copy();
  const material = crypto.getRandomValues(new Uint8Array(32));
  state.device = await wrapDevice(state, "fixture", "id", true, material);
  const restored = structuredClone(state);
  expect(await openDevice(restored, material, async () => {})).toBe("fixture");
  for (const wrapped of ["", "rotated"]) {
    const next = { ...state, wrapped };
    await removeStaleEnrollment(next);
    expect(next.device).toBeUndefined();
  }
});
test("five failed PIN confirmations remove enrollment without erasing offline data", async () => {
  const state = copy();
  state.device = await wrapDevice(state, "fixture", "id", true, crypto.getRandomValues(new Uint8Array(32)));
  let writes = 0;
  for (let i = 0; i < 5; i++) {
    await expect(
      openDevice(state, new Uint8Array(32), async () => {
        writes++;
      }),
    ).rejects.toThrow();
  }
  expect(writes).toBe(5);
  expect(state.device).toBeUndefined();
  expect(state.wrapped).toBe("wrapper");
});
