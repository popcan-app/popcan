import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { CopyButton } from "../data-display/copy-button"
import { publicIdGroups } from "./auth"

export interface PublicIdProps extends Omit<ComponentProps<"div">, "onCopy" | "children"> {
  id: string
  label?: string
  groupSize?: number
  onCopy?: (id: string) => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
}

export interface PublicIdLabels {
  copyLabel: string
  copiedLabel: string
}

export const publicIdLabels: PublicIdLabels = {
  copyLabel: "Copy ID",
  copiedLabel: "Copied",
}

function PublicId({
  id,
  label = "ID",
  groupSize = 4,
  onCopy,
  copied = false,
  copyLabel = publicIdLabels.copyLabel,
  copiedLabel = publicIdLabels.copiedLabel,
  className,
  ...props
}: PublicIdProps) {
  const parts = publicIdGroups(id, groupSize)
  const value = parts.join("")
  const groups = parts.map((text, index) => ({ text, position: index }))
  return (
    <div
      data-slot="public-id"
      role="group"
      aria-label={label}
      className={cn("inline-flex max-w-full min-w-0 items-center gap-1", className)}
      {...props}
    >
      <span
        data-slot="public-id-value"
        dir="ltr"
        translate="no"
        className="flex min-w-0 flex-wrap gap-x-1.5 font-mono text-sm tabular-nums"
      >
        {groups.map((group) => (
          <span key={group.position}>{group.text}</span>
        ))}
      </span>
      {onCopy && value !== "" && (
        <CopyButton copied={copied} copyLabel={copyLabel} copiedLabel={copiedLabel} onClick={() => onCopy(value)} />
      )}
    </div>
  )
}

export { PublicId }
