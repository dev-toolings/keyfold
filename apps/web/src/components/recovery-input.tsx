import { useState } from "react";
import { TotpCodeInput } from "@/components/totp-code-input";
import { Button } from "@/components/ui/button";
import { FieldError } from "@/components/ui/field-error";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { useLang, useT } from "@/i18n";

export function RecoveryInput({
  id,
  value,
  error,
  disabled,
  onChange,
}: {
  id: string;
  value: string;
  error?: string;
  disabled: boolean;
  onChange: (value: string) => void;
}) {
  const t = useT();
  const fr = useLang().lang === "fr";
  const [recovery, setRecovery] = useState(false);
  const label = fr ? "Code de récupération" : "Recovery code";
  const description = error ? `${id}-error` : undefined;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id} isRequired>
        {recovery ? label : t.common.twoFactorCode}
      </Label>
      {recovery ? (
        <PasswordInput
          id={id}
          label={label}
          autoComplete="off"
          disabled={disabled}
          aria-required="true"
          aria-invalid={!!error}
          aria-describedby={description}
          value={value}
          onChange={(e) => onChange(e.target.value.trim().toLowerCase())}
        />
      ) : (
        <TotpCodeInput
          id={id}
          disabled={disabled}
          invalid={!!error}
          describedBy={description}
          value={value}
          onChange={onChange}
        />
      )}
      <FieldError id={id} error={error} />
      <Button
        type="button"
        className="self-start"
        size="sm"
        variant="link"
        disabled={disabled}
        onClick={() => {
          onChange("");
          setRecovery(!recovery);
        }}
      >
        {recovery
          ? fr
            ? "Utiliser l’application d’authentification"
            : "Use the authenticator app"
          : fr
            ? "Utiliser un code de récupération"
            : "Use a recovery code"}
      </Button>
    </div>
  );
}
