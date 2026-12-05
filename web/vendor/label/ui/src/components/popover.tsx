import { Popover as PopoverPrimitive } from "radix-ui"
import type { ComponentProps } from "react"
import { popover } from "../lib/overlay"
import { cn } from "../lib/utils"

const Popover = PopoverPrimitive.Root
const PopoverTrigger = PopoverPrimitive.Trigger
const PopoverAnchor = PopoverPrimitive.Anchor
const PopoverClose = PopoverPrimitive.Close

export type PopoverContentProps = ComponentProps<typeof PopoverPrimitive.Content>

function PopoverContent({ className, sideOffset = 6, align = "start", ...props }: PopoverContentProps) {
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        data-slot="popover"
        sideOffset={sideOffset}
        align={align}
        collisionPadding={8}
        className={cn(
          popover,
          "w-75 max-w-(--radix-popover-content-available-width) p-3 text-sm origin-(--radix-popover-content-transform-origin)",
          className,
        )}
        {...props}
      />
    </PopoverPrimitive.Portal>
  )
}

export { Popover, PopoverAnchor, PopoverClose, PopoverContent, PopoverTrigger }
