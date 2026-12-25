import { Button, Checkbox, Field, Input, StatusLabel } from "@popcan/ui"
import { useId, useMemo, useState } from "react"
import {
  webhooksCreate,
  webhooksDelete,
  webhooksList,
  webhooksTest,
  webhooksUpdate,
  type Webhook,
} from "../../api/api.gen"
import { t, tOr } from "../../i18n"
import { copy, ErrorLine, useAct } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { useHead } from "./head"
import { hookProblem, toggleEvent, WEBHOOK_EVENTS, webhookStatus, type WebhookEvent } from "./model"
import { Act, Ask, Dlg, DlgActions, Flip, Group, NoRows, OpenRow } from "./quiet"

const eventName = (e: string) => tOr(`settings.panel.webhooks.event.${e}`, e)

const stateOf = (w: Webhook) =>
  !w.enabled
    ? t("common.state.off")
    : w.failures > 0
      ? t("settings.panel.webhooks.failures", { count: w.failures })
      : w.lastOk
        ? t("settings.panel.webhooks.works")
        : t("settings.panel.webhooks.unused")

function HookDialog({
  hook,
  onClose,
  onChanged,
  onCreated,
}: {
  hook: Webhook | undefined
  onClose: () => void
  onChanged: () => void
  onCreated: (key: string) => void
}) {
  const form = useId()
  const [name, setName] = useState(hook?.name ?? "")
  const [url, setUrl] = useState("")
  const [enabled, setEnabled] = useState(hook?.enabled ?? true)
  const [events, setEvents] = useState<WebhookEvent[]>(
    hook ? WEBHOOK_EVENTS.filter((e) => hook.events.includes(e)) : [...WEBHOOK_EVENTS],
  )
  const [tested, setTested] = useState<{ ok: boolean; error?: string }>()
  const [deleting, setDeleting] = useState(false)
  const { busy, error, act } = useAct(onChanged)
  const problem = hookProblem(name, url, events, hook !== undefined)
  return (
    <Dlg
      onClose={onClose}
      title={hook ? hook.name : t("settings.integrations.webhooks.add")}
      footer={
        <DlgActions
          start={
            hook && (
              <Button variant="danger-ghost" className="me-auto" onClick={() => setDeleting(true)}>
                {t("common.action.delete")}
              </Button>
            )
          }
          onCancel={onClose}
          form={form}
          label={t(hook ? "common.action.save" : "common.action.add")}
          busy={busy === "save"}
          disabled={problem !== undefined}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (problem) return
          const body = { name: name.trim(), url: url.trim(), events, enabled }
          act("save", () =>
            hook
              ? webhooksUpdate({ id: hook.id }, body).then(onClose)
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
          <Input dir="ltr" value={url} onChange={(e) => setUrl(e.target.value)} maxLength={2048} autoComplete="off" />
        </Field>
        <fieldset className="grid min-w-0">
          <legend className="pb-1 text-sm font-medium">{t("settings.panel.webhooks.events")}</legend>
          {WEBHOOK_EVENTS.map((e) => (
            <label key={e} className="flex min-h-9 items-center gap-3 text-sm max-md:min-h-11">
              <Checkbox
                checked={events.includes(e)}
                onCheckedChange={(on) => setEvents(toggleEvent(events, e, on === true))}
              />
              {eventName(e)}
            </label>
          ))}
        </fieldset>
        <Flip label={t("settings.panel.webhooks.enabled")} checked={enabled} onChange={setEnabled} />
      </form>
      {hook && (
        <div className="flex min-w-0 items-center gap-3">
          <Act
            disabled={busy !== undefined}
            onClick={() => {
              setTested(undefined)
              act("test", () => webhooksTest({ id: hook.id }).then(setTested))
            }}
          >
            {t("settings.panel.webhooks.test")}
          </Act>
          <span role="status" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {tested &&
              (tested.ok
                ? t("settings.panel.webhooks.testOk")
                : t("settings.panel.webhooks.testFailed", { error: tested.error ?? "" }))}
          </span>
        </div>
      )}
      <ErrorLine text={error} />
      {hook && (
        <Ask
          open={deleting}
          onClose={() => setDeleting(false)}
          title={t("settings.panel.webhooks.deleteTitle", { name: hook.name })}
          description={t("settings.panel.webhooks.deleteHint")}
          confirm={t("common.action.delete")}
          onConfirm={() => {
            setDeleting(false)
            act("delete", () => webhooksDelete({ id: hook.id }).then(onClose))
          }}
        />
      )}
    </Dlg>
  )
}

function KeyOnce({ value, onClose }: { value: string; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  return (
    <Dlg
      sticky
      onClose={onClose}
      title={t("settings.panel.webhooks.key")}
      description={t("settings.panel.webhooks.keyOnce")}
      footer={
        <>
          <Button onClick={() => copy(value, () => setCopied(true))}>
            {t(copied ? "settings.panel.copied" : "common.action.copy")}
          </Button>
          <Button variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Button>
        </>
      }
    >
      <code dir="ltr" className="rounded-xl bg-hover p-4 font-mono text-sm [overflow-wrap:anywhere] select-all">
        {value}
      </code>
    </Dlg>
  )
}

export function Integrations() {
  const list = useQuery("settings-webhooks", () => webhooksList())
  const [open, setOpen] = useState<Webhook | "new">()
  const [key, setKey] = useState<string>()
  useHead(
    useMemo(
      () => ({
        description: t("settings.panel.webhooks.hint"),
        aside: (
          <Act variant="neutral" onClick={() => setOpen("new")}>
            {t("settings.integrations.webhooks.add")}
          </Act>
        ),
      }),
      [],
    ),
  )
  return (
    <>
      <Group title={t("settings.integrations.webhooks.title")}>
        <Loaded q={list}>
          {(all) =>
            all.length === 0 ? (
              <NoRows>{t("settings.panel.webhooks.none")}</NoRows>
            ) : (
              all.map((w) => (
                <OpenRow
                  key={w.id}
                  label={w.name}
                  hint={w.host}
                  value={<StatusLabel status={webhookStatus(w)}>{stateOf(w)}</StatusLabel>}
                  onOpen={() => setOpen(w)}
                />
              ))
            )
          }
        </Loaded>
      </Group>
      {open && (
        <HookDialog
          hook={open === "new" ? undefined : open}
          onClose={() => setOpen(undefined)}
          onChanged={list.reload}
          onCreated={(k) => {
            setOpen(undefined)
            setKey(k)
          }}
        />
      )}
      {key && <KeyOnce value={key} onClose={() => setKey(undefined)} />}
    </>
  )
}
