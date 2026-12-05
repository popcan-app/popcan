import { Tooltip as TooltipPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { popover } from "../lib/overlay"
import { cn } from "../lib/utils"
import { Kbd } from "./kbd"

export interface TooltipProps extends Omit<ComponentProps<typeof TooltipPrimitive.Root>, "children"> {
  content: ReactNode
  shortcut?: string
  side?: ComponentProps<typeof TooltipPrimitive.Content>["side"]
  align?: ComponentProps<typeof TooltipPrimitive.Content>["align"]
  delayDuration?: number
  className?: string
  children: ReactNode
}

function Tooltip({
  content,
  shortcut,
  side = "top",
  align = "center",
  delayDuration = 500,
  className,
  children,
  ...props
}: TooltipProps) {
  return (
    <TooltipPrimitive.Provider delayDuration={delayDuration} skipDelayDuration={300}>
      <TooltipPrimitive.Root {...props}>
        <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
        <TooltipPrimitive.Portal>
          <TooltipPrimitive.Content
            data-slot="tooltip"
            side={side}
            align={align}
            sideOffset={6}
            collisionPadding={8}
            className={cn(
              popover,
              "flex max-w-64 items-center gap-2 rounded-md px-2 py-1 text-xs [overflow-wrap:anywhere] origin-(--radix-tooltip-content-transform-origin)",
              className,
            )}
          >
            <span className="min-w-0">{content}</span>
            {shortcut && <Kbd>{shortcut}</Kbd>}
          </TooltipPrimitive.Content>
        </TooltipPrimitive.Portal>
      </TooltipPrimitive.Root>
    </TooltipPrimitive.Provider>
  )
}

export { Tooltip }
