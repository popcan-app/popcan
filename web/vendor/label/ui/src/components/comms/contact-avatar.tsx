import { User } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { initialsOf, tintFor, type AvatarTint } from "./comms-format"

const tints: Record<AvatarTint, string> = {
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  neutral: "bg-muted text-muted-foreground",
}

const sizes = {
  sm: "size-6 text-2xs [&_svg]:size-3.5",
  md: "size-7.5 text-2xs [&_svg]:size-3.5",
  lg: "size-9 text-base [&_svg]:size-4.5",
  xl: "size-18 text-2xl [&_svg]:size-8",
} as const

export interface ContactAvatarProps extends Omit<ComponentProps<"span">, "children"> {
  name: string
  seed?: string
  size?: keyof typeof sizes
  label?: string
}

function ContactAvatar({ name, seed, size = "md", label, className, ...props }: ContactAvatarProps) {
  const initials = initialsOf(name)
  const tint = tintFor(seed ?? name)
  return (
    <span
      data-slot="contact-avatar"
      data-tint={tint}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn(
        "inline-grid shrink-0 place-items-center rounded-full font-semibold tracking-wide select-none",
        tints[tint],
        sizes[size],
        className,
      )}
      {...props}
    >
      {initials ? <span aria-hidden>{initials}</span> : <User aria-hidden />}
    </span>
  )
}

export { ContactAvatar }
