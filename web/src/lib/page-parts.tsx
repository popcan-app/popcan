import { AlertDialog, AlertDialogContent, cn } from "@popcan/ui"
import { ChevronRight } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"

export function H2({ children, end, className }: { children: ReactNode; end?: ReactNode; className?: string }) {
  return (
    <div className={cn("flex min-w-0 items-center justify-between gap-3", className)}>
      <h2 className="min-w-0 text-title font-medium tracking-tight [overflow-wrap:anywhere]">{children}</h2>
      {end}
    </div>
  )
}

export const Lines = ({ className, ...props }: ComponentProps<"ul">) => (
  <ul className={cn("min-w-0 divide-y divide-border border-y border-border", className)} {...props} />
)

/** A row of a list: what it is first, the value to compare at the end, a tap opens it. */
export function Line({
  media,
  title,
  text,
  end,
  selected,
  arrow = true,
  onOpen,
  children,
}: {
  media?: ReactNode
  title: ReactNode
  text?: ReactNode
  end?: ReactNode
  selected?: boolean
  arrow?: boolean
  onOpen?: () => void
  children?: ReactNode
}) {
  const box = "flex min-h-14 w-full min-w-0 items-center gap-3 py-2.5"
  const inner = (
    <>
      {media && <span className="shrink-0">{media}</span>}
      <span className="grid min-w-0 flex-1 gap-0.5 text-start">
        <span dir="auto" className="text-sm font-medium [overflow-wrap:anywhere]">
          {title}
        </span>
        {text && (
          <span dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {text}
          </span>
        )}
      </span>
      {end && <span className="max-w-[45%] shrink-0 text-end text-sm tabular-nums">{end}</span>}
      {onOpen && arrow && (
        <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
      )}
    </>
  )
  return (
    <li className="min-w-0">
      {onOpen ? (
        <button
          type="button"
          aria-current={selected || undefined}
          onClick={onOpen}
          className={cn(
            box,
            "-mx-2 w-[calc(100%+1rem)] rounded-lg px-2 outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring aria-[current]:bg-selected",
          )}
        >
          {inner}
        </button>
      ) : (
        <div className={box}>{inner}</div>
      )}
      {children}
    </li>
  )
}

/** What an item was opened for, under the thumb while the page moves. Only on narrow screens. */
export function Dock({ children }: { children: ReactNode }) {
  return (
    <div
      data-slot="page-dock"
      className="sticky bottom-0 z-10 flex min-w-0 shrink-0 items-center gap-2 border-t border-border bg-background px-4 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))] *:flex-1 *:text-base md:hidden"
    >
      {children}
    </div>
  )
}

/** The question before something of the owner is deleted, for a menu that has no room for it. */
export function DeleteQuestion({
  title,
  text,
  label = t("common.action.delete"),
  onClose,
  onConfirm,
}: {
  title: string
  text: ReactNode
  label?: string
  onClose: () => void
  onConfirm: () => void
}) {
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent
        {...kitProps.alertDialogContent}
        title={title}
        description={text}
        confirmLabel={label}
        onConfirm={() => {
          onClose()
          onConfirm()
        }}
      />
    </AlertDialog>
  )
}
