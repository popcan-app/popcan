import {
  Button,
  Dialog,
  DialogContent,
  Field,
  IconButton,
  Input,
  LoadError,
  OutputLog,
  ScrollArea,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from "@popcan/ui"
import { RotateCw } from "lucide-react"
import { useState } from "react"
import { devicesLogs, type Device } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t, type MessageKey } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { isLogLevel, LOG_LEVELS, logLines, logPackage, type LogLevel } from "../lib/devices-model"
import { preciseClock } from "../lib/format"
import { useQuery } from "../lib/use-query"

const MAX_ENTRIES = 500
const ALL = "all"

const LEVEL_LABELS: Record<LogLevel, MessageKey> = {
  V: "devices.logs.levels.verbose",
  D: "devices.logs.levels.debug",
  I: "devices.logs.levels.info",
  W: "devices.logs.levels.warn",
  E: "devices.logs.levels.error",
  F: "devices.logs.levels.fatal",
}

function LogsView({ device }: { device: Device }) {
  const [level, setLevel] = useState<LogLevel | undefined>()
  const [pkgText, setPkgText] = useState("")
  const [applied, setApplied] = useState("")
  const pkg = logPackage(applied)
  const logs = useQuery(`device-logs:${device.id}:${level ?? ""}:${pkg === null ? "?" : (pkg ?? "")}`, () =>
    pkg === null
      ? Promise.resolve({ entries: [], truncated: false })
      : devicesLogs({ id: device.id, level, package: pkg, max: MAX_ENTRIES }),
  )
  const unsupported = logs.error instanceof ApiError && logs.error.status === 501
  const missingApp = logs.error instanceof ApiError && logs.error.status === 404 && pkg !== undefined
  return (
    <div className="grid min-w-0 gap-3">
      <form
        className="flex min-w-0 flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (pkgText === applied) logs.reload()
          else setApplied(pkgText)
        }}
      >
        <Field label={t("devices.logs.level")} className="w-40">
          <Select value={level ?? ALL} onValueChange={(v) => setLevel(isLogLevel(v) ? v : undefined)}>
            <SelectTrigger />
            <SelectContent>
              <SelectItem value={ALL}>{t("devices.logs.levels.all")}</SelectItem>
              {LOG_LEVELS.map((l) => (
                <SelectItem key={l} value={l}>
                  {t(LEVEL_LABELS[l])}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field
          label={t("devices.logs.package")}
          className="min-w-0 flex-1"
          error={
            pkg === null ? t("devices.logs.packageInvalid") : missingApp ? t("devices.logs.packageMissing") : undefined
          }
        >
          <Input
            value={pkgText}
            maxLength={255}
            placeholder={t("devices.logs.packagePlaceholder")}
            spellCheck={false}
            dir="ltr"
            onChange={(e) => setPkgText(e.currentTarget.value)}
          />
        </Field>
        <IconButton type="submit" label={t("devices.logs.refresh")} disabled={logs.loading}>
          <RotateCw />
        </IconButton>
      </form>
      {unsupported ? (
        <p className="text-muted-foreground">{t("devices.logs.unsupported")}</p>
      ) : logs.error && !missingApp ? (
        <LoadError {...kitProps.loadError} onRetry={logs.reload} retrying={logs.loading} />
      ) : (
        <>
          <ScrollArea label={t("devices.logs.label", { name: device.name })} className="max-h-[55dvh] min-w-0">
            <OutputLog
              {...kitProps.outputLog}
              label={t("devices.logs.label", { name: device.name })}
              lines={logLines(logs.data?.entries ?? [], preciseClock)}
              maxLines={MAX_ENTRIES}
              empty={
                <p className="px-3 text-muted-foreground">
                  {logs.loading ? t("devices.logs.loading") : t("devices.logs.empty")}
                </p>
              }
            />
          </ScrollArea>
          {logs.data?.truncated ? (
            <p className="text-muted-foreground tabular-nums">
              {t("devices.logs.truncated", { count: logs.data.entries.length })}
            </p>
          ) : null}
        </>
      )}
    </div>
  )
}

export function DeviceLogs({ device, running }: { device: Device; running: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        size="sm"
        variant="flat"
        disabled={!running}
        title={running ? undefined : t("devices.logs.asleep")}
        onClick={() => setOpen(true)}
      >
        {t("devices.logs.show")}
      </Button>
      {running ? null : <p className="text-muted-foreground">{t("devices.logs.asleep")}</p>}
      <Dialog open={open && running} onOpenChange={setOpen}>
        <DialogContent
          {...kitProps.dialogContent}
          size="lg"
          title={t("devices.logs.dialogTitle", { name: device.name })}
          description={t("devices.logs.description")}
        >
          {open && running ? <LogsView device={device} /> : null}
        </DialogContent>
      </Dialog>
    </>
  )
}
