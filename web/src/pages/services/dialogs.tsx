import { Button, CodeBlock, Dialog, DialogClose, DialogContent, Field, Input, TextButton } from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { mcpServiceKeyCreate, type McpService, type McpServiceLimits, type McpServiceTool } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, errorText } from "../../lib/act"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { settingsPath } from "../settings/map"
import { Copy, Facts, touch, useCopy } from "./bits"
import {
  argsOf,
  asksEvery,
  canSend,
  codeOf,
  configOf,
  fixedOf,
  isMail,
  limitOf,
  LIMITS,
  MAX_KEYS,
  newWords,
  toolTitle,
  usesOf,
  type Names,
} from "./model"

const focusCopy = (root: ParentNode | null) => root?.querySelector<HTMLElement>('[data-slot="copy-button"]')?.focus()

function Window({
  title,
  about,
  copyFirst = false,
  footer,
  onClose,
  children,
}: {
  title: string
  about?: string
  copyFirst?: boolean
  footer?: ReactNode
  onClose: () => void
  children: ReactNode
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={title}
        description={about}
        className={touch}
        onOpenAutoFocus={
          copyFirst
            ? (e) => {
                e.preventDefault()
                if (e.currentTarget instanceof HTMLElement) focusCopy(e.currentTarget)
              }
            : undefined
        }
        footer={
          footer ?? (
            <DialogClose asChild>
              <Button variant="neutral">{t("services.done")}</Button>
            </DialogClose>
          )
        }
      >
        {children}
      </DialogContent>
    </Dialog>
  )
}

function FileSetup({ name, url }: { name: string; url: string }) {
  const [open, setOpen] = useState(false)
  const { state, copy } = useCopy()
  const box = useRef<HTMLDivElement>(null)
  const label = t("services.file.title")
  return (
    <div ref={box} className="grid min-w-0 gap-2">
      <TextButton aria-expanded={open} onClick={() => setOpen(!open)} className="justify-self-start">
        {t(open ? "services.file.hide" : "services.file.open")}
      </TextButton>
      <Collapse open={open}>
        <CodeBlock
          {...kitProps.codeBlock}
          label={label}
          title={label}
          code={configOf(name, url)}
          language="json"
          wrap
          copied={state === "copied"}
          copyLabel={t("services.copy.what", { what: "file" })}
          onCopy={(code) => copy(code, box.current?.querySelector<HTMLElement>("pre"))}
        />
        <p role="alert" className="pt-2 text-sm text-warn empty:hidden">
          {state === "failed" ? t("services.copy.failed") : ""}
        </p>
        <p className="pt-2 text-xs text-muted-foreground">{t("services.file.about")}</p>
      </Collapse>
    </div>
  )
}

export function ConnectDialog({ service, url, onClose }: { service: McpService; url: string; onClose: () => void }) {
  return (
    <Window
      copyFirst
      title={t("services.connect.title")}
      about={t("services.connect.about", { title: service.title })}
      onClose={onClose}
    >
      <div className="grid min-w-0 gap-5 pt-2">
        <ol className="grid min-w-0 list-decimal gap-1.5 ps-4.5 text-sm marker:text-muted-foreground">
          <li>{t("services.connect.key")}</li>
          <li>{t("services.connect.add")}</li>
          <li>{t("services.connect.sign")}</li>
        </ol>
        <Copy what="address" label={t("services.keys.address")} value={url} />
        <FileSetup name={service.name} url={url} />
        <p className="border-t border-border pt-4 text-xs text-muted-foreground">
          {t("services.connect.reach")}{" "}
          <TextButton className="max-md:min-h-0!" onClick={() => navigate(settingsPath("address"))}>
            {t("services.connect.open")}
          </TextButton>
        </p>
      </div>
    </Window>
  )
}

export function KeyDialog({
  service,
  url,
  onMade,
  onClose,
}: {
  service: McpService
  url: string
  onMade: () => void
  onClose: () => void
}) {
  const [name, setName] = useState("")
  const [made, setMade] = useState<{ name: string; key: string }>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const [warned, setWarned] = useState(false)
  const body = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (made) focusCopy(body.current)
  }, [made])
  const create = (e: FormEvent) => {
    e.preventDefault()
    const clean = name.trim()
    if (busy) return
    if (!clean) return setError(t("services.key.error.name"))
    if (service.keys.length >= MAX_KEYS) return setError(t("services.key.error.full"))
    setBusy(true)
    mcpServiceKeyCreate({ name: service.name }, { name: clean })
      .then((k) => {
        setMade({ name: k.name, key: k.key })
        onMade()
      })
      .catch((err: unknown) => setError(codeOf(err) === "full" ? t("services.key.error.full") : errorText(err)))
      .finally(() => setBusy(false))
  }
  if (!made)
    return (
      <Window
        title={t("services.keys.new")}
        about={t("services.key.about", { title: service.title })}
        onClose={onClose}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button type="submit" form="service-key" variant="neutral" loading={busy}>
              {t("services.key.create")}
            </Button>
          </>
        }
      >
        <form id="service-key" noValidate onSubmit={create} className="pt-2">
          <Field label={t("services.key.for")} error={error}>
            <Input
              autoFocus
              maxLength={80}
              placeholder={t("services.key.placeholder")}
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                setError(undefined)
              }}
            />
          </Field>
        </form>
      </Window>
    )
  const close = () => (copied || warned ? onClose() : setWarned(true))
  return (
    <Window
      title={t("services.key.made", { name: made.name })}
      about={t("services.key.once")}
      onClose={close}
      footer={
        <Button variant="neutral" onClick={close}>
          {t(warned && !copied ? "services.key.anyway" : "services.done")}
        </Button>
      }
    >
      <div ref={body} className="grid min-w-0 gap-5 pt-2">
        <div className="grid min-w-0 gap-3">
          <div className="grid min-w-0 gap-1">
            <span aria-hidden className="text-xs text-muted-foreground">
              {t("services.key.label")}
            </span>
            <Copy what="key" label={t("services.key.label")} value={made.key} onCopied={() => setCopied(true)} />
          </div>
          <div className="grid min-w-0 gap-1">
            <span aria-hidden className="text-xs text-muted-foreground">
              {t("services.keys.address")}
            </span>
            <Copy what="address" label={t("services.keys.address")} value={url} />
          </div>
        </div>
        <p className="text-sm [overflow-wrap:anywhere]">{t("services.key.how", { name: made.name })}</p>
        <FileSetup name={service.name} url={url} />
        <p role="status" className="text-sm font-medium text-warn empty:hidden">
          {warned && !copied ? t("services.key.warn") : ""}
        </p>
      </div>
    </Window>
  )
}

export function ToolDialog({
  tool,
  service,
  names,
  now,
  onClose,
}: {
  tool: McpServiceTool
  service: McpService
  names: Names
  now: number
  onClose: () => void
}) {
  const { check } = service
  const failed = check !== undefined && !check.ok && check.tool === tool.name ? check.at : undefined
  const fresh = newWords(tool)
  const args = argsOf(tool)
  const fixed = fixedOf(tool, names)
  const asks = asksEvery(tool)
    ? "services.one.asksEvery"
    : tool.sends.length > 0 || tool.sendsTo?.length
      ? "services.one.asksPast"
      : tool.state === "waiting"
        ? "services.one.asksOnce"
        : "services.one.asksNo"
  return (
    <Window title={toolTitle(tool)} about={tool.ready ? undefined : tool.description} onClose={onClose}>
      <div className="grid min-w-0 gap-4 pt-1">
        <Facts
          items={[
            [t("services.one.uses"), usesOf(tool) || t("services.one.nothing")],
            fresh.length > 0 && [
              t("services.one.new"),
              <span key="new" className="font-medium">
                {fresh.join(", ")}
              </span>,
            ],
            [t("services.one.sends"), args.length > 0 ? args.join(", ") : t("services.one.nothing")],
            ...fixed.map((f) => [t("services.one.fixed", { name: f.name }), f.value] as const),
            failed !== undefined && [
              t("services.one.check"),
              t("services.one.checkFailed", { time: dayTime(failed, now) }),
            ],
            [t("services.one.changes"), t(tool.mutates ? "services.one.changesYes" : "services.one.changesNo")],
            [t("services.one.asks"), t(asks)],
            [
              t("services.one.name"),
              <span key="name" className="font-mono text-xs" dir="ltr">
                {tool.name}
              </span>,
            ],
          ]}
        />
        {check && check.tool !== tool.name && (
          <p className="text-sm text-muted-foreground">{t("services.one.unchecked")}</p>
        )}
        {fixed.length > 0 && <p className="text-sm text-muted-foreground">{t("services.one.fixedAbout")}</p>}
        {tool.function && tool.state === "ready" && (
          <p className="text-sm text-muted-foreground">{t("services.one.again")}</p>
        )}
      </div>
    </Window>
  )
}

export function LimitsDialog({
  service,
  onSave,
  onClose,
}: {
  service: McpService
  onSave: (limits: McpServiceLimits) => Promise<unknown>
  onClose: () => void
}) {
  const { limits, tools } = service
  const [draft, setDraft] = useState({
    perMinute: String(limits.perMinute),
    perDay: String(limits.perDay),
    sendsPerDay: String(limits.sendsPerDay),
  })
  const [checked, setChecked] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const save = (e: FormEvent) => {
    e.preventDefault()
    setChecked(true)
    const perMinute = limitOf("perMinute", draft.perMinute)
    const perDay = limitOf("perDay", draft.perDay)
    const sendsPerDay = limitOf("sendsPerDay", draft.sendsPerDay)
    if (perMinute === undefined || perDay === undefined || sendsPerDay === undefined || busy) return
    setBusy(true)
    onSave({ perMinute, perDay, sendsPerDay })
      .then(onClose)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  const field = (id: keyof typeof LIMITS, label: string, description?: string) => {
    const [min, max] = LIMITS[id]
    return (
      <Field
        label={label}
        description={description}
        error={checked && limitOf(id, draft[id]) === undefined ? t("services.limits.bad", { min, max }) : undefined}
      >
        <Input
          inputMode="numeric"
          className="max-w-36 tabular-nums"
          value={draft[id]}
          onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}
        />
      </Field>
    )
  }
  return (
    <Window
      title={t("services.page.limits")}
      about={t("services.limits.about")}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          <Button type="submit" form="service-limits" variant="neutral" loading={busy}>
            {t("common.action.save")}
          </Button>
        </>
      }
    >
      <form id="service-limits" noValidate onSubmit={save} className="grid min-w-0 gap-4 pt-2">
        {field("perMinute", t("services.limits.minute"))}
        {field("perDay", t("services.limits.day"))}
        {canSend(tools) && field("sendsPerDay", t("services.limits.sends"), t("services.limits.sendsAbout"))}
        <ErrorLine text={error} />
      </form>
    </Window>
  )
}

export function BrokenDialog({ service, now, onClose }: { service: McpService; now: number; onClose: () => void }) {
  const { check } = service
  if (!check) return null
  return (
    <Window title={t("services.fail.what")} onClose={onClose}>
      <div className="grid min-w-0 gap-4 pt-1">
        <Facts
          items={[
            check.at !== undefined && [
              t("services.broken.failed"),
              t("services.broken.at", { time: dayTime(check.at, now) }),
            ],
            [t("services.broken.tool"), check.tool],
            [
              t("services.broken.reason"),
              t(check.class === "broken" ? "services.broken.code" : "services.broken.answer"),
            ],
            [t("services.broken.told"), t("services.broken.toldAbout")],
            [t("services.broken.next"), t("services.broken.nextAt", { time: dayTime(check.next, now) })],
          ]}
        />
        <p className="text-sm text-muted-foreground">{t("services.broken.kept")}</p>
      </div>
    </Window>
  )
}

export function ReceiverDialog({
  start,
  onSave,
  onClose,
}: {
  start: string
  onSave: (to: string) => Promise<unknown>
  onClose: () => void
}) {
  const [to, setTo] = useState(start)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const save = (e: FormEvent) => {
    e.preventDefault()
    const clean = to.trim()
    if (busy) return
    if (!isMail(clean)) return setError(t("services.build.error.address"))
    setBusy(true)
    onSave(clean)
      .then(onClose)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  return (
    <Window
      title={t("services.receiver.title")}
      about={t("services.receiver.about")}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          <Button type="submit" form="service-receiver" variant="neutral" loading={busy}>
            {t("common.action.save")}
          </Button>
        </>
      }
    >
      <form id="service-receiver" noValidate onSubmit={save} className="pt-2">
        <Field label={t("services.fix.to")} error={error}>
          <Input
            autoFocus
            type="email"
            dir="ltr"
            maxLength={200}
            placeholder="name@example.net"
            value={to}
            onChange={(e) => {
              setTo(e.target.value)
              setError(undefined)
            }}
          />
        </Field>
      </form>
    </Window>
  )
}
