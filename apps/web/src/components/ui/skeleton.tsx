import { cn } from "cn";

function Skeleton({ className, ...props }: React.ComponentProps<"span">) {
  return (
    <span
      aria-hidden="true"
      data-slot="skeleton"
      className={cn("block rounded-md bg-foreground/10 motion-safe:animate-pulse", className)}
      {...props}
    />
  );
}

function MetricSkeleton({ label, action = false }: { label: string; action?: boolean }) {
  return (
    <div aria-hidden="true" className="flex h-full flex-col gap-2">
      <div className="flex items-center justify-between gap-2 text-sm font-medium">
        {label}
        <Skeleton className="h-4 w-10 shrink-0 rounded-full" />
      </div>
      <Skeleton className={action ? "my-1 h-7 w-12" : "h-6 w-12"} />
      <Skeleton className="h-3 w-4/5" />
      {action && <Skeleton className="mt-3 h-3 w-24" />}
    </div>
  );
}

export { MetricSkeleton, Skeleton };
