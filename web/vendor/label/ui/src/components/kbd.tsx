import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

export type KbdProps = ComponentProps<"kbd">

function Kbd({ className, ...props }: KbdProps) {
  return (
    <kbd
      data-slot="kbd"
      className={cn(
        "inline-flex min-w-4.5 shrink-0 items-center justify-center gap-0.5 rounded-sm bg-foreground/7 px-1.25 py-0.75 font-sans text-2xs leading-none font-medium text-muted-foreground tabular-nums",
        className,
      )}
      {...props}
    />
  )
}

export { Kbd }
