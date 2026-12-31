import { Plus } from "lucide-react";
import { Link, useLocation } from "react-router";
import { Button } from "@/components/ui/button";
import { useVault } from "@/vault-context";

export function NewItemButton({ fromVault = false, children }: { fromVault?: boolean; children: string }) {
  const { device, hasListing } = useVault();
  const { search } = useLocation();
  const label = (
    <>
      <Plus aria-hidden="true" />
      {children}
    </>
  );
  // Keep the action's footprint without exposing a navigable link in read-only mode.
  if (!hasListing || device.offline)
    return (
      <Button size="sm" disabled>
        {label}
      </Button>
    );
  return (
    <Button size="sm" asChild>
      <Link
        to={{ pathname: "/personal/vault/new", search: fromVault ? search : "" }}
        state={fromVault ? { fromVault } : undefined}
      >
        {label}
      </Link>
    </Button>
  );
}
