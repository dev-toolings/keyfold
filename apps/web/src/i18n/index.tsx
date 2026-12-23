// The language of the web UI: one typed catalog per language, a provider that
// redraws the tree when the language changes, and t() for code outside components.
import { setLocale } from "@keyfold/vault-core";
import { createContext, type ReactNode, useCallback, useContext, useMemo, useState } from "react";
import { type Lang, preferredLang, setPreferredLang } from "@/lib/preferences";
import { en } from "./en";
import { fr, type Messages } from "./fr";

export type { Messages };

const CATALOGS: Record<Lang, Messages> = { en, fr };

let current: Lang = "en";

/** One language everywhere: the catalog read by t(), the errors of vault-core and <html lang>. */
function apply(lang: Lang) {
  current = lang;
  setLocale(lang);
  document.documentElement.lang = lang;
}

/**
 * The catalog of the language shown, for code outside components (helpers,
 * validation schemas, thrown errors). Call it when the text is needed, never
 * at module load: a value kept in a constant would not follow a language change.
 */
export function t(): Messages {
  return CATALOGS[current];
}

type I18n = { lang: Lang; setLang: (lang: Lang) => void; t: Messages };

const I18nContext = createContext<I18n | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState(() => {
    const initial = preferredLang();
    apply(initial);
    return initial;
  });
  // The language changes at once; saving it comes last and may throw when the
  // browser refuses storage, so the caller can say the choice will not survive a reload.
  const setLang = useCallback((next: Lang) => {
    apply(next);
    setLangState(next);
    setPreferredLang(next);
  }, []);
  const value = useMemo(() => ({ lang, setLang, t: CATALOGS[lang] }), [lang, setLang]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

function useI18n(): I18n {
  const i18n = useContext(I18nContext);
  if (!i18n) throw new Error("useT requires I18nProvider.");
  return i18n;
}

/** The catalog of the language shown. A component that calls it is redrawn when the language changes. */
export function useT(): Messages {
  return useI18n().t;
}

/** The language shown and the function that changes it, for the Settings page. */
export function useLang(): Pick<I18n, "lang" | "setLang"> {
  return useI18n();
}
