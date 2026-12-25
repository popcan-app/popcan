import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface WaitingRowLabels {
  label: string
}

export const waitingRowLabels: WaitingRowLabels = {
  label: "Waits for you",
}

export interface WaitingRowProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  /** The question. It wraps and is never cut. */
  title: string
  /** Wraps too: a limit or a recipient has to be read before the answer. */
  detail?: string
  media?: ReactNode
  /** The answers. A row without them only says what the task waits for. */
  actions?: ReactNode
  label?: string
}

function WaitingRow({
  title,
  detail,
  media,
  actions,
  label = waitingRowLabels.label,
  className,
  ...props
}: WaitingRowProps) {
  const id = useId()
  return (
    <section
      data-slot="waiting-row"
      aria-label={label}
      className={cn(
        "flex min-w-0 shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-t border-border py-3",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 flex-1 basis-40 items-center gap-3">
        {media && (
          <span aria-hidden className="flex shrink-0">
            {media}
          </span>
        )}
        <div className="grid min-w-0 flex-1 text-sm">
          <p id={id} dir="auto" className="min-w-0 font-medium [overflow-wrap:anywhere]">
            {title}
          </p>
          {detail && (
            <p dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {detail}
            </p>
          )}
        </div>
      </div>
      {actions && (
        <div role="group" aria-labelledby={id} className="ms-auto flex max-w-full min-w-0 flex-wrap gap-1.5">
          {actions}
        </div>
      )}
    </section>
  )
}

export { WaitingRow }
