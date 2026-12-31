export const CLIPBOARD_SECONDS = "keyfold.clipboard.seconds";
export const clipboardOptions = [0, 10, 30, 60, 120];

export function clipboardSeconds() {
  try {
    const value = localStorage.getItem(CLIPBOARD_SECONDS);
    if (value !== null && clipboardOptions.includes(Number(value))) return Number(value);
  } catch {
    /* Storage is optional. */
  }
  return 30;
}

// Keep a fingerprint instead of retaining the copied secret in the timer.
async function fingerprint(text: string) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return new Uint8Array(digest).join(",");
}

export class SecretClipboard {
  private sequence = 0;
  constructor(
    private clipboard: Pick<Clipboard, "readText" | "writeText">,
    private focused: () => boolean,
    private schedule: (fn: () => Promise<void>, delay: number) => void,
  ) {}
  async copy(text: string, seconds: number) {
    const sequence = ++this.sequence;
    await this.clipboard.writeText(text);
    if (!seconds || !text || sequence !== this.sequence) return;
    const expected = await fingerprint(text);
    if (sequence !== this.sequence) return;
    this.schedule(async () => {
      if (sequence !== this.sequence || !this.focused()) return;
      try {
        const actual = await fingerprint(await this.clipboard.readText());
        if (actual === expected && sequence === this.sequence && this.focused()) await this.clipboard.writeText("");
      } catch {
        /* A denied read never justifies clearing the clipboard blindly. */
      }
    }, seconds * 1000);
  }
}

let clipboard: SecretClipboard | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
function deviceClipboard() {
  clipboard ??= new SecretClipboard(
    navigator.clipboard,
    () => document.hasFocus(),
    (fn, delay) => {
      clearTimeout(timer);
      timer = setTimeout(fn, delay);
    },
  );
  return clipboard;
}

export const copyText = (text: string) => deviceClipboard().copy(text, 0);
export const copySecret = (text: string) => deviceClipboard().copy(text, clipboardSeconds());
