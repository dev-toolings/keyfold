import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useLang } from "@/i18n";
import { useVault } from "@/vault-context";

export function OrganizationLogin() {
  const fr = useLang().lang === "fr";
  const { device, loading } = useVault();
  const [params] = useSearchParams();
  const [enabled, setEnabled] = useState(false);
  const [authorized, setAuthorized] = useState(false);
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(params.get("organization") === "failed");
  useEffect(() => {
    if (device.offline || loading) return;
    const controller = new AbortController();
    fetch("/api/v1/oidc/status", { signal: controller.signal, cache: "no-store" })
      .then(async (response) => {
        if (response.status === 404) return;
        if (!response.ok) throw new Error();
        const result = await response.json();
        if (!controller.signal.aborted) {
          setEnabled(result.enabled === true);
          setAuthorized(result.authorized === true);
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [device.offline, loading]);
  async function connect() {
    if (pending || device.offline) return;
    setPending(true);
    setFailed(false);
    try {
      const response = await fetch("/api/v1/oidc/start", {
        method: "POST",
        headers: { "X-Keyfold-CSRF": "1" },
        redirect: "error",
        cache: "no-store",
      });
      if (!response.ok) throw new Error();
      const target = new URL((await response.json()).url);
      if (target.protocol !== "https:" || target.username || target.password) throw new Error();
      window.location.assign(target.href);
    } catch {
      setFailed(true);
      setPending(false);
    }
  }
  if (device.offline || loading || !enabled) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{fr ? "Connexion à l’organisation" : "Organization sign-in"}</CardTitle>
        <CardDescription>
          {fr
            ? "L’organisation vérifie votre identité pour accéder aux collections partagées. Le coffre personnel reste indépendant."
            : "Your organization verifies your identity for shared collections. Your personal vault remains independent."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 text-sm" aria-busy={pending}>
        {authorized && (
          <p role="status">{fr ? "Connexion confirmée pour cette session." : "Sign-in confirmed for this session."}</p>
        )}
        {failed && (
          <p role="alert" className="text-destructive">
            {fr
              ? "Connexion impossible. Vérifiez votre accès à l’organisation et réessayez."
              : "Sign-in failed. Check your organization membership and try again."}
          </p>
        )}
        <Button type="button" className="justify-self-start" disabled={pending} onClick={connect}>
          {pending
            ? fr
              ? "Redirection…"
              : "Redirecting…"
            : authorized
              ? fr
                ? "Renouveler la connexion"
                : "Renew sign-in"
              : fr
                ? "Se connecter"
                : "Sign in"}
        </Button>
      </CardContent>
    </Card>
  );
}
