import type { ComponentProps } from "react"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export type TextareaProps = ComponentProps<"textarea">

function Textarea({ className, ...props }: TextareaProps) {
  const { labelId: _labelId, ...field } = useFieldControl(props)
  return (
    <textarea
      data-slot="textarea"
      dir="auto"
      {...props}
      {...field}
      className={cn(
        "block max-h-80 min-h-16 w-full min-w-0 resize-y rounded-lg bg-hover px-2.25 py-1.75 text-sm leading-normal field-sizing-content inset-ring inset-ring-transparent outline-none transition-[background-color,box-shadow] duration-150 placeholder:text-muted-foreground/75",
        "not-disabled:hover:bg-selected focus:bg-surface! focus:inset-ring-ring focus:ring-3 focus:ring-primary-soft",
        "aria-invalid:inset-ring-danger aria-invalid:focus:ring-danger-soft disabled:opacity-45",
        className,
      )}
    />
  )
}

export { Textarea }
