import { generateUsername } from "@keyfold/vault-core";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLang, useT } from "@/i18n";

export function UsernameGenerator({ onAccept }: { onAccept: (username: string) => void }) {
  const { lang } = useLang(),
    { common } = useT(),
    fr = lang === "fr";
  const [open, setOpen] = useState(false),
    [candidate, setCandidate] = useState(""),
    [email, setEmail] = useState("");
  const [error, setError] = useState(false);
  const id = useId(),
    title = fr ? "Générer un identifiant" : "Generate a username";
  function generate() {
    try {
      setCandidate(generateUsername(12, email.trim() || undefined));
      setError(false);
    } catch {
      setCandidate("");
      setError(true);
    }
  }
  function toggle(next: boolean) {
    setOpen(next);
    setCandidate(next ? generateUsername() : "");
    setEmail("");
    setError(false);
  }
  return (
    <Dialog open={open} onOpenChange={toggle}>
      <DialogTrigger asChild>
        <Button type="button" variant="outline" size="sm">
          {title}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {fr
              ? "Génération locale. Renseignez une adresse pour ajouter un suffixe avec + si votre messagerie le permet."
              : "Generated locally. Enter an address to add a + suffix if your email provider supports it."}
          </DialogDescription>
        </DialogHeader>
        <Label htmlFor={id}>{fr ? "Adresse de base (facultative)" : "Base email (optional)"}</Label>
        <Input
          id={id}
          type="email"
          autoComplete="off"
          value={email}
          onChange={(event) => {
            setEmail(event.target.value);
            setCandidate("");
            setError(false);
          }}
          onKeyDown={(event) => {
            if (event.key === "Enter") {
              event.preventDefault();
              generate();
            }
          }}
        />
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {fr ? "Utilisez une adresse simple sans suffixe +." : "Use a simple address without a + suffix."}
          </p>
        )}
        <output className="break-all font-mono">{candidate}</output>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => toggle(false)}>
            {common.cancel}
          </Button>
          <Button type="button" variant="outline" onClick={generate}>
            {fr ? "Générer" : "Generate"}
          </Button>
          <Button
            type="button"
            disabled={!candidate}
            onClick={() => {
              onAccept(candidate);
              toggle(false);
            }}
          >
            {fr ? "Utiliser" : "Use username"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
