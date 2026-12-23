import { LoaderCircle, QrCode } from "lucide-react";
import { type FormEvent, useState } from "react";
import { TotpCodeInput } from "@/components/totp-code-input";
import { Button } from "@/components/ui/button";
import { FieldError, focusFirstInvalidField } from "@/components/ui/field-error";
import { Label } from "@/components/ui/label";
import { useToast } from "@/components/ui/toast";
import { useT } from "@/i18n";
import { totpCodeSchema } from "@/lib/form-validation";
import { errorMessage } from "@/lib/labels";
import * as vault from "@/vault";

type TotpSetupProps = { onDone: () => void; onSkip?: () => void; onLocked?: () => void };

/**
 * Turns TOTP on: shows a QR code, then waits for a first valid code. Used at onboarding and in the settings.
 * onLocked: the session expired on the way, so the caller can send the user back to unlocking.
 */
export function TotpSetup({ onDone, onSkip, onLocked }: TotpSetupProps) {
  const t = useT();
  const notify = useToast();
  const [setup, setSetup] = useState<vault.TotpSetup | null>(null);
  const [busy, setBusy] = useState(false);

  async function start() {
    setBusy(true);
    try {
      setSetup(await vault.totpSetup());
    } catch (err) {
      notify("error", errorMessage(err));
      if (err instanceof vault.LockedError) onLocked?.();
    } finally {
      setBusy(false);
    }
  }

  if (!setup) {
    return (
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-foreground">{t.totp.intro}</p>
        <div className="flex flex-wrap justify-end gap-2">
          {onSkip && (
            <Button type="button" variant="ghost" onClick={onSkip}>
              {t.common.later}
            </Button>
          )}
          <Button type="button" onClick={start} disabled={busy}>
            {busy ? <LoaderCircle className="animate-spin" /> : <QrCode />}
            {t.totp.showQr}
          </Button>
        </div>
      </div>
    );
  }

  return <ConfirmCode setup={setup} onDone={onDone} onSkip={onSkip} onLocked={onLocked} />;
}

function ConfirmCode({ setup, onDone, onSkip, onLocked }: TotpSetupProps & { setup: vault.TotpSetup }) {
  const t = useT();
  const notify = useToast();
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const result = totpCodeSchema.safeParse(code);
    if (!result.success) {
      setError(result.error.issues[0].message);
      focusFirstInvalidField(e.currentTarget);
      notify("error", t.common.fixTwoFactorCode);
      return;
    }
    setBusy(true);
    setError("");
    try {
      await vault.totpEnable(result.data);
      notify("success", t.totp.enabled);
      onDone();
    } catch (err) {
      notify("error", errorMessage(err));
      if (err instanceof vault.LockedError) onLocked?.();
    } finally {
      setBusy(false);
    }
  }

  return (
    <form noValidate onSubmit={submit} className="flex flex-col gap-4">
      <img src={setup.qr} alt={t.totp.qrAlt} className="size-44 self-center rounded-lg border bg-white p-2" />
      <details className="text-xs text-muted-foreground">
        <summary className="cursor-pointer">{t.totp.manualEntry}</summary>
        <code className="mt-2 block font-mono break-all select-all">{setup.secret}</code>
      </details>
      <div className="flex flex-col gap-2">
        <Label htmlFor="totp-confirm" isRequired>
          {t.totp.appCode}
        </Label>
        <TotpCodeInput
          id="totp-confirm"
          disabled={busy}
          invalid={!!error}
          describedBy={error ? "totp-confirm-error" : undefined}
          value={code}
          onChange={(value) => {
            setCode(value);
            setError("");
          }}
        />
        <FieldError id="totp-confirm" error={error} />
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {onSkip && (
          <Button type="button" variant="ghost" onClick={onSkip}>
            {t.common.later}
          </Button>
        )}
        <Button type="submit" disabled={busy}>
          {busy && <LoaderCircle className="animate-spin" />}
          {t.totp.enable}
        </Button>
      </div>
    </form>
  );
}
