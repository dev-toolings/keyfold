import { expect, test } from "bun:test";
import { fill } from "./fill";

test("split OTP inputs bind to one form and never overwrite, redirect or submit", () => {
  const href = "https://login.example.test/verify";
  const scope: { top?: unknown } = {};
  scope.top = scope;
  const form = { action: href };
  const codes = Array.from({ length: 6 }, () => ({
    type: "text",
    autocomplete: "one-time-code",
    form,
    isConnected: true,
    maxLength: 1,
    value: "",
    getClientRects: () => [{}],
    dispatchEvent: (e: Event) => {
      expect(["input", "change"]).toContain(e.type);
    },
  }));
  const location = { href, protocol: "https:", origin: new URL(href).origin };
  const fixtures = {
    window: scope,
    location,
    document: { querySelectorAll: () => codes },
    getComputedStyle: () => ({ visibility: "visible" }),
  };
  const originals = Object.getOwnPropertyDescriptors(globalThis);
  try {
    for (const [key, value] of Object.entries(fixtures))
      Object.defineProperty(globalThis, key, { configurable: true, value });
    const data = { code: "123456", expires: Date.now() + 10000 };
    expect(fill(href, { ...data, expires: Date.now() - 1 })).toBe(false);
    expect(codes.every((el) => !el.value)).toBe(true);
    codes[3].form = { action: href };
    expect(fill(href, data)).toBe(false);
    codes[3].form = form;
    codes[1].value = "7";
    expect(fill(href, data)).toBe(false);
    codes[1].value = "";
    expect(fill(`${href}/other`, data)).toBe(false);
    scope.top = {};
    expect(fill(href, data)).toBe(false);
    scope.top = scope;
    expect(fill(href, data)).toBe(true);
    expect(codes.map((el) => el.value).join("")).toBe(data.code);
    expect(fill(href, data)).toBe(false);
  } finally {
    for (const key of Object.keys(fixtures)) {
      if (originals[key]) Object.defineProperty(globalThis, key, originals[key]);
      else Reflect.deleteProperty(globalThis, key);
    }
  }
});
