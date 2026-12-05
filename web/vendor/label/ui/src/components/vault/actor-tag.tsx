import { Bot, Code, ListChecks, Plug, UserRound, type LucideIcon } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Tag, type TagProps } from "../tag"
import { actorLabels, type ActorKind } from "./vault"

const icons: Record<ActorKind, LucideIcon> = {
  you: UserRound,
  agent: Bot,
  mcp: Plug,
  skill: Code,
  task: ListChecks,
}

const tones = {
  you: "neutral",
  agent: "agent",
  mcp: "primary",
  skill: "warn",
  task: "ok",
} as const satisfies Record<ActorKind, TagProps["tone"]>

export interface ActorTagProps extends Omit<TagProps, "tone" | "children"> {
  actor: ActorKind
  label?: string
  detail?: string
}

function ActorTag({ actor, label, detail, className, ...props }: ActorTagProps) {
  const Icon = icons[actor]
  const name = label ?? actorLabels[actor]
  const full = detail ? `${name} · ${detail}` : name
  return (
    <Tag data-slot="actor-tag" data-actor={actor} tone={tones[actor]} className={className} {...props}>
      <Icon aria-hidden />
      <span className="min-w-0 truncate" dir="auto" title={full}>
        {name}
        {detail && (
          <>
            <span aria-hidden> · </span>
            <span className="sr-only">, </span>
            <bdi>{detail}</bdi>
          </>
        )}
      </span>
    </Tag>
  )
}

export interface ActorIconProps extends Omit<ComponentProps<"span">, "children"> {
  actor: ActorKind
  label?: string
}

function ActorIcon({ actor, label, className, ...props }: ActorIconProps) {
  const Icon = icons[actor]
  const name = label ?? actorLabels[actor]
  return (
    <span
      data-slot="actor-icon"
      data-actor={actor}
      title={name}
      className={cn("inline-grid shrink-0 place-items-center text-muted-foreground [&_svg]:size-3.5", className)}
      {...props}
    >
      <Icon aria-hidden />
      <span className="sr-only">{name}</span>
    </span>
  )
}

export { ActorIcon, ActorTag }
