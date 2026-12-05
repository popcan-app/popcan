import { Separator as SeparatorPrimitive } from "radix-ui"
import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

export type SeparatorProps = ComponentProps<typeof SeparatorPrimitive.Root>

function Separator({ className, orientation = "horizontal", decorative = true, ...props }: SeparatorProps) {
  return (
    <SeparatorPrimitive.Root
      data-slot="separator"
      orientation={orientation}
      decorative={decorative}
      className={cn(
        "shrink-0 bg-border data-[orientation=horizontal]:h-px data-[orientation=horizontal]:w-full data-[orientation=vertical]:w-px data-[orientation=vertical]:self-stretch",
        className,
      )}
      {...props}
    />
  )
}

export { Separator }
