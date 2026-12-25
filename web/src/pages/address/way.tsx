import { cn } from "@popcan/ui"
import { X } from "lucide-react"
import { t } from "../../i18n"

export type LinkState = "open" | "broken" | "busy" | "off"

export interface WayNode {
  label: string
  note?: string
}

const lines: Record<LinkState, string> = {
  open: "border-t-2 border-foreground/60",
  broken: "border-t-2 border-dashed border-danger",
  busy: "border-t-2 border-dashed border-agent motion-safe:animate-live-pulse",
  off: "border-t-2 border-dashed border-control",
}

function Line({ state }: { state: LinkState }) {
  const line = <span className={cn("min-w-0 flex-1", lines[state])} />
  return (
    <span className="flex min-w-2 flex-1 items-center gap-1">
      {line}
      {state === "broken" && (
        <>
          <X className="size-4 shrink-0 text-danger" strokeWidth={2.5} />
          {line}
        </>
      )}
    </span>
  )
}

const dot = (on: boolean) => (
  <span
    className={cn("size-3 shrink-0 rounded-full", on ? "bg-foreground" : "inset-ring-2 inset-ring-muted-foreground")}
  />
)

const SIDES = ["pe-2 text-start", "px-1 text-center", "ps-2 text-end"] as const

export function Way({
  nodes,
  links,
}: {
  nodes: readonly [WayNode, WayNode, WayNode]
  links: readonly [LinkState, LinkState]
}) {
  return (
    <div className="grid min-w-0 gap-3">
      <div aria-hidden className="flex h-4 items-center gap-1.5">
        {dot(links[0] !== "off")}
        <Line state={links[0]} />
        {dot(links.includes("open"))}
        <Line state={links[1]} />
        {dot(true)}
      </div>
      <ol aria-label={t("settings.address.way.label")} className="grid min-w-0 grid-cols-3">
        {nodes.map((node, i) => {
          const link = links[i]
          return (
            <li key={node.label} className={cn("grid min-w-0 content-start gap-0.5", SIDES[i])}>
              <span className="text-base font-medium [overflow-wrap:anywhere]">{node.label}</span>
              {node.note && <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{node.note}</span>}
              {link && <span className="sr-only">{t(`settings.address.way.${link}`)}</span>}
            </li>
          )
        })}
      </ol>
    </div>
  )
}

export function CloudflareWay({
  links,
  reads,
  still,
}: {
  links: readonly [LinkState, LinkState]
  reads?: boolean
  still?: boolean
}) {
  return (
    <Way
      links={links}
      nodes={[
        { label: t("settings.address.way.browser") },
        {
          label: t("settings.address.way.cloudflare"),
          note: t(reads ? "settings.address.way.reads" : "settings.address.way.account"),
        },
        {
          label: t("settings.address.way.panel"),
          note: reads ? t("settings.address.way.noPort") : still ? t("settings.address.way.as") : undefined,
        },
      ]}
    />
  )
}
