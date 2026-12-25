import { Button } from "@popcan/ui"
import { Pause } from "lucide-react"
import { t } from "../i18n"
import { AGENTS_PATH } from "../pages/addresses"
import type { Go } from "./sidebar"

/** Stands above every page while the owner has stopped all agents. */
export function PausedLine({ go }: { go: Go }) {
  return (
    <div className="flex min-h-11 min-w-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-border px-5 py-1.5 text-sm">
      <Pause aria-hidden className="size-4 shrink-0 text-warn" />
      <span className="min-w-0 flex-1">{t("shell.paused.text")}</span>
      <Button variant="ghost" className="bg-hover max-md:min-h-11" onClick={() => go(AGENTS_PATH)}>
        {t("shell.paused.open")}
      </Button>
    </div>
  )
}
