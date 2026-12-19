import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

export type TextButtonTone = "primary" | "agent" | "inherit"

export interface TextButtonProps extends ComponentProps<"button"> {
  tone?: TextButtonTone
  truncate?: boolean
}

const tones: Record<TextButtonTone, string> = {
  primary: "text-primary",
  agent: "font-semibold text-agent-link",
  inherit: "text-inherit",
}

function TextButton({ tone = "primary", truncate = false, type = "button", className, ...props }: TextButtonProps) {
  return (
    <button
      data-slot="text-button"
      data-tone={tone}
      type={type}
      className={cn(
        "inline-flex max-w-full min-w-0 items-center gap-0.5 rounded-xs text-start underline-offset-2 outline-hidden not-disabled:hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-45 [&_svg]:size-3.5 [&_svg]:shrink-0 rtl:[&_svg]:-scale-x-100",
        truncate && "block truncate",
        tones[tone],
        className,
      )}
      {...props}
    />
  )
}

export { TextButton }
