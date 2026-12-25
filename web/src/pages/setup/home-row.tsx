import { IconTile, NeedsYouAction, NeedsYouRow } from "@popcan/ui"
import { Smartphone } from "lucide-react"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import type { HomeNeed } from "../home-model"
import { stepName } from "./model"

const AROUND = 2 * Math.PI * 14

function Ring({ done, of }: { done: number; of: number }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden className="size-8 -rotate-90" fill="none" strokeWidth="4">
      <circle cx="16" cy="16" r="14" className="stroke-control" />
      <circle
        cx="16"
        cy="16"
        r="14"
        className="stroke-primary"
        strokeLinecap="round"
        strokeDasharray={`${(AROUND * done) / of} ${AROUND}`}
      />
    </svg>
  )
}

const STUCK = {
  host: "setup.home.phoneHost",
  space: "setup.home.phoneSpace",
  download: "setup.home.phoneDownload",
} as const

const COMES = { getting: "apps.phone.download.title", unpacking: "apps.phone.download.unpacking" } as const

/** What is left of the first setup, on Home. */
export function SetupRow({ need }: { need: Extract<HomeNeed, { kind: "setup" }> }) {
  const { open, of, stuck, download } = need
  const steps = t("setup.home.steps", {
    count: open.length,
    steps: new Intl.ListFormat("en", { type: "unit" }).format(open.map(stepName)),
  })
  return (
    <NeedsYouRow
      className="[&_[data-slot=needs-you-row-detail]>span]:whitespace-normal"
      title={t(stuck ? "setup.todo.phone" : "setup.home.title")}
      detail={stuck ? t(STUCK[stuck]) : download ? `${steps}. ${t(COMES[download])}` : steps}
      media={stuck ? <IconTile icon={<Smartphone />} tone="danger" /> : <Ring done={of - open.length} of={of} />}
      actions={
        <NeedsYouAction
          className="max-md:min-h-11"
          onClick={() => navigate(stuck ? "/setup?step=power" : `/setup?step=${open[0]}`)}
        >
          {t("setup.home.action")}
        </NeedsYouAction>
      }
    />
  )
}
