import { Button, Dialog, DialogContent, Field, LoadError, Skeleton, TextButton, Textarea } from "@popcan/ui"
import { Code, Settings2 } from "lucide-react"
import type { CaptureStatus } from "@popcan/ui"
import { useId, useState } from "react"
import { pagesAsk, pagesGet, pagesTap, type PageAnswer, type PageBlock, type PageShown } from "../../api/api.gen"
import { sendCapture } from "../../api/page-capture"
import { shrinkForUpload } from "../../lib/shrink-picture"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ActionDialog } from "../../lib/action-dialog"
import { dayTime } from "../../lib/day-time"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { ViewSettingsDialog } from "../../lib/view-settings-dialog"
import { ViewTableDialog, type ViewTableRef } from "../../lib/view-table-dialog"
import { WeatherCredit } from "../../lib/weather-credit"
import { useWidgetEvents } from "../../lib/widget-events"
import { deliver, newKey, type Delivered } from "../../lib/widget-taps"
import { PageShell } from "../../shell/page-shell"
import { openedPage, skillPath, type TapNotice, type WidgetTarget } from "../home-model"
import { PageBlocks, type PageScope } from "../page-blocks"
import { MAX_QUESTION, livePicks, pageNotice, took, type Picked, type Picks } from "../pages-model"
import { agentPath, chatPath } from "../addresses"
import { Act, Big, Column, Note, tap as target44 } from "./bits"

const SEND_MS = 20_000
const CAPTURE_MS = 60_000
const LOOK_MS = 60_000

interface Asking {
  tap: string
  block: PageBlock
  rows: readonly Picked[]
}

function AskForm({
  ask,
  busy,
  onAsk,
  onClose,
}: {
  ask: Asking
  busy: boolean
  onAsk: (text: string) => void
  onClose: () => void
}) {
  const [text, setText] = useState(ask.block.text ?? "")
  const form = useId()
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={<bdi>{ask.block.label}</bdi>}
      description={t(ask.block.from ? "pages.ask.withRows" : "pages.ask.plain", { count: ask.rows.length })}
      footer={
        <>
          <Button variant="ghost" className={target44} onClick={onClose}>
            {t("pages.ask.cancel")}
          </Button>
          <Button
            type="submit"
            form={form}
            variant="neutral"
            className={target44}
            loading={busy}
            disabled={!text.trim()}
          >
            {t("pages.ask.send")}
          </Button>
        </>
      }
    >
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          if (text.trim()) onAsk(text.trim())
        }}
      >
        <Field label={t("pages.ask.question")}>
          <Textarea
            rows={4}
            maxLength={MAX_QUESTION}
            dir="auto"
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </Field>
      </form>
    </DialogContent>
  )
}

function Content({ page, rev, onChange }: { page: PageShown; rev: number; onChange: () => void }) {
  const { skill, name } = page
  const params = page.params || undefined
  const [captures, setCaptures] = useState<Readonly<Record<string, CaptureStatus>>>({})
  const [picked, setPicked] = useState<Picks>({})
  const [sending, setSending] = useState<ReadonlySet<string>>(new Set())
  const [notice, setNotice] = useState<TapNotice>()
  const [form, setForm] = useState<{ tap: string; target: WidgetTarget; from?: string }>()
  const [asking, setAsking] = useState<Asking>()
  const [table, setTable] = useState<ViewTableRef>()
  const blocks = page.page?.blocks ?? []
  const picks = livePicks(picked, blocks)
  const pick = (id: string, rows: readonly Picked[]) => setPicked((old) => ({ ...old, [id]: rows }))

  const send = async (tap: string, label: string, from: string | undefined, go: () => Promise<PageAnswer>) => {
    if (sending.has(tap)) return undefined
    setSending((old) => new Set(old).add(tap))
    setNotice(undefined)
    const out: Delivered<PageAnswer> = await deliver(go)
    setSending((old) => new Set([...old].filter((x) => x !== tap)))
    setNotice(pageNotice(out, label))
    if (from && took(out)) pick(from, [])
    onChange()
    return out
  }
  const press = async (tap: string, target: WidgetTarget, from?: string, fields: Record<string, unknown> = {}) => {
    const at = location.pathname
    const key = newKey()
    const rows = from ? (picks[from] ?? []).map((p) => p.key) : undefined
    const body = { action: tap, key, params, rows, fields: Object.keys(fields).length > 0 ? fields : undefined }
    const out = await send(tap, target.label, from, () =>
      pagesTap({ skill, name }, body, { signal: AbortSignal.timeout(SEND_MS) }),
    )
    if (out?.kind !== "answer") return
    const open = openedPage(out.answer)
    if (open && location.pathname === at) navigate(open)
  }
  const ask = async ({ tap, block, rows }: Asking, text: string) => {
    const at = location.pathname
    const body = { action: tap, key: newKey(), params, rows: block.from ? rows.map((p) => p.key) : undefined, text }
    const out = await send(tap, block.label ?? "", block.from, () =>
      pagesAsk({ skill, name }, body, { signal: AbortSignal.timeout(SEND_MS) }),
    )
    setAsking(undefined)
    if (out?.kind === "answer" && out.answer.chat && location.pathname === at) navigate(chatPath(out.answer.chat))
  }

  const capture = async (tap: string, label: string, picture: File) => {
    const at = location.pathname
    setCaptures((old) => ({ ...old, [tap]: "sending" }))
    const key = newKey()
    const ready = await shrinkForUpload(picture)
    const out = await send(tap, label, undefined, () =>
      sendCapture({ skill, name, params, action: tap, key }, ready, AbortSignal.timeout(CAPTURE_MS)),
    )
    const ok = out?.kind === "answer" && ["done", "started", "confirm"].includes(out.answer.outcome)
    setCaptures((old) => ({ ...old, [tap]: ok ? "done" : "error" }))
    if (out?.kind !== "answer") return
    const open = openedPage(out.answer)
    if (open && location.pathname === at) navigate(open)
  }

  const scope: PageScope = {
    skill,
    name,
    params,
    captures,
    onCapture: (tap, label, picture) => void capture(tap, label, picture),
    rev,
    paused: page.paused === true,
    picks,
    pressed: page.pressed ?? {},
    sending,
    onPick: pick,
    onPress: (tap, target, from) =>
      target.fields.length > 0 ? setForm({ tap, target, from }) : void press(tap, target, from),
    onAsk: (tap, block) => setAsking({ tap, block, rows: block.from ? (picks[block.from] ?? []) : [] }),
    onTable: setTable,
  }
  return (
    <>
      {notice && (
        <p role="status" className={notice.ok ? "text-sm text-muted-foreground" : "text-sm text-danger"}>
          {notice.text}{" "}
          {notice.inbox && (
            <TextButton onClick={() => navigate(`/inbox/${encodeURIComponent(notice.inbox ?? "")}`)}>
              {t("overview.needs.openInbox")}
            </TextButton>
          )}
        </p>
      )}
      {page.page ? (
        <PageBlocks blocks={blocks} scope={scope} />
      ) : (
        <div className="pt-[8vh] max-md:pt-4">
          <Big title={t("pages.waiting.title")}>
            {t(
              page.error ? "pages.waiting.failed" : page.waiting ? "pages.waiting.params" : "pages.waiting.description",
            )}
          </Big>
        </div>
      )}
      {page.weather && page.page && <WeatherCredit />}
      <ActionDialog
        target={form?.target}
        onClose={() => setForm(undefined)}
        onRun={(fields) => form && void press(form.tap, form.target, form.from, fields)}
      />
      <Dialog open={asking !== undefined} onOpenChange={(open) => !open && setAsking(undefined)}>
        {asking && (
          <AskForm
            ask={asking}
            busy={sending.has(asking.tap)}
            onAsk={(text) => void ask(asking, text)}
            onClose={() => setAsking(undefined)}
          />
        )}
      </Dialog>
      <ViewTableDialog of={table} onClose={() => setTable(undefined)} />
    </>
  )
}

export function OwnPage({ skill, name, params }: { skill: string; name: string; params: string }) {
  const now = useNow(LOOK_MS)
  const q = useQuery(
    `page:${skill}/${name}?${params}`,
    () => pagesGet({ skill, name, params: params || undefined }),
    LOOK_MS,
  )
  const narrow = useNarrow()
  const [rev, setRev] = useState(0)
  const [settings, setSettings] = useState(false)
  const changed = () => {
    q.reload()
    setRev((n) => n + 1)
  }
  useWidgetEvents(changed)
  const page = q.data
  const toSkill = skillPath(skill)
  const actions = [
    ...(page?.settings
      ? [
          {
            id: "settings",
            label: t("views.settings.open"),
            icon: <Settings2 aria-hidden />,
            iconOnly: true,
            onSelect: () => setSettings(true),
          },
        ]
      : []),
    ...(toSkill
      ? [
          {
            id: "skill",
            label: t("ui.widgetLookMenu.openSkillLabel"),
            icon: <Code aria-hidden />,
            iconOnly: true,
            onSelect: () => navigate(toSkill),
          },
        ]
      : []),
  ]
  const updated = page?.renderedAt && t("pages.own.updated", { time: dayTime(page.renderedAt, now) })
  return (
    <PageShell
      section="pages"
      pageKey={`pages:${skill}/${name}`}
      title={page && <bdi>{page.title}</bdi>}
      onBack={() => navigate("/pages")}
      status={narrow ? undefined : updated}
      actions={actions}
    >
      <Column width="max-w-225">
        {q.error && !page ? (
          <LoadError {...kitProps.loadError} title={t("pages.gone")} onRetry={q.reload} />
        ) : !page ? (
          <Skeleton className="h-24 w-full" />
        ) : (
          <>
            {(page.description || (narrow && updated)) && (
              <div className="grid gap-1 text-base text-muted-foreground">
                {narrow && updated && <p className="text-sm">{updated}</p>}
                {page.description && <p dir="auto">{page.description}</p>}
              </div>
            )}
            {page.paused && (
              <Note tone="off" title={t("pages.paused.title")}>
                {t("pages.paused.description")}
              </Note>
            )}
            {page.error && !page.paused && <Failed page={page} reason={page.error} now={now} />}
            <Content key={`${page.skill}/${page.name}?${page.params ?? ""}`} page={page} rev={rev} onChange={changed} />
          </>
        )}
      </Column>
      <ViewSettingsDialog
        skill={settings ? skill : undefined}
        name={page?.skillName ?? skill}
        onClose={() => setSettings(false)}
        onSaved={changed}
      />
    </PageShell>
  )
}

function Failed({ page, reason, now }: { page: PageShown; reason: string; now: number }) {
  const toSkill = skillPath(page.skill)
  const prompt = t("pages.ask.repair", { title: page.title, skill: page.skill })
  return (
    <div className="grid min-w-0 gap-3 border-s-2 border-warn ps-4">
      <div className="grid min-w-0 gap-1">
        <h2 className="text-title font-medium">{t("pages.own.error.title")}</h2>
        <p className="line-clamp-6 text-sm text-pretty [overflow-wrap:anywhere] text-muted-foreground" dir="auto">
          {t("pages.own.error.reason", { reason })}
        </p>
        {page.page && page.renderedAt && (
          <p className="text-sm text-muted-foreground">
            {t("pages.own.error.old", { time: dayTime(page.renderedAt, now) })}
          </p>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        <Act onClick={() => navigate(agentPath(prompt))}>{t("pages.own.error.ask")}</Act>
        {toSkill && (
          <Button variant="ghost" className={`min-h-8 ${target44}`} onClick={() => navigate(toSkill)}>
            {t("pages.own.error.skill")}
          </Button>
        )}
      </div>
    </div>
  )
}
