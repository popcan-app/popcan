import { cn } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useMemo, useState } from "react"
import { statsGet, statsSent, type StatsBatch } from "../../api/api.gen"
import { t } from "../../i18n"
import { dateTime } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { useHead } from "./head"
import { settingsPath } from "./map"
import { Group, Quiet } from "./quiet"
import { Batch, Example, NeverSent } from "./sent-parts"

function One({ batch, first }: { batch: StatsBatch; first: boolean }) {
  const [open, setOpen] = useState(first)
  const id = useId()
  return (
    <li className="min-w-0">
      <h4>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={open ? id : undefined}
          onClick={() => setOpen(!open)}
          className="flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          <span className="min-w-0 flex-1">{t("stats.sent.batch", { date: dateTime(batch.sentAt) })}</span>
          <ChevronDown
            aria-hidden
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-180",
            )}
          />
        </button>
      </h4>
      {open && (
        <div id={id} className="pb-5">
          <Batch body={batch.body} />
        </div>
      )}
    </li>
  )
}

function None() {
  const status = useQuery("stats", () => statsGet()).data
  return (
    <div className="grid min-w-0 gap-4 pt-2">
      <Quiet>
        {t("stats.sent.empty")}. {t(status && !status.on ? "stats.sent.emptyOff" : "stats.sent.emptyText")}
      </Quiet>
      <Example />
    </div>
  )
}

/** The last batches of statistics as popcan.app got them, or an example before the first one. */
export function Sent() {
  useHead(
    useMemo(
      () => ({
        description: t("stats.sent.lead"),
        parent: { label: t("settings.map.popcan.label"), onBack: () => navigate(settingsPath("advanced/popcan")) },
      }),
      [],
    ),
  )
  const sent = useQuery("stats-sent", () => statsSent())
  return (
    <>
      <Group title={t("stats.sent.label")} description={t("stats.sent.never")}>
        <Loaded q={sent}>
          {({ items }) =>
            items.length === 0 ? (
              <None />
            ) : (
              <ul className="grid min-w-0 divide-y divide-border">
                {items.map((b, i) => (
                  <One key={b.seq} batch={b} first={i === 0} />
                ))}
              </ul>
            )
          }
        </Loaded>
      </Group>
      <Group title={t("stats.never.title")}>
        <div className="py-2">
          <NeverSent />
        </div>
      </Group>
      <Quiet>{t("stats.sent.signed")}</Quiet>
    </>
  )
}
