import { expect, test } from "bun:test";
import { SecretClipboard } from "./clipboard";

function setup() {
  let value = "";
  let focused = true;
  let denied = false;
  let pending: (() => Promise<void>) | undefined;
  const clipboard = new SecretClipboard(
    {
      writeText: async (text) => {
        value = text;
      },
      readText: async () => {
        if (denied) throw new Error("unavailable");
        return value;
      },
    },
    () => focused,
    (fn) => {
      pending = fn;
    },
  );
  return {
    clipboard,
    read: () => value,
    replace: (s: string) => {
      value = s;
    },
    blur: () => {
      focused = false;
    },
    deny: () => {
      denied = true;
    },
    timer: () => pending,
  };
}

test("clear only matching text while focused, and never when disabled", async () => {
  const x = setup();
  await x.clipboard.copy("one", 0);
  expect(x.timer()).toBeUndefined();
  await x.clipboard.copy("two", 30);
  await x.timer()?.();
  expect(x.read()).toBe("");
  await x.clipboard.copy("three", 30);
  x.replace("anything");
  await x.timer()?.();
  expect(x.read()).toBe("anything");
});
test("later copies supersede old callbacks, including identical text", async () => {
  const x = setup();
  await x.clipboard.copy("one", 30);
  const first = x.timer();
  await x.clipboard.copy("one", 0);
  await first?.();
  expect(x.read()).toBe("one");
});
test("focus loss and denied reads never trigger blind clears", async () => {
  for (const mode of ["blur", "deny"] as const) {
    const x = setup();
    await x.clipboard.copy("one", 30);
    x[mode]();
    await x.timer()?.();
    expect(x.read()).toBe("one");
  }
});
