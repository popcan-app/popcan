import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { gitStatusLabels, gitStatusLetters, type GitFileStatus } from "./skills-format"

const tones: Record<GitFileStatus, string> = {
  added: "bg-ok-soft text-ok",
  modified: "bg-warn-soft text-warn",
  deleted: "bg-danger-soft text-danger",
  renamed: "bg-primary-soft text-primary",
  untracked: "bg-muted text-muted-foreground",
}

export interface GitStatusMarkProps extends Omit<ComponentProps<"span">, "children"> {
  status: GitFileStatus
  label?: string
}

function GitStatusMark({ status, label, className, ...props }: GitStatusMarkProps) {
  const name = label ?? gitStatusLabels[status]
  return (
    <span
      data-slot="git-status-mark"
      data-status={status}
      title={name}
      className={cn(
        "inline-grid min-h-4 min-w-4 shrink-0 place-items-center rounded-xs px-1 py-0.5 font-mono text-2xs leading-none font-semibold",
        tones[status],
        className,
      )}
      {...props}
    >
      <span aria-hidden>{gitStatusLetters[status]}</span>
      <span className="sr-only">{name}</span>
    </span>
  )
}

export { GitStatusMark }
