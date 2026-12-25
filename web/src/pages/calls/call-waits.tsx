import {
  Button,
  Callout,
  CopyField,
  Dialog,
  DialogContent,
  Field,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from "@popcan/ui"
import { PhoneIncoming, TriangleExclamationPoint } from "lucide-react"
import { useEffect, useRef, useState, type FormEvent } from "react"
import {
  callsWaitsClose,
  callsWaitsCode,
  callsWaitsList,
  callsWaitsOpen,
  type CallWait,
  type NumbersLine,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, errorText } from "../../lib/act"
import type { WaitMode } from "../../lib/call-wire"
import { clock } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { usePhone } from "../../shell/phone"
import { goodCode, hearable, timeLeft } from "./call-waits-model"
import { shortLabel } from "../numbers/numbers-model"

const modes: readonly WaitMode[] = ["number", "voice", "unknown"]
const warnIcon = <TriangleExclamationPoint />
const waitIcon = <PhoneIncoming />

export function WaitForCall({ lines }: { lines: readonly NumbersLine[] }) {
  const { snapshot } = usePhone()
  const [open, setOpen] = useState(false)
  const waits = useQuery("calls:waits", () => callsWaitsList())
  const { reload } = waits
  const stamp = [
    ...snapshot.waits.map((w) => w.id),
    ...snapshot.calls.flatMap((c) => (c.wait ? [c.id + c.state] : [])),
  ].join()
  const shown = useRef(stamp)
  useEffect(() => {
    if (shown.current === stamp) return
    shown.current = stamp
    reload()
  }, [stamp, reload])
  const items = waits.data?.items ?? []
  return (
    <div className="grid min-w-0 gap-2">
      <div>
        <Button onClick={() => setOpen(true)}>
          <PhoneIncoming aria-hidden />
          {t("callsp.wait.action")}
        </Button>
      </div>
      {items.map((w) => (
        <WaitCard key={w.id} wait={w} line={lines.find((l) => l.id === w.line)} onChanged={waits.reload} />
      ))}
      {open && <WaitDialog lines={lines} onClose={() => setOpen(false)} onOpened={waits.reload} />}
    </div>
  )
}

function WaitCard({ wait, line, onChanged }: { wait: CallWait; line?: NumbersLine; onChanged: () => void }) {
  const now = useNow(1000)
  const { snapshot, listen } = usePhone()
  const [code, setCode] = useState("")
  const [sent, setSent] = useState(false)
  const [error, setError] = useState<string>()
  const left = timeLeft(wait.until, now + snapshot.clockMs)
  if (left === undefined) return null
  const live = hearable(snapshot.calls, wait.id)
  const run = (p: Promise<unknown>, done: () => void) => {
    setError(undefined)
    p.then(done).catch((e: unknown) => setError(errorText(e)))
  }
  const give = (e: FormEvent) => {
    e.preventDefault()
    run(callsWaitsCode({ id: wait.id }, { code }), () => {
      setCode("")
      setSent(true)
    })
  }
  return (
    <Callout
      tone="info"
      icon={waitIcon}
      title={t("callsp.wait.open", { line: line ? shortLabel(line) : wait.line, time: left })}
      actions={
        <>
          {live && snapshot.hearing !== live.id && (
            <Button size="sm" variant="primary" disabled={!!snapshot.pending} onClick={() => listen(live.id)}>
              {t("callsp.dock.listen")}
            </Button>
          )}
          <Button size="sm" onClick={() => run(callsWaitsClose({ id: wait.id }), onChanged)}>
            {wait.calls.length > 0 ? t("callsp.wait.done") : t("callsp.wait.cancel")}
          </Button>
        </>
      }
    >
      <div className="grid min-w-0 gap-2">
        <p>{t(`callsp.wait.mode.${wait.mode}Hint`)}</p>
        {wait.for === "agent" && (
          <p>{wait.site ? t("callsp.wait.taskSite", { site: wait.site }) : t("callsp.wait.task")}</p>
        )}
        {wait.calls.map((c) => (
          <div key={c.call} className="grid min-w-0 gap-1">
            <span className="text-xs text-muted-foreground">
              {t("callsp.wait.call", { time: clock(Math.floor(c.at / 1000)) })}
              {c.answered && ` · ${t("callsp.wait.answered")}`}
            </span>
            {c.number ? (
              <CopyField {...kitProps.copyField} label={t("callsp.wait.code.copy")} value={c.number} onCopy={copy} />
            ) : (
              <span>{t("callsp.wait.hidden")}</span>
            )}
          </div>
        ))}
        {wait.for === "agent" && (
          <form className="flex min-w-0 items-end gap-2" autoComplete="off" onSubmit={give}>
            <Field label={t("callsp.wait.code.label")} className="min-w-0 flex-1">
              <Input
                dir="ltr"
                className="font-mono"
                maxLength={30}
                autoComplete="off"
                value={code}
                onChange={(e) => {
                  setCode(e.target.value)
                  setSent(false)
                }}
              />
            </Field>
            <Button type="submit" size="sm" disabled={!goodCode(code)}>
              {t("callsp.wait.code.send")}
            </Button>
          </form>
        )}
        {sent && <p role="status">{t("callsp.wait.code.sent")}</p>}
        {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      </div>
    </Callout>
  )
}

function waitProblem(err: unknown, from: string): string {
  if (err instanceof ApiError && err.status === 429) return t("callsp.wait.full")
  if (err instanceof ApiError && err.status === 422 && from.trim()) return t("callsp.wait.from.invalid")
  return errorText(err)
}

function WaitDialog({
  lines,
  onClose,
  onOpened,
}: {
  lines: readonly NumbersLine[]
  onClose: () => void
  onOpened: () => void
}) {
  const [line, setLine] = useState(lines[0]?.id ?? "")
  const [mode, setMode] = useState<WaitMode>("unknown")
  const [from, setFrom] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(undefined)
    callsWaitsOpen({ line, mode, from: from.trim() || undefined })
      .then(() => {
        onOpened()
        onClose()
      })
      .catch((err: unknown) => setError(waitProblem(err, from)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("callsp.wait.title")}>
        <form className="grid gap-3" autoComplete="off" onSubmit={submit}>
          <p className="text-sm text-muted-foreground">{t("callsp.wait.hint")}</p>
          <Field label={t("callsp.trunk.field.line")}>
            <Select value={line} onValueChange={setLine}>
              <SelectTrigger aria-label={t("callsp.trunk.field.line")} />
              <SelectContent>
                {lines.map((l) => (
                  <SelectItem key={l.id} value={l.id}>
                    {shortLabel(l)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("callsp.wait.mode.label")} description={t(`callsp.wait.mode.${mode}Hint`)}>
            <Select value={mode} onValueChange={(v) => setMode(modes.find((m) => m === v) ?? "unknown")}>
              <SelectTrigger aria-label={t("callsp.wait.mode.label")} />
              <SelectContent>
                {modes.map((m) => (
                  <SelectItem key={m} value={m}>
                    {t(`callsp.wait.mode.${m}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("callsp.wait.from.label")} description={t("callsp.wait.from.hint")}>
            <Input
              dir="ltr"
              type="tel"
              className="font-mono"
              maxLength={64}
              value={from}
              onChange={(e) => setFrom(e.target.value)}
            />
          </Field>
          {error && <Callout tone="danger" icon={warnIcon} title={error} />}
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy || !line}>
              {t("callsp.wait.start")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
