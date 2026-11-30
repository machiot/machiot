import { ChevronsUpDownIcon } from "lucide-react";
import type React from "react";
import { cn } from "@/lib/utils";

// COSS has no native select; this one wears the COSS Input frame and keeps <select>
// (keyboard, mobile pickers and user.selectOptions in tests all just work).
export function NativeSelect({
  className,
  ...props
}: React.ComponentProps<"select">): React.ReactElement {
  return (
    <span
      className={cn(
        "relative inline-flex min-w-36 rounded-lg border border-input bg-background not-dark:bg-clip-padding text-base shadow-xs/5 ring-ring/24 transition-shadow has-focus-visible:border-ring has-focus-visible:ring-[3px] has-disabled:opacity-64 sm:text-sm dark:bg-input/32",
        className,
      )}
      data-slot="native-select-control"
    >
      <select
        className="h-8.5 w-full min-w-0 appearance-none rounded-[inherit] bg-transparent ps-[calc(--spacing(3)-1px)] pe-8 text-foreground outline-none sm:h-7.5"
        data-slot="native-select"
        {...props}
      />
      <ChevronsUpDownIcon aria-hidden="true" className="pointer-events-none absolute end-2 top-1/2 size-4 -translate-y-1/2 opacity-72" />
    </span>
  );
}
