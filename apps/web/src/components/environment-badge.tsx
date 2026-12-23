import { Badge, type BadgeProps } from "@/components/reui/badge";
import { useT } from "@/i18n";
import type { Environment } from "@/vault";

const variants = {
  prod: "destructive-light",
  preprod: "warning-light",
  local: "secondary",
} as const;

export function EnvironmentBadge({ environment, size }: { environment: Environment; size?: BadgeProps["size"] }) {
  const t = useT();
  return (
    <Badge
      variant={variants[environment]}
      size={size}
      className={environment === "local" ? "bg-muted text-muted-foreground" : undefined}
    >
      {t.environments[environment]}
    </Badge>
  );
}
