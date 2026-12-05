import type { ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Tag, type TagProps } from "../tag"

export type ExitTagTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

export interface ExitTagProps extends Omit<TagProps, "tone" | "size" | "shape" | "children"> {
  label: string
  icon?: ReactNode
  tone?: ExitTagTone
}

function ExitTag({ label, icon, tone = "neutral", className, ...props }: ExitTagProps) {
  return (
    <Tag
      data-slot="exit-tag"
      tone={tone}
      shape="pill"
      title={label}
      className={cn("min-h-6 max-w-50 gap-1.25 px-2.25 text-xs [&_svg]:size-3.5", className)}
      {...props}
    >
      {icon && (
        <span aria-hidden className="contents">
          {icon}
        </span>
      )}
      <span className="min-w-0 truncate" dir="auto">
        {label}
      </span>
    </Tag>
  )
}

export { ExitTag }
