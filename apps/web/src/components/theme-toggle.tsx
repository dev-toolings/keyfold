import { Moon, Sun } from "lucide-react";
import { type MouseEvent, useSyncExternalStore } from "react";
import { useT } from "@/i18n";
import { currentTheme, subscribeTheme, switchTheme, type Theme } from "@/lib/theme";

const OPTIONS = [
  { theme: "light", Icon: Sun },
  { theme: "dark", Icon: Moon },
] as const;

/** Light and dark segments (BoardUI theme toggle): a pill slides under the current one. */
export function ThemeToggle({ className = "" }: { className?: string }) {
  const t = useT();
  const theme = useSyncExternalStore(subscribeTheme, currentTheme);

  function choose(next: Theme, event: MouseEvent<HTMLButtonElement>) {
    // A keyboard click reports (0, 0): the reveal then starts from the button's centre.
    const fromPointer = event.clientX !== 0 || event.clientY !== 0;
    void switchTheme(next, fromPointer ? { x: event.clientX, y: event.clientY } : null, event.currentTarget);
  }

  return (
    <fieldset
      aria-label={t.theme.label}
      className={`relative inline-flex w-fit min-w-0 items-center gap-1 rounded-full bg-muted p-1 ${className}`}
    >
      <span
        aria-hidden="true"
        className={`pointer-events-none absolute start-1 top-1 size-8 rounded-full bg-card shadow-xs transition-transform duration-200 ease-[ease] ${theme === "dark" ? "translate-x-9 rtl:-translate-x-9" : ""}`}
      />
      {OPTIONS.map(({ theme: option, Icon }) => {
        const current = theme === option;
        const label = t.theme[option];
        return (
          <button
            key={option}
            type="button"
            aria-label={label}
            aria-pressed={current}
            title={label}
            onClick={(event) => !current && choose(option, event)}
            className={`relative z-10 grid size-8 cursor-pointer place-items-center rounded-full outline-none transition-colors duration-150 ease-[ease] focus-visible:ring-2 focus-visible:ring-ring ${current ? "text-foreground" : "text-muted-foreground hover:text-foreground"}`}
          >
            <Icon aria-hidden="true" className="size-4" />
          </button>
        );
      })}
    </fieldset>
  );
}
