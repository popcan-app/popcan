import { cn } from "@popcan/ui"
import { PanelsTopLeft } from "lucide-react"
import type { PageInfo } from "../../api/api.gen"
import { t } from "../../i18n"
import { iconOf } from "../../lib/widget-icons"

const PAINTS = [
  "bg-app-green",
  "bg-app-teal",
  "bg-app-indigo",
  "bg-app-orange",
  "bg-app-purple",
  "bg-app-sky",
  "bg-app-pink",
  "bg-app-slate",
] as const

/** The same page always gets the same colour. */
export function paintOf(page: Pick<PageInfo, "skill" | "name">): string {
  let sum = 0
  for (const c of `${page.skill}/${page.name}`) sum = (sum * 31 + (c.codePointAt(0) ?? 0)) % 1_000_003
  return PAINTS[sum % PAINTS.length] ?? PAINTS[0]
}

export function Cover({ page }: { page: PageInfo }) {
  const quiet = page.paused || page.renderedAt === undefined
  return (
    <span
      aria-hidden
      className={cn(
        "squircle-strong flex aspect-[8/5] w-full overflow-hidden rounded-widget p-[1.5em] text-[0.875rem] max-md:text-[0.5625rem]",
        quiet ? "bg-surface-2 text-muted-foreground" : cn(paintOf(page), "text-app-ink"),
      )}
    >
      {page.renderedAt === undefined && !page.paused ? (
        <span className="mt-auto text-[1.4em]">{t("pages.own.cover.new")}</span>
      ) : (
        <span className="ms-auto -me-[2.6em] mt-auto -mb-[3em] [&_svg]:size-[13em] [&_svg]:stroke-[1.25]">
          {page.icon ? iconOf(page.icon) : <PanelsTopLeft />}
        </span>
      )}
    </span>
  )
}
