export type Fill =
  | { username: string; password: string }
  | { code: string; expires: number }
  | { field: string; value: string };

// Executed in the isolated world of the top frame. Do not close over popup state.
export function fill(expected: string, data: Fill) {
  if (window !== window.top || location.href !== expected || location.protocol !== "https:") return false;
  const visible = Array.from(document.querySelectorAll("input")).filter(
    (e) => !e.disabled && !e.readOnly && e.getClientRects().length && getComputedStyle(e).visibility === "visible",
  );
  function put(el: HTMLInputElement, value: string) {
    if (el.value || location.href !== expected || !el.isConnected) return false;
    if (el.form && new URL(el.form.action, location.href).origin !== location.origin) return false;
    el.value = value;
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
    return true;
  }
  if ("field" in data) {
    const targets = visible.filter((el) => el.autocomplete.split(" ").at(-1) === data.field);
    return targets.length === 1 && put(targets[0], data.value);
  }
  if ("code" in data) {
    if (!Number.isFinite(data.expires) || Date.now() >= data.expires || !/^\d{6,8}$/.test(data.code)) return false;
    const codes = visible.filter((el) => el.autocomplete.split(" ").at(-1) === "one-time-code");
    if (codes.some((el) => !["text", "number", "tel", "password"].includes(el.type))) return false;
    if (codes.length === 1 && (codes[0].maxLength < 0 || codes[0].maxLength >= data.code.length))
      return put(codes[0], data.code);
    return (
      codes.length === data.code.length &&
      codes.every((el) => el.maxLength === 1 && !el.value && el.form === codes[0].form) &&
      codes.every((el, i) => put(el, data.code[i]))
    );
  }
  const passwords = visible.filter((el) => el.type === "password" && el.autocomplete !== "new-password");
  if (passwords.length !== 1 || passwords[0].value) return false;
  const password = passwords[0];
  if (password.form && new URL(password.form.action, location.href).origin !== location.origin) return false;
  const names = visible.filter(
    (el) => el.form === password.form && (el.autocomplete === "username" || el.type === "email" || el.type === "text"),
  );
  if (names.length > 1) return false;
  const name = names[0];
  if (name?.value && name.value !== data.username) return false;
  if (name && !name.value && data.username && !put(name, data.username)) return false;
  return put(password, data.password);
}
