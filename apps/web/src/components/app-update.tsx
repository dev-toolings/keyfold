import { CircleArrowUp, LoaderCircle } from "lucide-react";
import { useState } from "react";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { applyUpdate, isWriting, useUpdateReady } from "@/lib/app-update";

/** Installed app only: offers the version that is downloaded and ready. Shows nothing otherwise. */
export function AppUpdate({ className }: { className?: string }) {
  const t = useT();
  const ready = useUpdateReady();
  const [open, setOpen] = useState(false);
  const [losesText, setLosesText] = useState(false);
  const [busy, setBusy] = useState(false);
  if (!ready) return null;

  return (
    <div role="status" className={className}>
      <Button
        type="button"
        size="sm"
        aria-haspopup="dialog"
        onClick={() => {
          setLosesText(isWriting());
          setOpen(true);
        }}
      >
        <CircleArrowUp aria-hidden="true" />
        {t.update.short}
      </Button>
      <AlertDialog open={open} onOpenChange={(next) => !busy && setOpen(next)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t.update.ready}</AlertDialogTitle>
            <AlertDialogDescription>
              {t.update.detail}
              {losesText && ` ${t.update.textLost}`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{t.common.later}</AlertDialogCancel>
            <Button
              type="button"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                applyUpdate();
              }}
            >
              {busy && <LoaderCircle aria-hidden="true" className="animate-spin motion-reduce:animate-none" />}
              {busy ? t.update.running : t.update.action}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
