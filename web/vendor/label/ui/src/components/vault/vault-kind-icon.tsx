import {
  Braces,
  CreditCard,
  Fingerprint,
  KeyRound,
  LockKeyhole,
  StickyNote,
  Timer,
  UserRound,
  type LucideIcon,
} from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import type { VaultKind } from "./vault"

const icons: Record<VaultKind, LucideIcon> = {
  password: KeyRound,
  otp: Timer,
  passkey: Fingerprint,
  key: LockKeyhole,
  variable: Braces,
  card: CreditCard,
  persona: UserRound,
  note: StickyNote,
}

const tones: Record<VaultKind, string> = {
  password: "bg-primary-soft text-primary",
  otp: "bg-ok-soft text-ok",
  passkey: "bg-warn-soft text-warn",
  key: "bg-danger-soft text-danger",
  variable: "bg-agent-soft text-agent",
  card: "bg-primary-soft text-primary",
  persona: "bg-ok-soft text-ok",
  note: "bg-warn-soft text-warn",
}

const sizes = {
  sm: "size-6 rounded-sm [&_svg]:size-3.5",
  md: "size-7.5 rounded-lg [&_svg]:size-4",
  lg: "size-11 rounded-xl [&_svg]:size-5",
} as const

export interface VaultKindIconProps extends Omit<ComponentProps<"span">, "children"> {
  kind: VaultKind
  size?: keyof typeof sizes
}

function VaultKindIcon({ kind, size = "md", className, ...props }: VaultKindIconProps) {
  const Icon = icons[kind]
  return (
    <span
      data-slot="vault-kind-icon"
      data-kind={kind}
      aria-hidden
      className={cn("grid shrink-0 place-items-center", tones[kind], sizes[size], className)}
      {...props}
    >
      <Icon />
    </span>
  )
}

export { VaultKindIcon }
