const SESSION = "keyfold.idle.session";
export const IDLE_MINUTES = "keyfold.idle.minutes";
export const idleOptions = [1, 5, 15, 30, 60];
type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;
type Stamp = { since: number; active: number };

function browserStore() {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export class IdleSession {
  private stamp: Stamp | null = null;
  constructor(private store: Store | null) {}
  get startedAt() {
    return this.stamp?.since;
  }
  private read(): Stamp | null {
    if (!this.store) return this.stamp;
    let raw: string | null;
    try {
      raw = this.store.getItem(SESSION);
    } catch {
      this.store = null;
      return this.stamp;
    }
    if (!raw) return null;
    try {
      const value = JSON.parse(raw);
      return Number.isSafeInteger(value?.since) && Number.isSafeInteger(value.active) && value.active >= value.since
        ? value
        : null;
    } catch {
      return null;
    }
  }
  get minutes() {
    try {
      const n = Number(this.store?.getItem(IDLE_MINUTES));
      if (idleOptions.includes(n)) return n;
    } catch {
      /* Fall back to the default when preferences are unavailable. */
    }
    return 15;
  }
  private left(stamp: Stamp | null, now: number) {
    if (!stamp || now < stamp.active) return 0;
    return Math.max(0, stamp.active + this.minutes * 60000 - now);
  }
  private write(stamp: Stamp) {
    this.stamp = stamp;
    try {
      this.store?.setItem(SESSION, JSON.stringify(stamp));
    } catch {
      this.store = null;
    }
  }
  begin(now: number) {
    const current = this.read();
    this.write({ since: current && this.left(current, now) ? current.since : now, active: now });
  }
  restore(now: number) {
    const current = this.read();
    if (!current || !this.left(current, now)) return false;
    this.stamp = current;
    return true;
  }
  remaining(now: number, interaction: boolean) {
    const current = this.read();
    if (!current || current.since !== this.stamp?.since) return 0;
    const left = this.left(current, now);
    // Check for expiry before processing the first tap after suspension.
    if (!left || !interaction) return left;
    this.write({ ...current, active: now });
    return this.minutes * 60000;
  }
  end() {
    const mine = !!this.stamp && this.stamp.since === this.read()?.since;
    this.stamp = null;
    if (mine) {
      try {
        this.store?.removeItem(SESSION);
      } catch {
        this.store = null;
      }
    }
    return mine;
  }
}

export const idle = new IdleSession(browserStore());
