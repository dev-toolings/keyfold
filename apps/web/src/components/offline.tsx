import { RefreshCw, WifiOff } from "lucide-react";
import { useState } from "react";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { useT } from "@/i18n";
import { errorMessage, formatDate } from "@/lib/labels";
import * as vault from "@/vault";
import { useVault } from "@/vault-context";

function CopyReadiness() {
  const { device, loading } = useVault();
  const { offline: text } = useT();
  return (
    <div className="grid gap-1 text-sm" role="status">
      <strong>{text.readiness[vault.copyStatus(device)]}</strong>
      {device.syncedAt !== undefined && (
        <span>{text.lastSync(formatDate(new Date(device.syncedAt).toISOString()))}</span>
      )}
      {device.count !== undefined ? (
        <span>{text.count(device.count)}</span>
      ) : (
        loading && <Skeleton className="h-5 w-32" />
      )}
    </div>
  );
}

function ConfirmRemoval({
  discard = false,
  disabled,
  onConfirm,
}: {
  discard?: boolean;
  disabled: boolean;
  onConfirm: () => void;
}) {
  const { offline: text, common } = useT();
  const action = discard ? text.discard : text.disable;
  const [open, setOpen] = useState(false);
  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      <AlertDialogTrigger asChild>
        <Button type="button" variant="destructive" disabled={disabled}>
          {action}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{discard ? text.discardTitle : text.remove}</AlertDialogTitle>
          <AlertDialogDescription>{discard ? text.discardDetail : text.removeDetail}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{common.cancel}</AlertDialogCancel>
          <Button
            type="button"
            variant="destructive"
            onClick={() => {
              setOpen(false);
              onConfirm();
            }}
          >
            {action}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function OfflineCard() {
  const { device, synchronize, loading, checkingConnection } = useVault();
  const { offline: text, common } = useT();
  const notify = useToast();
  const [hours, setHours] = useState<vault.OfflineHours>(device.hours ?? 0);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const waiting = loading || checkingConnection;
  const showSettings = !device.offline || checkingConnection;
  const disabled = busy || waiting;

  async function configure(duration: vault.OfflineHours | null) {
    if (disabled || device.pending || (duration !== null && device.offline)) return;
    setBusy(true);
    setError("");
    try {
      if (duration !== null && !(await navigator.serviceWorker?.getRegistration())?.active)
        throw new Error(text.unsupported);
      await vault.configureOffline(duration, password);
      notify("success", duration !== null ? text.enabled : text.disabled);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setPassword("");
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{text.title}</CardTitle>
        <CardDescription>{text.details}</CardDescription>
        <CardDescription>{text.risk}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          className="grid gap-4"
          aria-busy={disabled}
          onSubmit={(event) => {
            event.preventDefault();
            void configure(hours);
          }}
        >
          <CopyReadiness />
          {device.hours === 0 && (
            <p role="status" className="text-sm">
              {text.permanent}
            </p>
          )}
          {device.expires > 0 && (
            <p role="status" className="text-sm">
              {text.until(formatDate(new Date(device.expires).toISOString()))}
            </p>
          )}
          {showSettings && (
            <>
              <div className="grid gap-2">
                <Label id="offline-duration">{text.duration}</Label>
                <RadioGroup
                  aria-labelledby="offline-duration"
                  className="flex flex-wrap gap-4"
                  disabled={disabled}
                  value={String(hours)}
                  onValueChange={(v) => setHours(Number(v) as vault.OfflineHours)}
                >
                  {vault.offlineHours.map((n) => (
                    <div className="flex items-center gap-2" key={n}>
                      <RadioGroupItem value={String(n)} id={`offline-${n}`} />
                      <Label htmlFor={`offline-${n}`}>{text.hours(n)}</Label>
                    </div>
                  ))}
                </RadioGroup>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="offline-password" isRequired>
                  {common.masterPassword}
                </Label>
                <PasswordInput
                  id="offline-password"
                  name="offline-password"
                  label={common.masterPassword}
                  autoComplete="current-password"
                  value={password}
                  required
                  disabled={disabled}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </div>
            </>
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            {showSettings && (
              <Button type="submit" disabled={disabled || !!device.pending}>
                {busy ? common.loading : device.hours !== undefined ? text.update : text.enable}
              </Button>
            )}
            {device.hours !== undefined && showSettings && (
              <Button
                type="button"
                disabled={disabled}
                variant="outline"
                onClick={() => {
                  setBusy(true);
                  void synchronize().finally(() => setBusy(false));
                }}
              >
                {text.sync}
              </Button>
            )}
            {device.hours !== undefined && (
              <ConfirmRemoval disabled={disabled || !!device.pending} onConfirm={() => void configure(null)} />
            )}
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

export function OfflineNotice() {
  const { device, synchronize, checkingConnection, hasListing } = useVault();
  const { offline: text, common } = useT();
  const [busy, setBusy] = useState(false);
  if (device.storageError)
    return (
      <p role="alert" className="rounded-md border px-3 py-2 text-sm text-destructive">
        {text.unsupported}
      </p>
    );
  if (checkingConnection || (!device.offline && !device.pending)) return null;
  return (
    <div className="grid gap-3 rounded-md border px-3 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        {device.offline && hasListing && <WifiOff aria-hidden="true" className="size-4" />}
        <div role="status" className="flex-1 basis-56">
          {device.offline && !hasListing && <p>{text.unsupported}</p>}
          {device.offline && hasListing && (
            <p>
              {text.disconnected} {device.expires > 0 && text.until(formatDate(new Date(device.expires).toISOString()))}
            </p>
          )}
          {device.offline && hasListing && <CopyReadiness />}
          {device.pending > 0 && <p>{text.pending(device.pending)}</p>}
        </div>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => {
            setBusy(true);
            void synchronize().finally(() => setBusy(false));
          }}
        >
          <RefreshCw aria-hidden="true" />
          {busy ? common.loading : text.sync}
        </Button>
      </div>
      {!device.offline && device.conflicts.map((change) => <OfflineConflict key={change.etag} {...change} />)}
    </div>
  );
}

function OfflineConflict({ id, etag, name }: vault.OfflineState["conflicts"][number]) {
  const { synchronize } = useVault();
  const { offline: text, common } = useT();
  const [next, setNext] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function resolve(value: string | null) {
    setBusy(true);
    setError("");
    try {
      await vault.resolveOffline(id, etag, value);
      await synchronize();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <form
      className="grid min-w-0 gap-2 border-t pt-3"
      aria-busy={busy}
      onSubmit={(e) => {
        e.preventDefault();
        void resolve(next);
      }}
    >
      <p className="wrap-anywhere">{text.conflict(name)}</p>
      <Label htmlFor={`copy-${id}`}>{text.newName}</Label>
      <div className="flex flex-wrap gap-2">
        <Input
          id={`copy-${id}`}
          className="min-w-0 flex-1 basis-48"
          autoComplete="off"
          required
          disabled={busy}
          value={next}
          onChange={(e) => setNext(e.target.value)}
        />
        <Button type="submit" disabled={busy}>
          {busy ? common.loading : text.keep}
        </Button>
        <ConfirmRemoval discard disabled={busy} onConfirm={() => void resolve(null)} />
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
    </form>
  );
}
