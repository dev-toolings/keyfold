import { ChevronRight, House } from "lucide-react";
import { Link } from "react-router";
import { useT } from "@/i18n";

export function SiteBreadcrumb({
  current,
  parents = [],
  dashboard = false,
}: {
  current: string;
  parents?: { label: string; to: string }[];
  dashboard?: boolean;
}) {
  const t = useT();
  return (
    <nav aria-label={t.shell.breadcrumb} className="@container">
      <ol className="flex items-center gap-1 text-sm text-muted-foreground @sm:gap-2">
        {!dashboard && (
          <li className="flex shrink-0 items-center gap-1 @sm:gap-2">
            <Link
              to="/personal/dashboard"
              aria-label={t.pages.dashboard.title}
              title={t.pages.dashboard.title}
              className="grid size-8 place-items-center rounded-lg hover:bg-muted hover:text-foreground"
            >
              <House aria-hidden="true" className="size-4" />
            </Link>
            <ChevronRight aria-hidden="true" className="size-3.5" />
          </li>
        )}
        {parents.map(({ label, to }) => (
          <li key={to} className="hidden min-w-0 items-center gap-2 @xs:flex">
            <Link to={to} className="truncate hover:text-foreground hover:underline" title={label}>
              {label}
            </Link>
            <ChevronRight aria-hidden="true" className="size-3.5 shrink-0" />
          </li>
        ))}
        <li className="min-w-0" aria-current="page">
          <h1 className="line-clamp-2 font-medium wrap-anywhere text-foreground @xs:line-clamp-1" title={current}>
            {current}
          </h1>
        </li>
      </ol>
    </nav>
  );
}
