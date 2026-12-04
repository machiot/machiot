"use client";

import { Slider as SliderPrimitive } from "@base-ui/react/slider";
import type React from "react";
import { cn } from "@/lib/utils";

export function Slider({
  className,
  thumbLabel,
  ...props
}: SliderPrimitive.Root.Props & { thumbLabel?: string }): React.ReactElement {
  return (
    <SliderPrimitive.Root className={cn("data-disabled:opacity-64", className)} data-slot="slider" {...props}>
      <SliderPrimitive.Control className="flex h-5 w-full touch-none items-center select-none">
        <SliderPrimitive.Track className="relative h-1.5 w-full rounded-full bg-input" data-slot="slider-track">
          <SliderPrimitive.Indicator className="rounded-full bg-primary" data-slot="slider-indicator" />
          <SliderPrimitive.Thumb
            aria-label={thumbLabel}
            className="size-4 rounded-full border border-primary/24 bg-background shadow-sm outline-none ring-ring transition-shadow focus-visible:ring-2 focus-visible:ring-offset-1 focus-visible:ring-offset-background"
            data-slot="slider-thumb"
          />
        </SliderPrimitive.Track>
      </SliderPrimitive.Control>
    </SliderPrimitive.Root>
  );
}

export { SliderPrimitive };
