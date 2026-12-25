import { Button } from "@popcan/ui"
import { MonitorPlay } from "lucide-react"
import { t } from "../i18n"
import { navigate } from "../lib/router"
import { useShellStatus } from "./status"

/** Opens the screen a run works on, while it works. */
export function WatchRun({ id }: { id: string }) {
  const run = useShellStatus().data?.activity.live.find((r) => r.id === id)
  if (!run) return null
  return (
    <Button size="sm" onClick={() => navigate(`/phone?display=${run.display}`)}>
      <MonitorPlay aria-hidden />
      <span className="truncate">{t("ui.liveRunCard.watchLabel")}</span>
    </Button>
  )
}
