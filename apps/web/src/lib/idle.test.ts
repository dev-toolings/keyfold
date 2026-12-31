import { expect, test } from "bun:test";
import { IdleSession } from "./idle";

function tabs() {
  const data = new Map<string, string>();
  const store = {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value),
    removeItem: (key: string) => {
      data.delete(key);
    },
  };
  return [new IdleSession(store), new IdleSession(store)];
}

test("no auto-unlock without recent activity, including after clock rollback", () => {
  const [a, b] = tabs();
  expect(a.restore(100)).toBe(false);
  a.begin(100);
  expect(b.restore(99)).toBe(false);
  expect(b.restore(100 + 15 * 60000)).toBe(false);
});
test("another tab keeps a session alive but refresh alone does not", () => {
  const [a, b] = tabs();
  a.begin(100);
  expect(b.restore(200)).toBe(true);
  expect(a.remaining(600100, true)).toBe(900000);
  expect(b.remaining(900100, false)).toBe(600000);
  expect(a.remaining(1500100, true)).toBe(0);
});
test("a suspended tab cannot be revived by a later unlock", () => {
  const [a, b] = tabs();
  a.begin(100);
  b.begin(900100);
  expect(a.remaining(900101, true)).toBe(0);
  a.end();
  expect(b.remaining(900102, false)).toBe(899998);
});
test("manual lock affects all tabs, storage failure keeps the timeout in memory", () => {
  const [a, b] = tabs();
  a.begin(100);
  b.restore(101);
  a.end();
  expect(b.remaining(102, false)).toBe(0);
  const c = new IdleSession(null);
  c.begin(100);
  expect(c.remaining(900100, true)).toBe(0);
});
