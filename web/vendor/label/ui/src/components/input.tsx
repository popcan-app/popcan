import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export interface InputProps extends ComponentProps<"input"> {
  start?: ReactNode
  end?: ReactNode
  variant?: "default" | "search"
}

const variants = {
  default: cn(
    "min-h-8 rounded-md-plus border border-control bg-hover inset-ring inset-ring-transparent transition-[background-color,box-shadow] duration-150",
    "not-has-disabled:hover:bg-selected focus-within:bg-surface! focus-within:inset-ring-ring focus-within:ring-3 focus-within:ring-primary-soft",
    "has-aria-invalid:border-danger has-aria-invalid:inset-ring-danger has-aria-invalid:focus-within:ring-danger-soft",
  ),
  search: cn(
    "min-h-7 rounded-md border border-control bg-surface-2 focus-within:ring-2 focus-within:ring-ring",
    "has-aria-invalid:ring-2 has-aria-invalid:ring-danger",
  ),
} as const

function Input({ className, start, end, variant = "default", ...props }: InputProps) {
  const { labelId: _labelId, ...field } = useFieldControl(props)
  return (
    <span
      data-slot="input"
      data-variant={variant}
      className={cn("flex w-full min-w-0 items-center text-sm has-disabled:opacity-45", variants[variant], className)}
    >
      {start && (
        <span
          data-slot="input-start"
          className={cn(
            "flex shrink-0 items-center text-muted-foreground",
            variant === "search" ? "ps-2 [&_svg]:size-3.5" : "ps-2.5 [&_svg]:size-4",
          )}
        >
          {start}
        </span>
      )}
      <input
        data-slot="input-control"
        dir="auto"
        {...props}
        {...field}
        className={cn(
          "min-w-0 flex-1 self-stretch bg-transparent outline-hidden placeholder:text-muted-foreground",
          variant === "search" ? "min-h-7 px-2" : "min-h-8 px-2.5",
          start && "ps-1.5",
          end && "pe-1",
        )}
      />
      {end && (
        <span data-slot="input-end" className="flex shrink-0 items-center pe-1 text-muted-foreground [&_svg]:size-4">
          {end}
        </span>
      )}
    </span>
  )
}

export { Input }
