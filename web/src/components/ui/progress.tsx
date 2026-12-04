import type React from "react";
import { cn } from "@/lib/utils";

/**
 * Progress is a thin bar with a label above, as on the EEPROM card. Without max (or max 0) the size is
 * unknown, and a segment slides instead. detail sits on the right of the label, say "12.0 of 30.0 MB".
 */
export function Progress({
  label,
  value = 0,
  max,
  detail,
  failed,
  className,
}: {
  label: string;
  value?: number;
  max?: number;
  detail?: React.ReactNode;
  failed?: boolean;
  className?: string;
}): React.ReactElement {
  const known = !!max && max > 0;
  const pct = known ? Math.min(100, (value / max) * 100) : 0;
  return (
    <div className={cn("grid gap-1", className)}>
      <div className="flex justify-between gap-2 text-muted-foreground text-xs">
        <span>{label}</span>
        {detail !== undefined ? <span className="tabular-nums">{detail}</span> : known && <span className="tabular-nums">{Math.floor(pct)}%</span>}
      </div>
      <div
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={known ? max : undefined}
        aria-valuenow={known ? value : undefined}
        className="h-1.5 overflow-hidden rounded-full bg-muted"
      >
        <div
          className={cn(
            "h-full rounded-full",
            failed ? "bg-destructive" : "bg-primary",
            known && "w-full transition-transform duration-300 ease-[cubic-bezier(0.22,1,0.36,1)]",
            !known && "w-1/3 animate-progress motion-reduce:w-full motion-reduce:animate-none motion-reduce:opacity-40",
          )}
          // Slide a full-width fill instead of animating width, which reflows on every frame.
          style={known ? { transform: `translateX(${pct - 100}%)` } : undefined}
        />
      </div>
    </div>
  );
}
