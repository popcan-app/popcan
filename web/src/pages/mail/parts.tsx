import { Button, cn, type ButtonProps } from "@popcan/ui"
import { TriangleAlert } from "lucide-react"
import { useId, type ReactNode } from "react"

export const tap = "max-md:min-h-11"
export const soft = cn("bg-hover", tap)
export const field = "max-md:*:min-h-11"
export const tallButton = "max-md:min-h-11!"
export const tallButtons = "max-md:**:data-[slot=button]:min-h-11!"

export function Leave({ className, ...props }: ButtonProps) {
  return (
    <Button
      variant="quiet"
      className={cn(
        "px-0 not-disabled:not-aria-disabled:hover:bg-transparent not-disabled:not-aria-disabled:hover:text-danger max-md:min-h-11 max-md:min-w-11",
        className,
      )}
      {...props}
    />
  )
}

export function Column({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="h-full min-h-0 min-w-0 overflow-y-auto">
      <div className="mx-auto grid w-full max-w-180 min-w-0 content-start gap-10 px-6 pt-10 pb-20 max-md:gap-8 max-md:px-4 max-md:pt-5">
        <h2 className="min-w-0 text-3xl leading-tight font-medium tracking-tight">{title}</h2>
        {children}
      </div>
    </div>
  )
}

export function Section({
  title,
  lead,
  action,
  children,
}: {
  title: string
  lead?: ReactNode
  action?: ReactNode
  children?: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-3">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="grid min-w-0 flex-1 basis-72 gap-1">
          <h3 id={id} className="text-title font-medium">
            {title}
          </h3>
          {lead && <p className="max-w-[68ch] text-sm text-pretty text-muted-foreground">{lead}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

export function Rows({ children, label }: { children: ReactNode; label?: string }) {
  return (
    <ul aria-label={label} className="grid min-w-0 border-t border-border *:border-b *:border-border">
      {children}
    </ul>
  )
}

export function Row({
  title,
  detail,
  note,
  end,
  children,
}: {
  title: ReactNode
  detail?: ReactNode
  note?: ReactNode
  end?: ReactNode
  children?: ReactNode
}) {
  return (
    <li className="flex min-h-13 min-w-0 items-center gap-2 py-2.5 max-md:items-start">
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="grid min-w-0 flex-1 basis-52 gap-px">
          <p dir="auto" className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
            {title}
          </p>
          {detail && <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{detail}</p>}
          {note}
        </div>
        {children && <div className="flex max-w-full min-w-0 items-center gap-2">{children}</div>}
      </div>
      {end}
    </li>
  )
}

/** What is wrong with a row, said under its name. */
export function Trouble({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <p className="mt-1.5 flex min-w-0 items-start gap-1.5 text-xs">
      <TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0 text-danger" />
      <span className="min-w-0 text-pretty">
        <span className="font-medium text-danger">{title}</span> {children}
      </span>
    </p>
  )
}
