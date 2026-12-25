import { cva, type VariantProps } from "class-variance-authority"
import { LoaderCircle } from "lucide-react"
import { motion, type HTMLMotionProps } from "motion/react"
import { Slot } from "radix-ui"
import type { ReactNode } from "react"
import { cn } from "../lib/utils"
import { composeHandlers } from "../motion/compose"
import { usePress } from "../motion/use-press"

const buttonVariants = cva(
  "relative inline-flex max-w-full shrink-0 items-center justify-center gap-1.5 rounded-md font-medium whitespace-nowrap select-none [-webkit-tap-highlight-color:transparent] disabled:opacity-45 aria-disabled:opacity-45 aria-busy:cursor-progress [&_svg]:pointer-events-none [&_svg]:size-3.5 [&_svg]:shrink-0",
  {
    variants: {
      variant: {
        primary: "bg-primary text-primary-foreground shadow-raise",
        secondary: "bg-surface text-foreground shadow-raise",
        flat: "bg-surface text-foreground",
        neutral: "bg-foreground text-background",
        brand: "bg-brand text-brand-foreground shadow-raise",
        agent: "bg-agent text-agent-foreground shadow-raise",
        danger: "bg-danger text-danger-foreground shadow-raise",
        ghost: "bg-transparent text-foreground not-disabled:not-aria-disabled:hover:bg-hover",
        quiet:
          "bg-transparent text-muted-foreground not-disabled:not-aria-disabled:hover:bg-hover not-disabled:not-aria-disabled:hover:text-foreground aria-pressed:text-primary",
        "danger-ghost": "bg-transparent text-danger not-disabled:not-aria-disabled:hover:bg-danger-soft",
      },
      size: {
        sm: "min-h-6 rounded-sm-plus px-2 text-xs",
        md: "min-h-7 px-2.75 text-sm",
        lg: "min-h-9 rounded-lg px-4 text-base",
      },
    },
    defaultVariants: { variant: "secondary", size: "md" },
  },
)

const flatVariants = new Set(["flat", "neutral", "ghost", "quiet", "danger-ghost"])

const MotionSlot = motion.create(Slot.Root)

type ConflictingProps = "onDrag" | "onDragStart" | "onDragEnd" | "onAnimationStart" | "onAnimationEnd" | "children"

export interface ButtonProps
  extends Omit<HTMLMotionProps<"button">, ConflictingProps>, VariantProps<typeof buttonVariants> {
  asChild?: boolean
  loading?: boolean
  tilt?: number
  children?: ReactNode
}

function Button({
  className,
  variant = "secondary",
  size = "md",
  asChild = false,
  loading = false,
  disabled,
  tilt,
  type = "button",
  children,
  style,
  onPointerDown,
  onPointerMove,
  onPointerUp,
  onPointerCancel,
  onPointerEnter,
  onPointerLeave,
  onKeyDown,
  onKeyUp,
  onBlur,
  ...props
}: ButtonProps) {
  const inactive = Boolean(disabled) || loading
  const ariaDisabled = props["aria-disabled"] === true || props["aria-disabled"] === "true"
  const press = usePress<HTMLButtonElement>({
    tilt,
    lift: flatVariants.has(variant ?? "secondary") ? 0 : undefined,
    disabled: inactive || ariaDisabled,
  })
  const Comp = asChild ? MotionSlot : motion.button
  const label = typeof children === "string" ? <span className="truncate">{children}</span> : children

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      type={asChild ? undefined : type}
      disabled={asChild ? undefined : inactive}
      aria-busy={loading || undefined}
      className={cn(buttonVariants({ variant, size }), className)}
      style={{ ...press.style, ...style }}
      onPointerDown={composeHandlers(onPointerDown, press.handlers.onPointerDown)}
      onPointerMove={composeHandlers(onPointerMove, press.handlers.onPointerMove)}
      onPointerUp={composeHandlers(onPointerUp, press.handlers.onPointerUp)}
      onPointerCancel={composeHandlers(onPointerCancel, press.handlers.onPointerCancel)}
      onPointerEnter={composeHandlers(onPointerEnter, press.handlers.onPointerEnter)}
      onPointerLeave={composeHandlers(onPointerLeave, press.handlers.onPointerLeave)}
      onKeyDown={composeHandlers(onKeyDown, press.handlers.onKeyDown)}
      onKeyUp={composeHandlers(onKeyUp, press.handlers.onKeyUp)}
      onBlur={composeHandlers(onBlur, press.handlers.onBlur)}
      {...props}
    >
      {asChild ? (
        children
      ) : (
        <>
          {loading && <LoaderCircle aria-hidden className="motion-safe:animate-spin" />}
          {label}
        </>
      )}
    </Comp>
  )
}

export interface IconButtonProps extends Omit<ButtonProps, "asChild" | "size"> {
  label: string
  size?: "sm" | "md" | "lg"
}

const iconSizes = { sm: "size-6 rounded-sm-plus", md: "h-7 w-7.5", lg: "size-9 rounded-lg" } as const

function IconButton({ label, size = "md", variant = "quiet", className, title, children, ...props }: IconButtonProps) {
  return (
    <Button
      aria-label={label}
      title={title ?? label}
      variant={variant}
      tilt={5}
      className={cn("px-0 [&_svg]:size-4 large:w-auto large:gap-1.5 large:px-2.5", iconSizes[size], className)}
      {...props}
    >
      {children}
      <span data-slot="icon-button-label" aria-hidden className="hidden truncate large:inline">
        {label}
      </span>
    </Button>
  )
}

export { Button, buttonVariants, IconButton }
