import { CircleAlert, CircleCheck, Sparkles, X } from "lucide-react"
import { Toast as ToastPrimitive } from "radix-ui"
import { createContext, use, type ComponentProps, type MouseEvent, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { Button, IconButton } from "./button"

export type ToastDirection = "ltr" | "rtl"

export function toastSwipeDirection(dir: ToastDirection | undefined): "left" | "right" {
  return dir === "rtl" ? "left" : "right"
}

export interface ToastProviderProps extends ComponentProps<typeof ToastPrimitive.Provider> {
  dir?: ToastDirection
  persistent?: boolean
}

const PersistentContext = createContext(false)

export interface ToastProviderLabels {
  label: string
}

export const toastProviderLabels: ToastProviderLabels = {
  label: "Notification",
}

function ToastProvider({
  dir,
  swipeDirection,
  label = toastProviderLabels.label,
  duration = 5000,
  persistent = false,
  ...props
}: ToastProviderProps) {
  return (
    <PersistentContext value={persistent}>
      <ToastPrimitive.Provider
        swipeDirection={swipeDirection ?? toastSwipeDirection(dir)}
        label={label}
        duration={persistent ? Number.POSITIVE_INFINITY : duration}
        {...props}
      />
    </PersistentContext>
  )
}

function ToastViewport({ className, ...props }: ComponentProps<typeof ToastPrimitive.Viewport>) {
  return (
    <ToastPrimitive.Viewport
      data-slot="toast-viewport"
      className={cn(
        "pointer-events-none fixed inset-x-0 bottom-0 z-50 m-0 flex max-h-dvh min-w-0 list-none flex-col-reverse items-center gap-1.5 px-4 pt-4 pb-10 outline-hidden",
        className,
      )}
      {...props}
    />
  )
}

export const toastTones = {
  neutral: { icon: null, className: "text-muted-foreground" },
  ok: { icon: CircleCheck, className: "text-ok" },
  danger: { icon: CircleAlert, className: "text-danger" },
  agent: { icon: Sparkles, className: "text-agent" },
} as const

export type ToastTone = keyof typeof toastTones

export interface ToastAction {
  label: string
  altText: string
  onClick: (event: MouseEvent<HTMLButtonElement>) => void
}

export interface ToastProps extends Omit<ComponentProps<typeof ToastPrimitive.Root>, "title"> {
  title: ReactNode
  description?: ReactNode
  tone?: ToastTone
  icon?: ReactNode
  action?: ToastAction
  closeLabel?: string
  closable?: boolean
  persistent?: boolean
}

export interface ToastLabels {
  closeLabel: string
}

export const toastLabels: ToastLabels = {
  closeLabel: "Close",
}

function Toast({
  title,
  description,
  tone = "neutral",
  icon,
  action,
  closeLabel = toastLabels.closeLabel,
  closable,
  persistent,
  duration,
  className,
  children,
  ...props
}: ToastProps) {
  const providerStays = use(PersistentContext)
  const stays = persistent ?? providerStays
  const showClose = closable ?? stays
  const ToneIcon = toastTones[tone].icon
  const lead = icon ?? (ToneIcon ? <ToneIcon aria-hidden /> : null)
  return (
    <ToastPrimitive.Root
      data-slot="toast"
      data-tone={tone}
      data-persistent={stays || undefined}
      duration={stays ? Number.POSITIVE_INFINITY : duration}
      className={cn(
        "pointer-events-auto relative flex w-fit max-w-full min-w-0 items-center sm:max-w-md gap-2.5 rounded-lg-plus bg-popover/90 px-3 py-2 text-sm text-foreground shadow-float inset-ring inset-ring-border/80 backdrop-blur-glass backdrop-saturate-150 has-data-[slot=toast-close]:pe-1.5",
        "animate-pop-in [--pop-y:8px] data-[state=closed]:animate-pop-out",
        "data-[swipe=cancel]:translate-x-0 data-[swipe=move]:translate-x-(--radix-toast-swipe-move-x) data-[swipe=end]:translate-x-(--radix-toast-swipe-end-x) data-[swipe=end]:animate-fade-out",
        className,
      )}
      {...props}
    >
      {lead && (
        <span
          data-slot="toast-icon"
          className={cn("mt-px flex shrink-0 self-start [&_svg]:size-4", toastTones[tone].className)}
        >
          {lead}
        </span>
      )}
      <div data-slot="toast-content" className="grid min-w-0 flex-1 gap-0.5 [overflow-wrap:anywhere]">
        <ToastPrimitive.Title data-slot="toast-title" dir="auto">
          {title}
        </ToastPrimitive.Title>
        {description && (
          <ToastPrimitive.Description data-slot="toast-description" dir="auto" className="text-muted-foreground">
            {description}
          </ToastPrimitive.Description>
        )}
        {children}
      </div>
      {action && (
        <ToastPrimitive.Action altText={action.altText} asChild>
          <Button data-slot="toast-action" size="sm" variant="ghost" className="max-w-1/2" onClick={action.onClick}>
            {action.label}
          </Button>
        </ToastPrimitive.Action>
      )}
      {showClose && (
        <ToastPrimitive.Close asChild>
          <IconButton data-slot="toast-close" label={closeLabel} size="sm">
            <X aria-hidden />
          </IconButton>
        </ToastPrimitive.Close>
      )}
    </ToastPrimitive.Root>
  )
}

export { Toast, ToastProvider, ToastViewport }
