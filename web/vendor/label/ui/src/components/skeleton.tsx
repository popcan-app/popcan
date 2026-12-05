import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

export type SkeletonProps = Omit<ComponentProps<"div">, "children">

function Skeleton({ className, ...props }: SkeletonProps) {
  return (
    <div
      data-slot="skeleton"
      aria-hidden
      className={cn("h-4 min-w-0 rounded-sm bg-muted motion-safe:animate-pulse", className)}
      {...props}
    />
  )
}

export { Skeleton }
