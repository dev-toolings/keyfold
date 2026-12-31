// Icons and formatters shared by the pages. The texts come from the catalog of the language shown.
import { Braces, CreditCard, IdCard, Key, KeyRound, type LucideIcon, StickyNote, Terminal } from "lucide-react";
import { t } from "@/i18n";
import type { Kind } from "@/vault";

export const KIND_ICONS: Record<Kind, LucideIcon> = {
  login: KeyRound,
  token: Braces,
  note: StickyNote,
  identity: IdCard,
  card: CreditCard,
  "ssh-key": Key,
  "ssh-passphrase": Terminal,
};

/** "512 B", "1.2 MB", "48.3 GB": the largest unit that keeps the number at 1 or more. */
export function formatSize(bytes: number): string {
  const { size } = t();
  if (bytes < 1024) return size.bytes(bytes);
  let n = bytes / 1024;
  let unit = 0;
  while (n >= 1024 && unit < size.units.length - 1) {
    n /= 1024;
    unit++;
  }
  return `${formatNumber(n)} ${size.units[unit]}`;
}

export function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : t().common.unknownError;
}

export function formatNumber(n: number): string {
  return t().number(n);
}

function buildFormats(locale: string, monthYear: "2-digit" | "numeric") {
  return {
    date: new Intl.DateTimeFormat(locale, { dateStyle: "long", timeStyle: "short" }),
    shortDate: new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }),
    month: new Intl.DateTimeFormat(locale, { month: "short", year: monthYear }),
    relative: new Intl.RelativeTimeFormat(locale, { numeric: "auto" }),
  };
}

/** The Intl formatters of the language shown, built once per language. */
const formats = new Map<string, ReturnType<typeof buildFormats>>();
function intl() {
  const { locale, monthYear } = t();
  let built = formats.get(locale);
  if (!built) {
    built = buildFormats(locale, monthYear);
    formats.set(locale, built);
  }
  return built;
}

export function formatDate(iso: string): string {
  return intl().date.format(new Date(iso));
}

/** A date with its month shortened, for list rows. */
export function formatShortDate(iso: string): string {
  return intl().shortDate.format(new Date(iso));
}

/** "2026-03" to "Mar 2026". */
export function formatMonth(key: string): string {
  const [y, m] = key.split("-").map(Number);
  return intl().month.format(new Date(y, m - 1, 1));
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 31_536_000],
  ["month", 2_592_000],
  ["day", 86_400],
  ["hour", 3_600],
  ["minute", 60],
];
/** "3 days ago", "yesterday", "just now". */
export function formatRelative(iso: string, now: Date): string {
  const seconds = (new Date(iso).getTime() - now.getTime()) / 1000;
  for (const [unit, size] of UNITS) {
    if (Math.abs(seconds) >= size) return intl().relative.format(Math.round(seconds / size), unit);
  }
  return t().common.justNow;
}
