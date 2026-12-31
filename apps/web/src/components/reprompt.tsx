import { type FormEvent, type ReactNode, useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { useLang, useT } from "@/i18n";
import { errorMessage } from "@/lib/labels";
import { verifyMaster } from "@/vault";

export function RepromptSetting({ checked, onChange }: { checked: boolean; onChange: (value: boolean) => void }) {
  const fr = useLang().lang === "fr";
  return (
    <div className="grid gap-2">
      <Label>
        <Checkbox checked={checked} onCheckedChange={(v) => onChange(v === true)} aria-describedby="reprompt-info" />
        {fr ? "Redemander le mot de passe principal" : "Ask for the master password again"}
      </Label>
      <p className="text-xs text-muted-foreground" id="reprompt-info">
        {fr
          ? "Cette vérification limite l’affichage dans le coffre web. Elle ne modifie ni le chiffrement ni les autorisations des agents."
          : "This check limits viewing in the web vault. It does not change encryption or agent permissions."}
      </p>
    </div>
  );
}

// The caller keys this gate by record ID and revision. Closing the dialog drops approval.
export function Reprompt({ children, onCancel }: { children: ReactNode; onCancel: () => void }) {
  const { lang } = useLang();
  const t = useT();
  const [approved, setApproved] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const form = event.currentTarget;
    const password = String(new FormData(form).get("master") ?? "");
    form.reset();
    setPending(true);
    setError("");
    try {
      await verifyMaster(password);
      setApproved(true);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setPending(false);
    }
  }
  if (approved) return children;
  return (
    <form className="grid gap-5" onSubmit={submit} aria-busy={pending}>
      <DialogHeader>
        <DialogTitle>{lang === "fr" ? "Confirmer votre identité" : "Confirm your identity"}</DialogTitle>
        <DialogDescription>
          {lang === "fr"
            ? "Saisissez votre mot de passe principal pour ouvrir cet élément."
            : "Enter your master password to open this item."}
        </DialogDescription>
      </DialogHeader>
      <div className="grid gap-2">
        <Label htmlFor="reprompt-password">{t.common.masterPassword}</Label>
        <PasswordInput
          id="reprompt-password"
          name="master"
          label={t.common.masterPassword}
          required
          autoComplete="current-password"
          disabled={pending}
          aria-invalid={!!error}
          aria-describedby={error ? "reprompt-error" : undefined}
        />
        {error && (
          <p id="reprompt-error" role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t.common.cancel}
        </Button>
        <Button type="submit" disabled={pending}>
          {pending ? "…" : t.common.open}
        </Button>
      </DialogFooter>
    </form>
  );
}
