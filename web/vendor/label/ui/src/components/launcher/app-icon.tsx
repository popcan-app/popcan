import { useState, type ComponentProps, type CSSProperties, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { appColor, appInitial, isPaint, paintInk, type AppColor, type AppTone } from "./tint"

const toneClasses: Record<AppTone, string> = {
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
  brand: "bg-brand text-brand-foreground",
  "primary-solid": "bg-primary text-primary-foreground",
  "agent-solid": "bg-agent text-agent-foreground",
  "danger-solid": "bg-danger text-danger-foreground",
  neutral: "bg-muted text-muted-foreground",
}

const colorClasses: Record<AppColor, string> = {
  green: "bg-app-green text-app-ink",
  amber: "bg-app-amber text-app-ink-dark",
  blue: "bg-app-blue text-app-ink",
  yellow: "bg-app-yellow text-app-ink-dark",
  violet: "bg-app-violet text-app-ink",
  teal: "bg-app-teal text-app-ink",
  orange: "bg-app-orange text-app-ink",
  slate: "bg-app-slate text-app-ink",
  pink: "bg-app-pink text-app-ink",
  red: "bg-app-red text-app-ink",
  sky: "bg-app-sky text-app-ink",
  emerald: "bg-app-emerald text-app-ink",
  indigo: "bg-app-indigo text-app-ink",
  purple: "bg-app-purple text-app-ink",
  gold: "bg-app-gold text-app-ink",
  charcoal: "bg-app-charcoal text-app-ink",
  brown: "bg-app-brown text-app-ink",
}

const sizes = {
  sm: "size-5 text-2xs",
  md: "size-7 text-sm",
  lg: "size-10 text-[length:calc(var(--text-base)*1.2)]",
  xl: "size-16 text-[length:calc(var(--text-base)*1.85)]",
  "2xl": "size-20 text-[length:calc(var(--text-base)*2.3)]",
} as const

const radii = {
  sm: "rounded-sm",
  md: "rounded-lg",
  lg: "rounded-xl",
  xl: "rounded-3xl",
  "2xl": "rounded-widget",
} as const

export type AppIconSize = keyof typeof sizes

export interface AppIconProps extends Omit<ComponentProps<"span">, "children" | "color"> {
  name: string
  src?: string
  size?: AppIconSize
  color?: AppColor
  paint?: string
  tone?: AppTone
  label?: string
  badge?: ReactNode
}

function AppIcon({ name, src, size = "md", color, paint, tone, label, badge, className, ...props }: AppIconProps) {
  const [failedSrc, setFailedSrc] = useState<string | undefined>(undefined)
  const showImage = src !== undefined && src !== "" && src !== failedSrc
  const painted = !showImage && tone === undefined && color === undefined && isPaint(paint) ? paint : undefined
  const shownColor = tone === undefined && !painted ? (color ?? appColor(name)) : undefined
  const fill = showImage
    ? "bg-surface-2"
    : painted
      ? cn("bg-(--app-paint)", paintInk(painted) === "dark" ? "text-app-ink-dark" : "text-app-ink")
      : shownColor
        ? colorClasses[shownColor]
        : toneClasses[tone ?? "neutral"]
  return (
    <span
      data-slot="app-icon"
      data-tone={showImage || tone === undefined ? undefined : tone}
      data-color={showImage ? undefined : shownColor}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn("relative inline-grid shrink-0 place-items-center", sizes[size], className)}
      {...props}
    >
      <span
        className={cn(
          "squircle-strong grid size-full place-items-center overflow-hidden leading-none font-semibold inset-ring-[0.5px] inset-ring-stage/10 select-none",
          radii[size],
          fill,
        )}
        style={painted ? ({ "--app-paint": painted } as CSSProperties) : undefined}
      >
        {showImage ? (
          <img
            src={src}
            alt=""
            loading="lazy"
            decoding="async"
            draggable={false}
            className="size-full object-cover"
            onError={() => setFailedSrc(src)}
          />
        ) : (
          appInitial(name)
        )}
      </span>
      {badge !== undefined && badge !== null && badge !== false && (
        <span data-slot="app-icon-badge" className="absolute -end-1 -top-1 flex min-w-0 items-center">
          {badge}
        </span>
      )}
    </span>
  )
}

export { AppIcon }
