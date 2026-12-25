import { cn, LinkRow, SettingsRow, type LinkRowProps, type SettingsRowProps } from "@popcan/ui"
import { CircleAlert, TriangleAlert } from "lucide-react"
import { useId, type ReactNode } from "react"
import { settingsList, settingsPut } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"

export interface Settings {
  value: (key: string) => string | undefined
  changed: (key: string) => number | undefined
  put: (key: string, value: string) => Promise<boolean>
  reload: () => void
}

export function useSettings(): Settings {
  const q = useQuery("numbers:settings", () => settingsList())
  return {
    value: (key) => q.data?.find((s) => s.key === key)?.value,
    changed: (key) => q.data?.find((s) => s.key === key)?.changed,
    put: (key, value) =>
      attempt(async () => {
        await settingsPut({ key }, { value })
        q.reload()
      }),
    reload: q.reload,
  }
}

/** Room for a finger around the small controls of a narrow page. */
export const touch =
  "max-md:[&_[data-slot=switch]]:before:-inset-3 max-md:[&_[data-slot=radio-group-item]>button]:before:-inset-3 max-md:[&_[data-slot=radio-group-item]_label]:-my-1.5 max-md:[&_[data-slot=radio-group-item]_label]:py-1.5"

export const soft = { variant: "ghost", className: "bg-hover" } as const

export const wideSelect = "min-h-8 w-full max-w-none"

export function Section({
  part,
  title,
  lead,
  hideTitle,
  children,
}: {
  part?: string
  title: string
  lead?: ReactNode
  hideTitle?: boolean
  children: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} data-part={part} className="grid min-w-0 scroll-mt-6 gap-3">
      <div className="grid min-w-0 gap-1">
        <h2 id={id} className={cn("text-title font-medium", hideTitle && "sr-only")}>
          {title}
        </h2>
        {lead && <p className="max-w-[68ch] text-sm text-pretty text-muted-foreground">{lead}</p>}
      </div>
      {children}
    </section>
  )
}

export function Rows({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("grid min-w-0 divide-y divide-border border-y border-border", className)}>{children}</div>
}

export function Row({ className, ...props }: SettingsRowProps) {
  return <SettingsRow className={cn("min-h-13 px-0 py-3 max-md:[&>div:first-child]:basis-32", className)} {...props} />
}

export const openRow = "-mx-3 min-h-13 w-[calc(100%+1.5rem)] px-3! py-3 max-md:min-h-14"

export function OpenRow({ className, ...props }: LinkRowProps) {
  return (
    <div className="min-w-0">
      <LinkRow as="div" {...props} className={cn(openRow, className)} />
    </div>
  )
}

export function Wrong({ children, tone = "danger" }: { children: ReactNode; tone?: "danger" | "warn" }) {
  const Icon = tone === "danger" ? CircleAlert : TriangleAlert
  return (
    <p className={cn("flex min-w-0 items-start gap-1.5 text-sm", tone === "danger" ? "text-danger" : "text-warn")}>
      <Icon aria-hidden className="mt-0.5 size-3.5 shrink-0" />
      <span className="min-w-0 text-pretty [overflow-wrap:anywhere]">{children}</span>
    </p>
  )
}

export function Failed({ text }: { text: string | undefined }) {
  return (
    <div role="alert" className="empty:hidden">
      {text && <Wrong>{text}</Wrong>}
    </div>
  )
}

export function Quiet({ children, className }: { children: ReactNode; className?: string }) {
  return <p className={cn("text-sm leading-normal text-pretty text-muted-foreground", className)}>{children}</p>
}
