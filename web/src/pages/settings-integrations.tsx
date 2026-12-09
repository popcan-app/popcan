import {
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  LoadError,
  SettingsAction,
  SettingsGroup,
  SettingsRow,
  Switch,
} from "@popcan/ui"
import { Copy, Plus, Webhook as WebhookIcon } from "lucide-react"
import { useState } from "react"
import {
  webhooksCreate,
  webhooksDelete,
  webhooksList,
  webhooksTest,
  webhooksUpdate,
  type Webhook,
} from "../api/api.gen"
import { t, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { hookProblem, toggleEvent, WEBHOOK_EVENTS, webhookTone, type WebhookEvent } from "./settings-model"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

const eventName = (e: string) => tOr(`settings.panel.webhooks.event.${e}`, e)

function WebhookForm({
  hook,
  onSaved,
  onDeleted,
  onCreated,
}: {
  hook: Webhook | null
  onSaved: () => void
  onDeleted: () => void
  onCreated: (key: string) => void
}) {
  const [name, setName] = useState(hook?.name ?? "")
  const [url, setUrl] = useState("")
  const [enabled, setEnabled] = useState(hook?.enabled ?? true)
  const [events, setEvents] = useState<WebhookEvent[]>(
    hook ? WEBHOOK_EVENTS.filter((e) => hook.events.includes(e)) : [...WEBHOOK_EVENTS],
  )
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<{ text: string; bad: boolean }>()
  const problem = hookProblem(name, url, events, hook !== null)
  const run = (p: Promise<unknown>) => {
    setBusy(true)
    setNote(undefined)
    p.catch((err: unknown) => setNote({ text: errText(err), bad: true })).finally(() => setBusy(false))
  }
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (problem) return
        const body = { name: name.trim(), url: url.trim(), events, enabled }
        run(
          hook
            ? webhooksUpdate({ id: hook.id }, body).then(onSaved)
            : webhooksCreate(body).then((r) => onCreated(r.key)),
        )
      }}
    >
      <Field label={t("settings.panel.webhooks.name")}>
        <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={60} dir="auto" />
      </Field>
      <Field
        label={t("settings.panel.webhooks.url")}
        description={
          hook ? t("settings.panel.webhooks.urlKeep", { host: hook.host }) : t("settings.panel.webhooks.urlHint")
        }
        error={url && problem === "url" ? t("settings.panel.webhooks.urlBad") : undefined}
      >
        <Input value={url} onChange={(e) => setUrl(e.target.value)} maxLength={2048} autoComplete="off" />
      </Field>
      <fieldset className="grid gap-1.5">
        <legend className="mb-1 text-sm font-medium">{t("settings.panel.webhooks.events")}</legend>
        {WEBHOOK_EVENTS.map((e) => (
          <label key={e} className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={events.includes(e)}
              onCheckedChange={(on) => setEvents(toggleEvent(events, e, on === true))}
            />
            {eventName(e)}
          </label>
        ))}
      </fieldset>
      <label className="flex items-center justify-between gap-2 text-sm">
        {t("settings.panel.webhooks.enabled")}
        <Switch checked={enabled} onCheckedChange={setEnabled} />
      </label>
      {note ? (
        <p role="status" className={note.bad ? "text-sm text-danger" : "text-sm text-ok"}>
          {note.text}
        </p>
      ) : null}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {hook ? (
          <>
            <InlineConfirm
              {...kitProps.inlineConfirm}
              label={t("common.action.delete")}
              question={t("settings.panel.webhooks.deleteQuestion", { name: hook.name })}
              confirmLabel={t("common.action.delete")}
              disabled={busy}
              onConfirm={() => run(webhooksDelete({ id: hook.id }).then(onDeleted))}
            />
            <Button
              disabled={busy}
              onClick={() =>
                run(
                  webhooksTest({ id: hook.id }).then((r) =>
                    setNote(
                      r.ok
                        ? { text: t("settings.panel.webhooks.testOk"), bad: false }
                        : { text: t("settings.panel.webhooks.testFailed", { error: r.error ?? "" }), bad: true },
                    ),
                  ),
                )
              }
            >
              {t("settings.panel.webhooks.test")}
            </Button>
          </>
        ) : null}
        <span className="flex-1" />
        <Button type="submit" variant="primary" disabled={busy || problem !== undefined}>
          {hook ? t("common.action.save") : t("settings.integrations.webhooks.add")}
        </Button>
      </div>
    </form>
  )
}

function KeyOnce({ value, onDone }: { value: string; onDone: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="grid gap-3">
      <p className="text-sm text-muted-foreground">{t("settings.panel.webhooks.keyOnce")}</p>
      <code className="rounded-lg bg-hover px-3 py-2 font-mono text-xs [overflow-wrap:anywhere] select-text">
        {value}
      </code>
      <div className="flex justify-end gap-2">
        <Button onClick={() => void navigator.clipboard.writeText(value).then(() => setCopied(true))}>
          <Copy aria-hidden />
          {copied ? t("settings.panel.copied") : t("common.action.copy")}
        </Button>
        <Button variant="primary" onClick={onDone}>
          {t("common.action.done")}
        </Button>
      </div>
    </div>
  )
}

export function Integrations() {
  const list = useQuery("settings-webhooks", () => webhooksList())
  const [open, setOpen] = useState<Webhook | "new" | null>(null)
  const [key, setKey] = useState<string>()
  const close = () => {
    setOpen(null)
    setKey(undefined)
    list.reload()
  }
  const hook = open === "new" ? null : open
  return (
    <>
      <SettingsGroup title={t("settings.integrations.webhooks.title")}>
        {list.error && !list.data ? <LoadError {...kitProps.loadError} onRetry={list.reload} /> : null}
        {(list.data ?? []).map((w) => (
          <SettingsRow
            key={w.id}
            icon={<WebhookIcon />}
            iconTone={webhookTone(w)}
            label={<bdi className="truncate">{w.name}</bdi>}
            description={[
              w.host,
              w.enabled ? w.events.map(eventName).join(" · ") : t("settings.option.off"),
              w.failures > 0 ? t("settings.panel.webhooks.failures", { count: w.failures }) : "",
            ]
              .filter(Boolean)
              .join(" · ")}
          >
            <Button size="sm" variant="flat" onClick={() => setOpen(w)}>
              {t("common.action.edit")}
            </Button>
          </SettingsRow>
        ))}
        <SettingsAction hint={t("settings.panel.webhooks.hint")}>
          <Button size="sm" onClick={() => setOpen("new")}>
            <Plus aria-hidden />
            {t("settings.integrations.webhooks.add")}
          </Button>
        </SettingsAction>
      </SettingsGroup>
      <Dialog open={open !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent
          {...kitProps.dialogContent}
          title={
            key
              ? t("settings.panel.webhooks.key")
              : hook
                ? t("settings.panel.webhooks.edit", { name: hook.name })
                : t("settings.integrations.webhooks.add")
          }
        >
          {key ? (
            <KeyOnce value={key} onDone={close} />
          ) : open ? (
            <WebhookForm hook={hook} onSaved={close} onDeleted={close} onCreated={setKey} />
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  )
}
