import { useState } from "react";
import { Link } from "react-router";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLang } from "@/i18n";
import { type Directory, insecureEntries, readDirectory, upgradeCandidates } from "@/lib/site-checks";
import { useVault } from "@/vault-context";

export function SiteChecks() {
  const { entries } = useVault();
  const fr = useLang().lang === "fr";
  const http = insecureEntries(entries);
  const [directory, setDirectory] = useState<Directory>();
  const [dismissed, setDismissed] = useState<string[]>([]);
  const [error, setError] = useState(false);
  const candidates = directory ? upgradeCandidates(entries, directory).filter((e) => !dismissed.includes(e.id)) : [];
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          {fr ? "Adresses HTTP à vérifier" : "Review HTTP addresses"} ({http.length})
        </CardTitle>
      </CardHeader>
      <CardContent className="grid gap-3 text-sm">
        <p>
          {fr
            ? "Vérifiez les adresses dans chaque fiche avant toute modification. Les adresses locales sont exclues."
            : "Review each address in its record before making changes. Local addresses are excluded."}
        </p>
        {http.map((e) => (
          <Link className="underline wrap-anywhere" key={e.id} to={`/personal/vault/${e.id}`}>
            {e.item.name}
          </Link>
        ))}
        <Label htmlFor="passkey-directory">
          {fr ? "Liste des sites compatibles avec les clés d’accès" : "Passkey support directory"}
        </Label>
        <p className="text-muted-foreground">
          {fr
            ? "Chargez une liste JSON datée de sites vérifiés. Les autres sites restent inconnus. La comparaison reste locale."
            : "Load a dated JSON list of verified sites. Other sites remain unknown. Matching stays on this device."}
        </p>
        <code className="wrap-anywhere">{'{"date":"2025-01-01","domains":["example.org"]}'}</code>
        <Input
          type="file"
          id="passkey-directory"
          accept=".json"
          onChange={async (event) => {
            const file = event.target.files?.[0];
            if (!file) return;
            setError(false);
            setDirectory(undefined);
            setDismissed([]);
            try {
              if (file.size > 2_000_000) throw new Error();
              setDirectory(readDirectory(await file.text()));
            } catch {
              setError(true);
            }
          }}
        />
        {error && (
          <p role="alert">{fr ? "Liste invalide ou supérieure à 2 Mo." : "Invalid list or larger than 2 MB."}</p>
        )}
        {directory && (
          <p role="status">
            {directory.date} · {candidates.length} {fr ? "comptes à vérifier" : "accounts to review"}
          </p>
        )}
        {candidates.map((e) => (
          <div key={e.id} className="flex items-center justify-between gap-2">
            <Link className="underline wrap-anywhere" to={`/personal/vault/${e.id}`}>
              {e.item.name}
            </Link>
            <Button size="sm" variant="ghost" onClick={() => setDismissed((ids) => [...ids, e.id])}>
              {fr ? "Ignorer pour cette session" : "Dismiss for this session"}
            </Button>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}
