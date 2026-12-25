import { cardPaint } from "@popcan/tokens/app-paint"
import type { ComponentProps, CSSProperties, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { appInk, isPaint, paintInk, type AppColor } from "../launcher/tint"
import { maskNumber } from "./format"

const tones = {
  brand: "[--wf:var(--color-brand)] text-brand-foreground",
  primary: "[--wf:var(--color-primary)] text-primary-foreground",
  agent: "[--wf:var(--color-agent)] text-agent-foreground",
  danger: "[--wf:var(--color-danger)] text-danger-foreground",
  stage: "[--wf:var(--color-stage)] text-stage-foreground",
  paper: "[--wf:var(--color-paper)] text-paper-foreground",
} as const

const colors: Record<AppColor, string> = {
  green: "[--wf:var(--color-app-green)]",
  amber: "[--wf:var(--color-app-amber)]",
  blue: "[--wf:var(--color-app-blue)]",
  yellow: "[--wf:var(--color-app-yellow)]",
  violet: "[--wf:var(--color-app-violet)]",
  teal: "[--wf:var(--color-app-teal)]",
  orange: "[--wf:var(--color-app-orange)]",
  slate: "[--wf:var(--color-app-slate)]",
  pink: "[--wf:var(--color-app-pink)]",
  red: "[--wf:var(--color-app-red)]",
  sky: "[--wf:var(--color-app-sky)]",
  emerald: "[--wf:var(--color-app-emerald)]",
  indigo: "[--wf:var(--color-app-indigo)]",
  purple: "[--wf:var(--color-app-purple)]",
  gold: "[--wf:var(--color-app-gold)]",
  charcoal: "[--wf:var(--color-app-charcoal)]",
  brown: "[--wf:var(--color-app-brown)]",
}

const inks = { light: "text-app-ink", dark: "text-app-ink-dark" } as const

const grounds = {
  themed:
    "bg-[radial-gradient(120%_90%_at_0_0,color-mix(in_oklab,var(--wf),var(--color-paper)_18%),var(--wf)_55%,color-mix(in_oklab,var(--wf),var(--color-stage)_24%))] rtl:bg-[radial-gradient(120%_90%_at_100%_0,color-mix(in_oklab,var(--wf),var(--color-paper)_18%),var(--wf)_55%,color-mix(in_oklab,var(--wf),var(--color-stage)_24%))] after:bg-paper/8",
  light:
    "bg-[radial-gradient(120%_90%_at_0_0,var(--wf)_55%,color-mix(in_oklab,var(--wf),var(--color-stage)_24%))] rtl:bg-[radial-gradient(120%_90%_at_100%_0,var(--wf)_55%,color-mix(in_oklab,var(--wf),var(--color-stage)_24%))] after:bg-stage/8",
  dark: "bg-[radial-gradient(120%_90%_at_0_0,color-mix(in_oklab,var(--wf),var(--color-paper)_18%),var(--wf)_55%)] rtl:bg-[radial-gradient(120%_90%_at_100%_0,color-mix(in_oklab,var(--wf),var(--color-paper)_18%),var(--wf)_55%)] after:bg-paper/8",
} as const

const tiles = { themed: "bg-(--wf)", light: "bg-stage/20", dark: "bg-paper/20" } as const

export type WalletTone = keyof typeof tones

export interface WalletFaceProps extends Omit<ComponentProps<"div">, "children" | "color"> {
  name: string
  subtitle?: string
  tone?: WalletTone
  color?: AppColor
  paint?: string
  logo?: ReactNode
  number?: string
  revealNumber?: boolean
  numberLabel?: (last: string) => string
  balance?: string
  unit?: string
  compact?: boolean
  fill?: boolean
  code?: ReactNode
  children?: ReactNode
}

export interface WalletFaceLabels {
  numberLabel: (last: string) => string
}

export const walletFaceLabels: WalletFaceLabels = {
  numberLabel: (last) => (last ? `Number ending in ${last}` : "Number hidden"),
}

export function paintStyle(paint: string | undefined, style?: CSSProperties): CSSProperties | undefined {
  return isPaint(paint) ? ({ ...style, "--wf": cardPaint(paint, paintInk(paint)).ground } as CSSProperties) : style
}

function firstLetter(name: string): string {
  for (const char of name) {
    if (char.trim() && (char.codePointAt(0) ?? 0) >= 0x30) return char.toUpperCase()
  }
  return ""
}

function WalletFace({
  name,
  subtitle,
  tone = "brand",
  color,
  paint,
  logo,
  number,
  revealNumber = false,
  numberLabel = walletFaceLabels.numberLabel,
  balance,
  unit,
  compact = false,
  fill = false,
  code,
  className,
  style,
  children,
  ...props
}: WalletFaceProps) {
  const masked = number && !revealNumber ? maskNumber(number) : null
  const hasBody = !compact && Boolean(children)
  const painted = !color && isPaint(paint) ? paint : undefined
  const ink = color ? appInk(color) : painted ? paintInk(painted) : undefined
  return (
    <div
      data-slot="wallet-face"
      data-tone={color || painted ? undefined : tone}
      data-color={color}
      data-paint={painted ? "" : undefined}
      style={paintStyle(painted, style)}
      data-compact={compact || undefined}
      className={cn(
        "squircle relative isolate flex w-full min-w-0 flex-col gap-3 overflow-hidden shadow-pass",
        "bg-(--wf)",
        grounds[ink ?? "themed"],
        "after:pointer-events-none after:absolute after:-end-1/4 after:-top-1/2 after:-z-10 after:aspect-square after:w-3/4 after:rounded-full",
        compact
          ? "min-h-24 rounded-2xl p-3.5"
          : fill
            ? "h-full min-h-0 rounded-3xl p-3.5"
            : "aspect-[1.586] max-w-100 rounded-3xl p-4",
        [color && colors[color], ink ? inks[ink] : tones[tone]],
        className,
      )}
      {...props}
    >
      <div data-slot="wallet-face-top" className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden
          className={cn(
            "grid size-7.5 shrink-0 place-items-center rounded-lg font-bold [&_svg]:size-4",
            tiles[ink ?? "themed"],
          )}
        >
          <span className="text-current">{logo ?? firstLetter(name)}</span>
        </span>
        <span className="grid min-w-0 flex-1 leading-tight">
          <span className="truncate text-base font-bold" title={name} dir="auto">
            {name}
          </span>
          {subtitle && (
            <span className="truncate text-2xs" title={subtitle} dir="auto">
              {subtitle}
            </span>
          )}
        </span>
        {balance && (
          <span className="grid max-w-1/2 min-w-0 shrink-0 justify-items-end leading-tight">
            <span className="max-w-full truncate text-lg font-semibold tracking-tight tabular-nums" title={balance}>
              {balance}
            </span>
            {unit && (
              <span className="max-w-full truncate text-2xs" title={unit} dir="auto">
                {unit}
              </span>
            )}
          </span>
        )}
      </div>
      {hasBody && (
        <div data-slot="wallet-face-body" className="mt-auto min-w-0 text-xs [overflow-wrap:anywhere]">
          {children}
        </div>
      )}
      {!compact && (number || code) && (
        <div data-slot="wallet-face-bottom" className={cn("grid min-w-0 gap-2", !hasBody && "mt-auto")}>
          {number &&
            (masked ? (
              <p data-slot="wallet-face-number" className="min-w-0 font-mono text-sm tracking-wider tabular-nums">
                <span aria-hidden dir="ltr">
                  {masked.text}
                </span>
                <span className="sr-only">{numberLabel(masked.last)}</span>
              </p>
            ) : (
              <p
                data-slot="wallet-face-number"
                dir="ltr"
                className="min-w-0 font-mono text-sm tracking-wider tabular-nums [overflow-wrap:anywhere]"
              >
                {number}
              </p>
            ))}
          {code}
        </div>
      )}
    </div>
  )
}

export const maxStamps = 20

export interface WalletStampsProps extends Omit<ComponentProps<"div">, "children"> {
  have: number
  of: number
  label: string
}

function WalletStamps({ have, of, label, className, ...props }: WalletStampsProps) {
  const total = Number.isFinite(of) ? Math.min(maxStamps, Math.max(0, Math.trunc(of))) : 0
  const filled = Number.isFinite(have) ? Math.min(total, Math.max(0, Math.trunc(have))) : 0
  return (
    <div
      data-slot="wallet-stamps"
      role="img"
      aria-label={label}
      className={cn("grid max-w-55 min-w-0 grid-cols-5 gap-1.5", className)}
      {...props}
    >
      {Array.from({ length: total }, (_, index) => (
        <i
          key={index}
          data-on={index < filled || undefined}
          className={cn(
            "block aspect-square rounded-full",
            index < filled
              ? "bg-paper/90 inset-ring-4 inset-ring-(--wf)"
              : "border-[1.5px] border-dashed border-paper/50",
          )}
        />
      ))}
    </div>
  )
}

export { WalletFace, WalletStamps }
