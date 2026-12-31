import {
  Fingerprint,
  FolderInput,
  KeyRound,
  Link2,
  MonitorSmartphone,
  ShieldAlert,
  SlidersHorizontal,
  Trash2,
  Users,
  WifiOff,
} from "lucide-react";
import { type ReactNode, useLayoutEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { Link, useLocation, useOutletContext } from "react-router";
import type { SettingsOutlet } from "@/components/app-shell";
import { SiteBreadcrumb } from "@/components/site-breadcrumb";
import {
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { useT } from "@/i18n";

const groups = [
  {
    title: "application",
    items: [
      { id: "general", icon: SlidersHorizontal },
      { id: "offline", icon: WifiOff },
    ],
  },
  {
    title: "security",
    items: [
      { id: "password", icon: KeyRound },
      { id: "authentication", icon: Fingerprint },
      { id: "devices", icon: MonitorSmartphone },
      { id: "breaches", icon: ShieldAlert },
    ],
  },
  {
    title: "vault",
    items: [
      { id: "import", icon: FolderInput },
      { id: "trash", icon: Trash2 },
      { id: "shares", icon: Link2 },
      { id: "family", icon: Users },
    ],
  },
] as const;

type Section = (typeof groups)[number]["items"][number]["id"];

const destination = (section: string) =>
  section === "general" ? "/personal/settings" : `/personal/settings?section=${section}`;

export function SettingsMenu({
  panels,
  pendingPanel,
}: {
  panels: Record<Section, ReactNode>;
  pendingPanel: ReactNode;
}) {
  const t = useT();
  const labels = t.settings.menu;
  const { sidebar, breadcrumb } = useOutletContext<SettingsOutlet>();
  const { search, hash } = useLocation();
  const params = new URLSearchParams(search);
  const requested = hash === "#emergency" || params.has("organization") ? "family" : params.get("section");
  // Keep the requested heading while the server resolves optional sections.
  const visible = groups.map((group) => ({
    ...group,
    items: group.items.filter((item) => panels[item.id] != null || (item.id === requested && pendingPanel != null)),
  }));
  const active = visible.flatMap((group) => group.items).find((item) => item.id === requested)?.id ?? "general";
  const root = useRef<HTMLDivElement>(null);
  const previous = useRef(active);
  useLayoutEffect(() => {
    if (previous.current !== active) {
      previous.current = active;
      root.current?.scrollIntoView({ block: "start" });
    }
  }, [active]);

  // The mobile drawer mounts its content only while open. Keep the form in the outlet.
  return (
    <>
      {breadcrumb &&
        createPortal(
          <SiteBreadcrumb
            parents={[{ label: t.pages.settings.title, to: destination("general") }]}
            current={labels[active]}
          />,
          breadcrumb,
        )}
      {sidebar &&
        createPortal(
          <nav aria-label={labels.navigation}>
            {visible.map((group) => (
              <SidebarGroup key={group.title}>
                <SidebarGroupLabel className="group-data-[collapsible=icon]:hidden">
                  {labels[group.title]}
                </SidebarGroupLabel>
                <SidebarMenu className="gap-1">
                  {group.items.map(({ id, icon: Icon }) => (
                    <SidebarMenuItem key={id}>
                      <SidebarMenuButton
                        asChild
                        isActive={active === id}
                        tooltip={labels[id]}
                        className="h-9 cursor-pointer gap-3 rounded-xl in-data-[mobile=true]:h-11 data-active:bg-chart-1/10 data-active:font-semibold data-active:[&>svg]:text-chart-1"
                      >
                        <Link to={destination(id)} aria-current={active === id ? "page" : undefined}>
                          <Icon aria-hidden="true" className="text-muted-foreground" />
                          <span>{labels[id]}</span>
                        </Link>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  ))}
                </SidebarMenu>
              </SidebarGroup>
            ))}
          </nav>,
          sidebar,
        )}
      <div className={active === "devices" ? "mx-auto w-full max-w-6xl" : "mx-auto w-full max-w-3xl"} ref={root}>
        <section key={active} className="grid min-w-0 gap-4 wrap-anywhere" aria-labelledby="settings-heading">
          <h2 id="settings-heading" className="text-xl font-semibold tracking-tight">
            {labels[active]}
          </h2>
          {panels[active] ?? pendingPanel}
        </section>
      </div>
    </>
  );
}
