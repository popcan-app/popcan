import { Button, Dialog, DialogContent } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { netExitSpeed, type ExitView, type Throughput } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errText } from "./errors"
import { ErrorNote } from "./parts"
import { speedRows } from "./speed-model"
import { SpeedServer } from "./speed-server"

export function SpeedDialog({ exit, onClose, onDone }: { exit: ExitView; onClose: () => void; onDone: () => void }) {
  const [result, setResult] = useState<Throughput>()
  const [error, setError] = useState<string>()
  const [running, setRunning] = useState(false)
  const abort = useRef<AbortController | undefined>(undefined)
  useEffect(() => () => abort.current?.abort(), [])
  const run = () => {
    abort.current?.abort()
    const ctl = new AbortController()
    abort.current = ctl
    setRunning(true)
    setError(undefined)
    netExitSpeed({ id: exit.id }, { signal: ctl.signal })
      .then((r) => {
        if (!ctl.signal.aborted) setResult(r)
      })
      .catch((e: unknown) => {
        if (!ctl.signal.aborted) setError(errText(e))
      })
      .finally(() => {
        if (abort.current === ctl) {
          abort.current = undefined
          setRunning(false)
          onDone()
        }
      })
  }
  const close = () => {
    abort.current?.abort()
    onClose()
  }
  const rows = speedRows(result)
  return (
    <Dialog open onOpenChange={(o) => !o && close()}>
      <DialogContent {...kitProps.dialogContent} title={t("internet.vpn.menu.speedTest")} description={exit.name}>
        <ErrorNote text={error} />
        <dl className="grid min-w-0 grid-cols-2 gap-3" aria-busy={running || undefined}>
          <div className="grid min-w-0 gap-0.5 rounded-md bg-surface-2 p-3">
            <dt className="text-xs text-muted-foreground">{t("ui.vpnConnectionCard.received")}</dt>
            <dd className="truncate text-lg font-semibold tabular-nums">{rows.received}</dd>
          </div>
          <div className="grid min-w-0 gap-0.5 rounded-md bg-surface-2 p-3">
            <dt className="text-xs text-muted-foreground">{t("ui.vpnConnectionCard.sent")}</dt>
            <dd className="truncate text-lg font-semibold tabular-nums">{rows.sent}</dd>
          </div>
        </dl>
        <SpeedServer />
        <div className="flex justify-end gap-2">
          <Button onClick={close}>{t("common.action.cancel")}</Button>
          <Button variant="primary" loading={running} disabled={running} onClick={run}>
            {t("internet.vpn.menu.speedTest")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
