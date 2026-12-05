import { Bot, CodeXml } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Tag } from "../tag"

export type TaskKind = "script" | "agent"

export const defaultTaskKindLabels: Record<TaskKind, string> = { script: "Script", agent: "AI agent" }

const kindIcons = { script: CodeXml, agent: Bot } as const

const iconSizes = {
  sm: "size-6 rounded-md [&_svg]:size-3.5",
  md: "size-7.5 rounded-lg [&_svg]:size-4",
  lg: "size-11 rounded-xl [&_svg]:size-5",
} as const

export interface TaskKindIconProps extends Omit<ComponentProps<"span">, "children"> {
  kind: TaskKind
  size?: keyof typeof iconSizes
}

function TaskKindIcon({ kind, size = "md", className, ...props }: TaskKindIconProps) {
  const Icon = kindIcons[kind] ?? CodeXml
  return (
    <span
      data-slot="task-kind-icon"
      data-kind={kind}
      aria-hidden
      className={cn(
        "grid shrink-0 place-items-center",
        kind === "agent" ? "bg-agent-soft text-agent" : "bg-surface-2 text-muted-foreground",
        iconSizes[size],
        className,
      )}
      {...props}
    >
      <Icon />
    </span>
  )
}

export interface TaskKindTagProps extends Omit<ComponentProps<"span">, "children"> {
  kind: TaskKind
  label?: string
}

function TaskKindTag({ kind, label, className, ...props }: TaskKindTagProps) {
  const Icon = kindIcons[kind] ?? CodeXml
  const text = label ?? defaultTaskKindLabels[kind] ?? kind
  return (
    <Tag
      data-slot="task-kind-tag"
      data-kind={kind}
      tone={kind === "agent" ? "agent" : "neutral"}
      className={className}
      {...props}
    >
      <Icon aria-hidden />
      <span className="min-w-0 truncate" title={text}>
        {text}
      </span>
    </Tag>
  )
}

export { TaskKindIcon, TaskKindTag }
