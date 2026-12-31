import { ArrowLeft, ArrowRight, Check, KeyRound, LoaderCircle, Mail, ShieldCheck, Terminal } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { type Location, Navigate, useLocation, useNavigate } from "react-router";
import { z } from "zod";
import { AppUpdate } from "@/components/app-update";
import { DeviceUnlock } from "@/components/device-unlock";
import { RecoveryInput } from "@/components/recovery-input";
import { TotpSetup } from "@/components/totp-setup";
import { Button } from "@/components/ui/button";
import { FieldError, focusFirstInvalidField } from "@/components/ui/field-error";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Skeleton } from "@/components/ui/skeleton";
import { useLang, useT } from "@/i18n";
import { createVaultSchema, setupEmailSchema, totpCodeSchema, unlockVaultSchema } from "@/lib/form-validation";
import { errorMessage } from "@/lib/labels";
import * as vault from "@/vault";
import "./unlock.css";

const rainStreams = [
  "701A5C32E916AF42",
  "2F9C04D8B0176EA1",
  "CE0214F75B6D80A3",
  "43A6F1B805C9ED20",
  "9B7E40AC2D531F68",
  "F51C309AB4D812E7",
  "0D8E2F625CA3B419",
  "B628EC5043F1A709",
  "65DAC9140E7B2F83",
  "8A100C7ED431625F",
  "D7CF39018A56B24E",
  "1B4D8536FE20C7A9",
  "ACF81D54970E326B",
  "5369BE1C2F87D04A",
  "E37A05F29CB164D8",
  "0625FA8E3C4709BD",
  "41F79CB0E25DA386",
  "79C3BD6580A142EF",
  "C9E54A102F8D63B7",
  "37DA60F4B5C21E89",
  "E51632C9D78FA04B",
  "7481EC30A59FB26D",
  "30BC7D2F14E856A9",
  "FA902BE7584D3C16",
];

const tunnelUrl = "http://127.0.0.1:18717/personal/unlock?setup=totp";

/** First run creates the vault; later runs unlock it. Then returns to the page that sent us here. */
export function UnlockPage() {
  const t = useT();
  const location = useLocation();
  const navigate = useNavigate();
  const from = (location.state as { from?: Location } | null)?.from;
  const keepHash =
    (from?.pathname === "/personal/ai" && from.hash?.startsWith("#kf-project=")) ||
    (from?.pathname === "/personal/settings" && from.hash === "#emergency");
  const target = from ? `${from.pathname}${from.search}${keepHash ? from.hash : ""}` : "/personal/dashboard";
  const [status, setStatus] = useState<(vault.Status & { offline: boolean }) | null>(null);
  const [offerTotp, setOfferTotp] = useState(false);
  const [requiresServerAccess, setRequiresServerAccess] = useState(
    () => !vault.isLoopbackHost(window.location.hostname),
  );
  const [useInstallToken, setUseInstallToken] = useState(false);
  const [emailVerified, setEmailVerified] = useState(false);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const contentRef = useRef<HTMLDivElement>(null);
  const done = () => navigate(target, { replace: true });

  const [serverLogin, setServerLogin] = useState(false);
  const refreshStatus = useCallback(async () => {
    setRefreshing(true);
    setError("");
    try {
      const next = await vault.unlockStatus(serverLogin);
      setStatus(next);
      return next;
    } catch (err) {
      setStatus(null);
      setError(errorMessage(err));
      return null;
    } finally {
      setRefreshing(false);
    }
  }, [serverLogin]);
  useEffect(() => {
    void refreshStatus();
    const update = () => void refreshStatus();
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, [refreshStatus]);

  const first = status?.initialized === false;
  const completeFromServer =
    !status?.offline &&
    !requiresServerAccess &&
    !status?.totp &&
    new URLSearchParams(location.search).get("setup") === "totp";
  // A reload during the TOTP step of a remote setup keeps the session: finish the step first.
  const resumeTotp = !!status && !status.offline && requiresServerAccess && !status.totp && vault.isUnlocked();
  const showTotp = offerTotp || resumeTotp;
  const setupOpen = !!status && !status.offline && requiresServerAccess && (first || !status.totp);
  const emailSetup = !!status?.emailSetup;
  const showEmailGuide = setupOpen && emailSetup && !emailVerified;
  const showServerGuide = setupOpen && !emailSetup && (first ? !useInstallToken : true);
  const setupSteps = requiresServerAccess
    ? [
        emailSetup ? t.unlock.steps.verifyEmail : t.unlock.steps.serverAccess,
        t.unlock.steps.createVault,
        t.unlock.steps.protectAccess,
      ]
    : [t.unlock.steps.createVault, t.unlock.steps.protectAccess];
  const setupStep =
    showTotp || (!first && !showEmailGuide && (showServerGuide || completeFromServer || emailVerified))
      ? setupSteps.length - 1
      : showEmailGuide || showServerGuide
        ? 0
        : setupSteps.length - 2;
  const showSetup = !!status && (showTotp || first || showServerGuide || showEmailGuide || completeFromServer);
  const screen = status && `${first}/${showServerGuide}/${showEmailGuide}/${showTotp}`;
  const previousScreen = useRef(screen);
  useEffect(() => {
    if (previousScreen.current && previousScreen.current !== screen) {
      contentRef.current?.querySelector("h1")?.focus();
    }
    previousScreen.current = screen;
  }, [screen]);

  // Remote and unlocked: wait for the status, which tells whether TOTP still needs turning on.
  const waitForStatus = requiresServerAccess && !status;
  if (vault.isUnlocked() && !showTotp && !waitForStatus) return <Navigate to={target} replace />;

  return (
    <main className="unlock-layout min-h-svh bg-background">
      <title>{`${first ? t.unlock.steps.createVault : t.unlock.unlockVault} · Keyfold`}</title>
      <meta name="description" content={t.unlock.metaDescription} />
      <div className="unlock-main min-w-0">
        <div className="unlock-content" ref={contentRef}>
          <div className="unlock-brand flex items-center gap-3 font-semibold">
            <img src="/brand/logo-tile.png" alt="" width={32} height={32} className="size-8" />
            Keyfold
            <AppUpdate className="ml-auto" />
          </div>

          {showSetup && (
            <p className="unlock-step-indicator text-sm font-medium text-muted-foreground">
              {t.unlock.step(setupStep + 1, setupSteps.length)}
            </p>
          )}

          {showTotp ? (
            <section className="grid gap-5">
              <header className="unlock-heading">
                <h1 tabIndex={-1}>{t.unlock.protectTitle}</h1>
                <p>{t.unlock.protectText}</p>
              </header>
              <TotpSetup
                onDone={done}
                onSkip={completeFromServer || emailVerified || resumeTotp ? undefined : done}
                onLocked={() => {
                  // Forget the old status: create or unlock is chosen from a fresh one.
                  setStatus(null);
                  setOfferTotp(false);
                  setEmailVerified(false);
                  void refreshStatus();
                }}
              />
            </section>
          ) : showEmailGuide ? (
            <EmailSetupGuide first={first} onVerified={() => setEmailVerified(true)} />
          ) : status ? (
            <PasswordForm
              key={String(status.offline)}
              offline={status.offline}
              onServerLogin={() => setServerLogin(true)}
              first={first}
              totp={status.totp}
              emailLogin={emailSetup}
              showInstallToken={first && requiresServerAccess && useInstallToken}
              showServerGuide={showServerGuide}
              refreshing={refreshing}
              statusError={error}
              onUseInstallToken={() => setUseInstallToken(true)}
              onUseServerAccess={() => setUseInstallToken(false)}
              onInstallTokenRequired={() => {
                setRequiresServerAccess(true);
                setEmailVerified(false);
              }}
              onDone={() => (first || completeFromServer || emailVerified ? setOfferTotp(true) : done())}
              refreshStatus={refreshStatus}
            />
          ) : error ? (
            <div className="grid gap-4" role="alert">
              <header className="unlock-heading">
                <h1 tabIndex={-1}>{t.unlock.unavailable}</h1>
              </header>
              <p className="text-sm leading-relaxed text-destructive">{error}</p>
              {serverLogin && (
                <Button variant="outline" type="button" onClick={() => setServerLogin(false)}>
                  {t.offline.useLocal}
                </Button>
              )}
              <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={refreshStatus}>
                {t.common.retry}
              </Button>
            </div>
          ) : (
            <div className="grid gap-3" role="status" aria-label={t.unlock.loadingVault}>
              <Skeleton className="h-10 w-3/4" />
              <Skeleton className="h-4 w-4/5" />
              <Skeleton className="mt-3 h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          )}

          <div className="mt-6 flex items-start gap-2.5 border-t border-border pt-4 text-sm/5 text-muted-foreground">
            <ShieldCheck aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
            <p>{t.unlock.passwordStays}</p>
          </div>
        </div>
      </div>
      <aside
        aria-hidden={showSetup ? undefined : true}
        className="unlock-aside relative min-w-0 overflow-hidden"
        onPointerMove={(event) => {
          if (event.pointerType !== "mouse") return;
          const panel = event.currentTarget;
          const { left, top } = panel.getBoundingClientRect();
          panel.style.setProperty("--unlock-pointer-x", `${event.clientX - left}px`);
          panel.style.setProperty("--unlock-pointer-y", `${event.clientY - top}px`);
          panel.setAttribute("data-pointer-active", "");
        }}
        onPointerLeave={(event) => event.currentTarget.removeAttribute("data-pointer-active")}
      >
        <div aria-hidden="true" className="unlock-dot-field pointer-events-none absolute inset-0">
          <div className="unlock-rain absolute inset-0">
            {rainStreams.map((code, index) => (
              <span
                key={code}
                className="unlock-rain-stream"
                style={{
                  animationDuration: `${4900 + ((index * 733) % 4600)}ms`,
                  animationDelay: `-${(index * 971) % 7200}ms`,
                  transform: `translateY(${(index * 29) % 68}%)`,
                }}
              >
                <span className="unlock-rain-trail">
                  {code.slice(0, -1)}
                  <span className="unlock-rain-head">{code.at(-1)}</span>
                </span>
              </span>
            ))}
          </div>
        </div>
        <div aria-hidden="true" className="unlock-dot-highlight pointer-events-none absolute inset-0" />
        <div className="unlock-aside-content">
          <div className="unlock-key" aria-hidden="true">
            <KeyRound className="size-12" strokeWidth={1.4} />
          </div>
          {showSetup && (
            <ol aria-label={t.unlock.setupSteps} className="unlock-steps">
              {setupSteps.map((label, index) => (
                <li key={label} aria-current={index === setupStep ? "step" : undefined}>
                  <span aria-hidden="true" className="unlock-step-number">
                    {index < setupStep ? <Check className="size-4" /> : index + 1}
                  </span>
                  {label}
                </li>
              ))}
            </ol>
          )}
        </div>
      </aside>
    </main>
  );
}

/** Proves ownership with a code sent to the owner's email, instead of server access. */
function EmailSetupGuide({ first, onVerified }: { first: boolean; onVerified: () => void }) {
  const t = useT();
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [showFieldErrors, setShowFieldErrors] = useState(false);
  const emailCheck = setupEmailSchema.safeParse(email);
  const codeCheck = totpCodeSchema.safeParse(code);
  const emailError = showFieldErrors && !sent && !emailCheck.success ? emailCheck.error.issues[0]?.message : undefined;
  const codeError = showFieldErrors && sent && !codeCheck.success ? codeCheck.error.issues[0]?.message : undefined;

  async function run(form: HTMLFormElement, valid: boolean, action: () => Promise<void>) {
    setError("");
    if (!valid) {
      setShowFieldErrors(true);
      focusFirstInvalidField(form);
      return;
    }
    setShowFieldErrors(false);
    setBusy(true);
    try {
      await action();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  function sendCode(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    void run(e.currentTarget, emailCheck.success, async () => {
      if (emailCheck.success) await vault.requestSetupCode(emailCheck.data);
      setCode("");
      setSent(true);
    });
  }

  function checkCode(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    void run(e.currentTarget, codeCheck.success, async () => {
      if (codeCheck.success) await vault.verifySetupCode(codeCheck.data);
      onVerified();
    });
  }

  return (
    <section className="grid min-w-0 gap-5">
      <header className="unlock-heading">
        <h1 tabIndex={-1}>{t.unlock.email.title}</h1>
        <p>{first ? t.unlock.email.introCreate : t.unlock.email.introTotp}</p>
      </header>
      {sent ? (
        <form noValidate onSubmit={checkCode} className="flex flex-col gap-4">
          <p role="status" className="flex items-start gap-2.5 text-sm/6 text-muted-foreground">
            <Mail aria-hidden="true" className="mt-1 size-4 shrink-0" />
            <span className="min-w-0 [overflow-wrap:anywhere]">{t.unlock.email.sent(email.trim())}</span>
          </p>
          <div className="flex flex-col gap-2">
            <Label htmlFor="setup-code" isRequired>
              {t.unlock.email.code}
            </Label>
            <Input
              id="setup-code"
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={6}
              aria-required="true"
              aria-invalid={!!codeError}
              aria-describedby={codeError ? "setup-code-error" : undefined}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              className="font-mono tracking-[0.3em]"
            />
            <FieldError id="setup-code" error={codeError} />
          </div>
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <Button type="submit" size="sm" disabled={busy} className="self-end">
            {busy && <LoaderCircle aria-hidden="true" className="animate-spin" />}
            {busy ? t.unlock.email.checking : t.unlock.email.checkCode}
            {!busy && <ArrowRight aria-hidden="true" />}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={busy}
            className="self-start"
            onClick={() => {
              setError("");
              setSent(false);
            }}
          >
            <ArrowLeft aria-hidden="true" /> {t.unlock.email.changeAddress}
          </Button>
        </form>
      ) : (
        <form noValidate onSubmit={sendCode} className="flex flex-col gap-4">
          <div className="flex flex-col gap-2">
            <Label htmlFor="setup-email" isRequired>
              {t.unlock.email.owner}
            </Label>
            <Input
              id="setup-email"
              type="email"
              autoComplete="email"
              spellCheck={false}
              aria-required="true"
              aria-invalid={!!emailError}
              aria-describedby={emailError ? "setup-email-error" : undefined}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <FieldError id="setup-email" error={emailError} />
          </div>
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <Button type="submit" size="sm" disabled={busy} className="self-end">
            {busy && <LoaderCircle aria-hidden="true" className="animate-spin" />}
            {busy ? t.unlock.email.sending : t.unlock.email.getCode}
            {!busy && <ArrowRight aria-hidden="true" />}
          </Button>
        </form>
      )}
    </section>
  );
}

function ServerAccessGuide({
  first,
  refreshing,
  error,
  onUseInstallToken,
  refreshStatus,
}: {
  first: boolean;
  refreshing: boolean;
  error: string;
  onUseInstallToken: () => void;
  refreshStatus: () => Promise<vault.Status | null>;
}) {
  const t = useT();
  const [notReady, setNotReady] = useState(false);

  async function checkSetup() {
    setNotReady(false);
    const result = await refreshStatus();
    setNotReady(!!result && !result.totp);
  }

  return (
    <section className="grid min-w-0 gap-5">
      <header className="unlock-heading">
        <h1 tabIndex={-1}>{first ? t.unlock.server.titleCreate : t.unlock.server.titleTotp}</h1>
        <p>{first ? t.unlock.server.introCreate : t.unlock.server.introTotp}</p>
      </header>
      <div className="unlock-access grid min-w-0 gap-4 rounded-2xl border p-4 sm:p-5">
        <div className="flex items-center gap-2.5 font-medium">
          <Terminal aria-hidden="true" className="size-5 shrink-0" />
          {t.unlock.server.tunnel}
        </div>
        <ol className="grid list-decimal gap-4 pl-5 text-sm/6 text-muted-foreground">
          <li className="min-w-0">
            <p>{t.unlock.server.adapt}</p>
            <code className="mt-2 block rounded-lg border bg-background px-3 py-2 font-mono text-xs/5 text-foreground [overflow-wrap:anywhere]">
              {t.unlock.tunnelCommand}
            </code>
          </li>
          <li>{first ? t.unlock.server.keepOpenCreate : t.unlock.server.keepOpenTotp}</li>
        </ol>
        <Button asChild variant="outline" size="sm" className="w-full sm:w-fit">
          <a href={tunnelUrl} target="_blank" rel="noreferrer">
            {t.unlock.server.openLocal} <ArrowRight aria-hidden="true" />
          </a>
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {notReady && (
        <p role="status" className="text-sm text-muted-foreground">
          {first ? t.unlock.server.notCreated : t.unlock.server.totpStillOff}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant={first ? "ghost" : "outline"}
          size="sm"
          disabled={refreshing}
          onClick={checkSetup}
        >
          {refreshing && <LoaderCircle aria-hidden="true" className="animate-spin" />}
          {first ? t.unlock.server.setupDone : t.unlock.server.checkActivation}
        </Button>
        {first && (
          <Button type="button" variant="ghost" size="sm" onClick={onUseInstallToken}>
            {t.unlock.server.haveToken}
          </Button>
        )}
      </div>
    </section>
  );
}

function PasswordForm({
  offline,
  onServerLogin,
  first,
  totp,
  emailLogin,
  showInstallToken,
  showServerGuide,
  refreshing,
  statusError,
  onUseInstallToken,
  onUseServerAccess,
  onInstallTokenRequired,
  onDone,
  refreshStatus,
}: {
  offline: boolean;
  onServerLogin: () => void;
  first: boolean;
  totp: boolean;
  /** The server knows the owner's email: the login asks it, like a classic login. */
  emailLogin: boolean;
  showInstallToken: boolean;
  showServerGuide: boolean;
  refreshing: boolean;
  statusError: string;
  onUseInstallToken: () => void;
  onUseServerAccess: () => void;
  onInstallTokenRequired: () => void;
  onDone: () => void;
  refreshStatus: () => Promise<vault.Status | null>;
}) {
  const t = useT();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [installToken, setInstallToken] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [showFieldErrors, setShowFieldErrors] = useState(false);
  // Unlocking goes in two steps: the email and the master password, then the
  // TOTP code when the server asks one. The code step is skipped once the
  // identity is downloaded: a retry after a wrong password needs no new code.
  const [step, setStep] = useState<"credentials" | "code">("credentials");
  const fr = useLang().lang === "fr";
  const [verified, setVerified] = useState(false);
  const askEmail = !first && emailLogin;
  const needsCode = !first && totp && !vault.hasDownloadedIdentity();
  const showTotpCode = needsCode && step === "code";
  const validate = () =>
    first
      ? createVaultSchema.safeParse({ password, confirm, installToken })
      : unlockVaultSchema.safeParse({ password, code: showTotpCode ? code : undefined });
  const emailCheck = askEmail && step === "credentials" ? setupEmailSchema.safeParse(email) : undefined;
  const emailError =
    showFieldErrors && emailCheck && !emailCheck.success ? emailCheck.error.issues[0]?.message : undefined;
  const validation = showFieldErrors ? validate() : undefined;
  const fieldErrors =
    validation && !validation.success
      ? z.flattenError<{ password: string; confirm?: string; code?: string }>(validation.error).fieldErrors
      : undefined;
  const passwordError = fieldErrors?.password?.[0];
  const confirmError = fieldErrors?.confirm?.[0];
  const codeError = fieldErrors?.code?.[0];
  const installTokenError =
    showFieldErrors && showInstallToken && !installToken.trim() ? t.unlock.form.installTokenRequired : undefined;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    setError("");
    const result = validation ?? validate();
    if (!result.success || (emailCheck && !emailCheck.success) || (showInstallToken && !installToken.trim())) {
      setShowFieldErrors(true);
      focusFirstInvalidField(e.currentTarget);
      return;
    }
    setShowFieldErrors(false);
    if (needsCode && step === "credentials") {
      setStep("code");
      return;
    }
    setBusy(true);
    try {
      const fields = result.data;
      if ("installToken" in fields) await vault.create(fields.password, fields.installToken);
      else if (offline) await vault.unlockOffline(fields.password);
      else await vault.unlock(fields.password, fields.code, askEmail ? email.trim() : undefined);
      onDone();
    } catch (err) {
      const message = errorMessage(err);
      const needsLocalTotp = message === "Enable the second factor on the server machine first";
      if (err instanceof vault.InstallTokenError || needsLocalTotp) {
        onInstallTokenRequired();
      }
      setError(needsLocalTotp ? "" : message);
      // A wrong password or email after the download: back to them, with no new code.
      if (vault.hasDownloadedIdentity()) setStep("credentials");
      await refreshStatus();
      setBusy(false);
    }
  }

  async function authenticateKey() {
    if (busy) return;
    if (askEmail && !setupEmailSchema.safeParse(email).success) {
      setError(fr ? "Saisissez votre adresse e-mail." : "Enter your email address.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await vault.signInWithPasskey(email.trim());
      setVerified(true);
      setCode("");
      setStep("credentials");
    } catch {
      setError(
        fr
          ? "Vérification impossible. Réessayez ou utilisez un code."
          : "Verification failed. Try again or use a code.",
      );
    } finally {
      setBusy(false);
    }
  }

  if (showServerGuide) {
    return (
      <ServerAccessGuide
        first={first}
        refreshing={refreshing}
        error={statusError}
        onUseInstallToken={onUseInstallToken}
        refreshStatus={refreshStatus}
      />
    );
  }

  return (
    <section className="grid gap-5">
      <header className="unlock-heading">
        <h1 tabIndex={-1}>{first ? t.unlock.form.titleCreate : t.unlock.form.titleUnlock}</h1>
        <p>
          {offline
            ? t.offline.unlock
            : first
              ? t.unlock.form.introCreate
              : showTotpCode
                ? t.unlock.form.introCode
                : askEmail
                  ? t.unlock.form.introEmail
                  : t.unlock.form.introPassword}
        </p>
      </header>
      {offline && <DeviceUnlock busy={busy} setBusy={setBusy} onDone={onDone} />}
      <form noValidate onSubmit={submit} className="flex flex-col gap-4">
        {vault.installed && !offline && !showTotpCode && (
          <p className="text-sm text-muted-foreground">{t.offline.installed}</p>
        )}
        {showInstallToken && (
          <div className="flex flex-col gap-2">
            <Label htmlFor="install-token" isRequired>
              {t.unlock.form.installToken}
            </Label>
            <Input
              id="install-token"
              type="password"
              autoComplete="off"
              aria-required="true"
              aria-invalid={!!installTokenError}
              aria-describedby={installTokenError ? "install-token-error" : "install-token-help"}
              value={installToken}
              onChange={(e) => setInstallToken(e.target.value)}
            />
            <p id="install-token-help" className="text-sm text-muted-foreground">
              {t.unlock.form.installTokenHelp}
            </p>
            <FieldError id="install-token" error={installTokenError} />
          </div>
        )}
        {askEmail && !showTotpCode && (
          <div className="flex flex-col gap-2">
            <Label htmlFor="login-email" isRequired>
              {t.unlock.form.email}
            </Label>
            <Input
              id="login-email"
              type="email"
              name="email"
              autoComplete="username"
              aria-required="true"
              aria-invalid={!!emailError}
              aria-describedby={emailError ? "login-email-error" : undefined}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <FieldError id="login-email" error={emailError} />
          </div>
        )}
        <div className={showTotpCode ? "hidden" : "flex flex-col gap-2"}>
          <Label htmlFor="password" isRequired>
            {t.common.masterPassword}
          </Label>
          <PasswordInput
            id="password"
            label={t.unlock.form.masterPasswordSecret}
            variant="compact"
            autoComplete={first ? "new-password" : "current-password"}
            aria-required="true"
            aria-invalid={!!passwordError}
            aria-describedby={passwordError ? "password-error" : first ? "password-help" : undefined}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          {first && (
            <p id="password-help" className="text-sm text-muted-foreground">
              {t.unlock.form.minLength(vault.MIN_MASTER_PASSWORD_LENGTH)}
            </p>
          )}
          <FieldError id="password" error={passwordError} />
        </div>
        {first && (
          <div className="flex flex-col gap-2">
            <Label htmlFor="confirm" isRequired>
              {t.unlock.form.confirm}
            </Label>
            <PasswordInput
              id="confirm"
              label={t.unlock.form.confirmSecret}
              variant="compact"
              autoComplete="new-password"
              aria-required="true"
              aria-invalid={!!confirmError}
              aria-describedby={confirmError ? "confirm-error" : undefined}
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
            />
            <FieldError id="confirm" error={confirmError} />
          </div>
        )}
        {showTotpCode && <RecoveryInput id="code" value={code} error={codeError} disabled={busy} onChange={setCode} />}
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <Button type="submit" size="sm" disabled={busy} className="self-end">
          {busy && <LoaderCircle aria-hidden="true" className="animate-spin" />}
          {busy
            ? first
              ? t.unlock.form.creating
              : t.unlock.form.decrypting
            : first
              ? t.unlock.steps.createVault
              : needsCode && step === "credentials"
                ? t.unlock.form.next
                : t.unlock.form.unlock}
          {!busy && <ArrowRight aria-hidden="true" />}
        </Button>
        {needsCode &&
          location.protocol === "https:" &&
          typeof PublicKeyCredential !== "undefined" &&
          typeof PublicKeyCredential.parseRequestOptionsFromJSON === "function" && (
            <Button type="button" variant="outline" disabled={busy} onClick={authenticateKey}>
              {fr ? "Utiliser une clé d’accès ou de sécurité" : "Use a passkey or security key"}
            </Button>
          )}
        {verified && (
          <p role="status" className="text-sm text-muted-foreground">
            {fr
              ? "Clé vérifiée. Le mot de passe principal reste nécessaire pour déchiffrer le coffre."
              : "Key verified. Enter your master password to decrypt the vault."}
          </p>
        )}
        {offline && (
          <Button type="button" variant="ghost" size="sm" disabled={busy || refreshing} onClick={onServerLogin}>
            {t.offline.serverLogin}
          </Button>
        )}
        {showTotpCode && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={busy}
            className="self-start"
            onClick={() => {
              setError("");
              setStep("credentials");
            }}
          >
            <ArrowLeft aria-hidden="true" /> {t.unlock.form.editCredentials}
          </Button>
        )}
        {showInstallToken && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={busy}
            className="self-start"
            onClick={onUseServerAccess}
          >
            <ArrowLeft aria-hidden="true" /> {t.unlock.form.backToLocal}
          </Button>
        )}
      </form>
    </section>
  );
}
