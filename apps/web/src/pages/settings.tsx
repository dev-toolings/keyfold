import { LoaderCircle, ShieldCheck, ShieldOff } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { z } from "zod";
import { OfflineCard } from "@/components/offline";
import { Badge } from "@/components/reui/badge";
import { TotpCodeInput } from "@/components/totp-code-input";
import { TotpSetup } from "@/components/totp-setup";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { FieldError, focusFirstInvalidField } from "@/components/ui/field-error";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { t as catalog, useLang, useT } from "@/i18n";
import { newMasterPasswordSchema, totpCodeSchema } from "@/lib/form-validation";
import { errorMessage } from "@/lib/labels";
import { hibpEnabled, LANGS, setHibpEnabled } from "@/lib/preferences";
import * as vault from "@/vault";
import { useVault } from "@/vault-context";

const passwordSchema = z
  .object({
    current: z.string().min(1, { error: () => catalog().settings.currentRequired }),
    next: newMasterPasswordSchema,
    confirm: z.string().min(1, { error: () => catalog().settings.confirmNewRequired }),
    code: totpCodeSchema.optional(),
  })
  .refine(({ next, confirm }) => next === confirm, {
    path: ["confirm"],
    error: () => catalog().settings.newMismatch,
  });

/** Master password, TOTP, known breaches and language. Reached from the bottom of the sidebar. */
export function SettingsPage() {
  const { device, loading } = useVault();
  const [totp, setTotp] = useState<boolean | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (loading || device.offline) return;
    vault
      .status()
      .then((s) => {
        setTotp(s.totp);
        setError("");
      })
      .catch((e) => setError(errorMessage(e)));
  }, [loading, device.offline]);

  return (
    <div className="mx-auto container flex max-w-2xl flex-col gap-4">
      {!loading && <OfflineCard key={device.hours ?? "off"} />}
      {!device.offline && error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {device.offline || error ? null : totp === null ? (
        <div className="grid gap-4">
          <Skeleton className="h-56" />
          <Skeleton className="h-40" />
        </div>
      ) : (
        <div className="grid gap-4">
          <PasswordCard totp={totp} />
          <TotpCard totp={totp} onChange={setTotp} />
          <HibpCard />
          <LanguageCard />
        </div>
      )}
    </div>
  );
}

function CodeField({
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
  onChange: (v: string) => void;
}) {
  const t = useT();
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id} isRequired>
        {t.common.twoFactorCode}
      </Label>
      <TotpCodeInput
        id={id}
        disabled={disabled}
        invalid={!!error}
        describedBy={error ? `${id}-error` : undefined}
        value={value}
        onChange={onChange}
      />
      <FieldError id={id} error={error} />
    </div>
  );
}

function PasswordCard({ totp }: { totp: boolean }) {
  const t = useT();
  const notify = useToast();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<Partial<Record<keyof z.input<typeof passwordSchema>, string[]>>>({});

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const result = passwordSchema.safeParse({ current, next, confirm, code: totp ? code : undefined });
    if (!result.success) {
      setFieldErrors(z.flattenError(result.error).fieldErrors);
      focusFirstInvalidField(e.currentTarget);
      notify("error", t.settings.fixFields);
      return;
    }
    setFieldErrors({});
    setBusy(true);
    try {
      await vault.changePassword(result.data.current, result.data.next, result.data.code);
      setCurrent("");
      setNext("");
      setConfirm("");
      setCode("");
      notify("success", t.settings.passwordChanged);
    } catch (err) {
      notify("error", errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.common.masterPassword}</CardTitle>
        <CardDescription>{t.settings.passwordText}</CardDescription>
      </CardHeader>
      <CardContent>
        <form noValidate onSubmit={submit} className="flex flex-col gap-4">
          <div className="flex flex-col gap-2">
            <Label htmlFor="current" isRequired>
              {t.settings.current}
            </Label>
            <PasswordInput
              id="current"
              label={t.settings.currentSecret}
              autoComplete="current-password"
              aria-required="true"
              disabled={busy}
              aria-invalid={!!fieldErrors.current}
              aria-describedby={fieldErrors.current ? "current-error" : undefined}
              value={current}
              onChange={(e) => {
                setCurrent(e.target.value);
                setFieldErrors((errors) => ({ ...errors, current: undefined }));
              }}
            />
            <FieldError id="current" error={fieldErrors.current?.[0]} />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor="next" isRequired>
                {t.settings.next}
              </Label>
              <PasswordInput
                id="next"
                label={t.settings.nextSecret}
                autoComplete="new-password"
                aria-required="true"
                disabled={busy}
                aria-invalid={!!fieldErrors.next}
                aria-describedby={fieldErrors.next ? "next-hint next-error" : "next-hint"}
                value={next}
                onChange={(e) => {
                  setNext(e.target.value);
                  setFieldErrors((errors) => ({ ...errors, next: undefined, confirm: undefined }));
                }}
              />
              <FieldError id="next" error={fieldErrors.next?.[0]} />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="next-confirm" isRequired>
                {t.settings.confirmation}
              </Label>
              <PasswordInput
                id="next-confirm"
                label={t.settings.confirmationSecret}
                autoComplete="new-password"
                aria-required="true"
                disabled={busy}
                aria-invalid={!!fieldErrors.confirm}
                aria-describedby={fieldErrors.confirm ? "next-confirm-error" : undefined}
                value={confirm}
                onChange={(e) => {
                  setConfirm(e.target.value);
                  setFieldErrors((errors) => ({ ...errors, confirm: undefined }));
                }}
              />
              <FieldError id="next-confirm" error={fieldErrors.confirm?.[0]} />
            </div>
          </div>
          <p id="next-hint" className="text-xs text-muted-foreground">
            {t.settings.minLength(vault.MIN_MASTER_PASSWORD_LENGTH)}
          </p>
          {totp && (
            <CodeField
              id="password-code"
              value={code}
              error={fieldErrors.code?.[0]}
              disabled={busy}
              onChange={(value) => {
                setCode(value);
                setFieldErrors((errors) => ({ ...errors, code: undefined }));
              }}
            />
          )}
          <Button type="submit" disabled={busy} className="self-end">
            {busy && <LoaderCircle className="animate-spin" />}
            {t.settings.changePassword}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}

function TotpCard({ totp, onChange }: { totp: boolean; onChange: (enabled: boolean) => void }) {
  const t = useT();
  const notify = useToast();
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function disable(e: FormEvent<HTMLFormElement>) {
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
      await vault.totpDisable(result.data);
      setCode("");
      notify("success", t.settings.totpDisabled);
      onChange(false);
    } catch (err) {
      notify("error", errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between gap-3">
          <CardTitle>{t.common.twoFactor}</CardTitle>
          {totp ? (
            <Badge variant="success-light">
              <ShieldCheck />
              {t.common.on}
            </Badge>
          ) : (
            <Badge variant="outline">
              <ShieldOff />
              {t.common.off}
            </Badge>
          )}
        </div>
        <CardDescription>{t.settings.totpText}</CardDescription>
      </CardHeader>
      <CardContent>
        {totp ? (
          <form noValidate onSubmit={disable} className="flex flex-col gap-4">
            <CodeField
              id="disable-code"
              value={code}
              error={error}
              disabled={busy}
              onChange={(value) => {
                setCode(value);
                setError("");
              }}
            />
            <Button type="submit" variant="destructive" disabled={busy} className="self-end">
              {busy && <LoaderCircle className="animate-spin" />}
              {t.settings.disable}
            </Button>
          </form>
        ) : (
          <TotpSetup onDone={() => onChange(true)} />
        )}
      </CardContent>
    </Card>
  );
}

/** Opt-in check of passwords against Have I Been Pwned, off by default. */
function HibpCard() {
  const t = useT();
  const [on, setOn] = useState(hibpEnabled);
  const notify = useToast();
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t.settings.hibpTitle}</CardTitle>
        <CardDescription>{t.settings.hibpText}</CardDescription>
      </CardHeader>
      <CardContent>
        <div className="flex items-center gap-2">
          <Checkbox
            id="hibp-enabled"
            checked={on}
            onCheckedChange={(checked) => {
              const enabled = checked === true;
              try {
                setHibpEnabled(enabled);
                setOn(enabled);
                notify("success", enabled ? t.settings.hibpOn : t.settings.hibpOff);
              } catch {
                notify("error", t.settings.hibpSaveFailed);
              }
            }}
          />
          <Label htmlFor="hibp-enabled" className="cursor-pointer py-2">
            {t.settings.hibpAllow}
          </Label>
        </div>
      </CardContent>
    </Card>
  );
}

/** Language of the interface: the choice applies at once and is kept in the browser. */
function LanguageCard() {
  const t = useT();
  const { lang, setLang } = useLang();
  const notify = useToast();
  return (
    <Card>
      <CardHeader>
        <CardTitle id="language-title">{t.settings.language}</CardTitle>
        <CardDescription>{t.settings.languageText}</CardDescription>
      </CardHeader>
      <CardContent>
        <RadioGroup
          aria-labelledby="language-title"
          className="gap-0"
          value={lang}
          onValueChange={(value) => {
            const next = LANGS.find((known) => known === value);
            if (!next) return;
            try {
              setLang(next);
            } catch {
              // The language already changed: the message is read in the new one.
              notify("error", catalog().settings.languageSaveFailed);
            }
          }}
        >
          {LANGS.map((option) => (
            <div key={option} className="flex items-center gap-2">
              <RadioGroupItem id={`language-${option}`} value={option} />
              <Label htmlFor={`language-${option}`} lang={option} className="cursor-pointer py-2">
                {t.languages[option]}
              </Label>
            </div>
          ))}
        </RadioGroup>
      </CardContent>
    </Card>
  );
}
