import {
  Archive,
  AudioLines,
  Bot,
  File,
  FileText,
  Film,
  Folder,
  Image,
  Package,
  Plug,
  ScrollText,
  User,
} from "lucide-react"
import { useState, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Tooltip } from "../tooltip"
import { extensionBadge, placeholderTone, type FileActor, type FileKind, type PlaceholderTone } from "./file-model"

const kindIcons = {
  folder: Folder,
  text: FileText,
  image: Image,
  pdf: FileText,
  apk: Package,
  audio: AudioLines,
  video: Film,
  archive: Archive,
  other: File,
} as const

const kindTones: Record<FileKind, string> = {
  folder: "bg-warn-soft text-warn",
  text: "bg-primary-soft text-primary",
  image: "bg-ok-soft text-ok",
  pdf: "bg-danger-soft text-danger",
  apk: "bg-agent-soft text-agent",
  audio: "bg-primary-soft text-primary",
  video: "bg-primary-soft text-primary",
  archive: "bg-muted text-muted-foreground",
  other: "bg-muted text-muted-foreground",
}

const thumbTones: Record<PlaceholderTone, string> = {
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
}

const sizes = {
  sm: "size-7.5 rounded-lg [&_svg]:size-3.5",
  lg: "size-11 rounded-xl [&_svg]:size-4",
} as const

export type FileIconSize = keyof typeof sizes

export interface FileIconProps extends Omit<ComponentProps<"span">, "children"> {
  name: string
  kind: FileKind
  size?: FileIconSize
}

function FileIcon({ name, kind, size = "sm", className, ...props }: FileIconProps) {
  const Icon = kindIcons[kind]
  const badge = kind === "pdf" ? "PDF" : kind === "text" ? extensionBadge(name) : ""
  return (
    <span
      data-slot="file-icon"
      data-kind={kind}
      aria-hidden
      className={cn("squircle relative grid shrink-0 place-items-center", sizes[size], kindTones[kind], className)}
      {...props}
    >
      <Icon className={cn(badge && "-translate-y-1")} />
      {badge && (
        <span className="absolute inset-x-0 bottom-0.5 text-center text-[length:calc(var(--text-2xs)*0.75)] leading-none font-bold">
          {badge}
        </span>
      )}
    </span>
  )
}

export interface FileThumbProps extends Omit<ComponentProps<"span">, "children"> {
  name: string
  src?: string
  shape?: "square" | "wide"
}

function FileThumb({ name, src, shape = "square", className, ...props }: FileThumbProps) {
  const [failedSrc, setFailedSrc] = useState<string | undefined>(undefined)
  const showImage = src !== undefined && src !== "" && src !== failedSrc
  const tone = placeholderTone(name)
  return (
    <span
      data-slot="file-thumb"
      data-tone={showImage ? undefined : tone}
      aria-hidden
      className={cn(
        "squircle relative block w-full shrink-0 overflow-hidden",
        shape === "wide" ? "aspect-4/3 rounded-lg-plus" : "aspect-square rounded-md-plus",
        !showImage && thumbTones[tone],
        className,
      )}
      {...props}
    >
      {showImage ? (
        <img
          src={src}
          alt=""
          loading="lazy"
          decoding="async"
          draggable={false}
          onError={() => setFailedSrc(src)}
          className="size-full object-cover"
        />
      ) : (
        <>
          <span className="absolute end-[14%] top-[14%] aspect-square w-[22%] rounded-full bg-current opacity-30" />
          <span className="absolute start-[-30%] top-[58%] aspect-square w-[150%] rounded-full bg-current opacity-20" />
          <span className="absolute start-[30%] top-[70%] aspect-square w-[120%] rounded-full bg-current opacity-25" />
        </>
      )}
    </span>
  )
}

const actorIcons = { you: User, agent: Bot, mcp: Plug, skill: ScrollText } as const

export interface FileActorIconProps extends Omit<ComponentProps<"span">, "children"> {
  actor: FileActor
  label: string
}

function FileActorIcon({ actor, label, className, ...props }: FileActorIconProps) {
  const Icon = actorIcons[actor.kind]
  return (
    <Tooltip content={label}>
      <span
        data-slot="file-actor-icon"
        data-actor={actor.kind}
        role="img"
        aria-label={label}
        className={cn(
          "grid size-4 shrink-0 place-items-center [&_svg]:size-3.5",
          actor.kind === "you" ? "text-muted-foreground" : "text-agent",
          className,
        )}
        {...props}
      >
        <Icon aria-hidden />
      </span>
    </Tooltip>
  )
}

function FileActorName({
  actor,
  className,
  ...props
}: Omit<ComponentProps<"span">, "children"> & { actor: FileActor }) {
  const Icon = actorIcons[actor.kind]
  return (
    <span
      data-slot="file-actor-name"
      data-actor={actor.kind}
      className={cn("inline-flex max-w-full min-w-0 items-center gap-1.5 align-middle", className)}
      {...props}
    >
      <Icon
        aria-hidden
        className={cn("size-3.5 shrink-0", actor.kind === "you" ? "text-muted-foreground" : "text-agent")}
      />
      <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
        {actor.label}
      </span>
    </span>
  )
}

export { FileActorIcon, FileActorName, FileIcon, FileThumb }
