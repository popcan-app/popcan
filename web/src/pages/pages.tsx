import {
  Button,
  Callout,
  Dialog,
  DialogContent,
  Empty,
  Field,
  LoadError,
  Panel,
  Skeleton,
  Tag,
  TextButton,
  Textarea,
} from "@popcan/ui"
import { Code, PanelsTopLeft, Settings2, Sparkles } from "lucide-react"
import type { CaptureStatus } from "@popcan/ui"
import { useState } from "react"
import {
  pagesAsk,
  pagesGet,
  pagesList,
  pagesTap,
  type PageAnswer,
  type PageBlock,
  type PageInfo,
  type PageShown,
} from "../api/api.gen"
import { sendCapture } from "../api/page-capture"
import { shrinkForUpload } from "../lib/shrink-picture"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ActionDialog } from "../lib/action-dialog"
import { when } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { ViewSettingsDialog } from "../lib/view-settings-dialog"
import { ViewTableDialog, type ViewTableRef } from "../lib/view-table-dialog"
import { WeatherCredit } from "../lib/weather-credit"
import { useWidgetEvents } from "../lib/widget-events"
import { pageQuery } from "../lib/links"
import { iconOf } from "../lib/widget-icons"
import { deliver, newKey, type Delivered } from "../lib/widget-taps"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { chatPath } from "./agent-model"
import { agentPath, openedPage, skillPath, type TapNotice, type WidgetTarget } from "./home-model"
import { PageBlocks, type PageScope } from "./page-blocks"
import { MAX_QUESTION, livePicks, pageNotice, pagePath, took, type Picked, type Picks } from "./pages-model"
import { SharedPagesSection } from "./shared-pages"

const SEND_MS = 20_000
const CAPTURE_MS = 60_000
const LOOK_MS = 60_000

const askForPage = () => navigate(agentPath(`${t("pages.ask.new")} `))

function PageCard({ page, now }: { page: PageInfo; now: number }) {
  return (
    <Panel as="li" className="relative hover:bg-hover">
      <div className="flex min-w-0 items-center gap-2 [&_svg]:size-4 [&_svg]:shrink-0">
        {page.icon ? iconOf(page.icon) : <PanelsTopLeft aria-hidden />}
        <button
          type="button"
          className="min-w-0 flex-1 truncate text-start text-sm font-semibold outline-hidden after:absolute after:inset-0 after:rounded-xl focus-visible:after:outline-2 focus-visible:after:outline-ring"
          dir="auto"
          onClick={() => navigate(pagePath(page))}
        >
          {page.title}
        </button>
        {page.paused && <Tag tone="warn">{t("pages.paused.tag")}</Tag>}
      </div>
      {page.description && (
        <p className="line-clamp-2 text-sm text-muted-foreground" dir="auto">
          {page.description}
        </p>
      )}
      <p className={page.error ? "text-xs text-warn" : "text-xs text-muted-foreground"} dir="auto">
        {page.error
          ? t("pages.card.failing", { skill: page.skillName })
          : page.renderedAt
            ? t("pages.card.drawn", { skill: page.skillName, time: when(page.renderedAt, now) })
            : t("pages.card.never", { skill: page.skillName })}
      </p>
    </Panel>
  )
}

function PageList() {
  const now = useNow(LOOK_MS)
  const q = useQuery("pages-list", () => pagesList(), LOOK_MS)
  useWidgetEvents(q.reload)
  const ask = [
    {
      id: "ask",
      label: t("pages.ask.button"),
      icon: <Sparkles aria-hidden />,
      variant: "agent" as const,
      onSelect: askForPage,
    },
  ]
  return (
    <PageShell section="pages" status={q.data && t("pages.status", { count: q.data.length })} actions={ask}>
      <div className="px-4.5 py-4">
        {q.error && !q.data ? (
          <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
        ) : !q.data ? (
          <Skeleton className="h-24 w-full" />
        ) : q.data.length === 0 ? (
          <Empty
            icon={<PanelsTopLeft />}
            title={t("pages.empty.title")}
            description={t("pages.empty.description")}
            action={
              <Button variant="agent" size="sm" onClick={askForPage}>
                <Sparkles aria-hidden />
                {t("pages.ask.button")}
              </Button>
            }
          />
        ) : (
          <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-3.5">
            {q.data.map((p) => (
              <PageCard key={pagePath(p)} page={p} now={now} />
            ))}
          </ul>
        )}
      </div>
      <SharedPagesSection />
    </PageShell>
  )
}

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
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (text.trim()) onAsk(text.trim())
      }}
    >
      <Field label={t("pages.ask.question")}>
        <Textarea rows={4} maxLength={MAX_QUESTION} dir="auto" value={text} onChange={(e) => setText(e.target.value)} />
      </Field>
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t("pages.ask.cancel")}
        </Button>
        <Button type="submit" variant="agent" loading={busy} disabled={!text.trim()}>
          {t("pages.ask.send")}
        </Button>
      </div>
    </form>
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
        <Empty
          icon={<PanelsTopLeft />}
          title={t("pages.waiting.title")}
          description={t(
            page.error ? "pages.waiting.failed" : page.waiting ? "pages.waiting.params" : "pages.waiting.description",
          )}
        />
      )}
      {page.weather && page.page && <WeatherCredit />}
      <ActionDialog
        target={form?.target}
        onClose={() => setForm(undefined)}
        onRun={(fields) => form && void press(form.tap, form.target, form.from, fields)}
      />
      <Dialog open={asking !== undefined} onOpenChange={(open) => !open && setAsking(undefined)}>
        {asking && (
          <DialogContent
            {...kitProps.dialogContent}
            title={<bdi>{asking.block.label}</bdi>}
            description={t(asking.block.from ? "pages.ask.withRows" : "pages.ask.plain", { count: asking.rows.length })}
            showClose
          >
            <AskForm
              ask={asking}
              busy={sending.has(asking.tap)}
              onAsk={(text) => void ask(asking, text)}
              onClose={() => setAsking(undefined)}
            />
          </DialogContent>
        )}
      </Dialog>
      <ViewTableDialog of={table} onClose={() => setTable(undefined)} />
    </>
  )
}

function OnePage({ skill, name, params }: { skill: string; name: string; params: string }) {
  const now = useNow(LOOK_MS)
  const q = useQuery(
    `page:${skill}/${name}?${params}`,
    () => pagesGet({ skill, name, params: params || undefined }),
    LOOK_MS,
  )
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
  return (
    <PageShell
      section="pages"
      title={page && <bdi>{page.title}</bdi>}
      onBack={() => navigate("/pages")}
      status={page?.renderedAt ? t("skillsp.view.drawnAt", { time: when(page.renderedAt, now) }) : undefined}
      actions={actions}
    >
      <div className="grid min-w-0 content-start gap-4 px-4.5 py-4">
        {q.error && !page ? (
          <LoadError {...kitProps.loadError} title={t("pages.gone")} onRetry={q.reload} />
        ) : !page ? (
          <Skeleton className="h-24 w-full" />
        ) : (
          <>
            {page.description && (
              <p className="text-sm text-muted-foreground" dir="auto">
                {page.description}
              </p>
            )}
            {page.paused && <Callout tone="warn">{t("pages.paused.description")}</Callout>}
            {page.error && (
              <Callout tone="warn">
                <span dir="auto">{t("skillsp.view.error", { reason: page.error })}</span>
              </Callout>
            )}
            <Content key={`${page.skill}/${page.name}?${page.params ?? ""}`} page={page} rev={rev} onChange={changed} />
          </>
        )}
      </div>
      <ViewSettingsDialog
        skill={settings ? skill : undefined}
        name={page?.skillName ?? skill}
        onClose={() => setSettings(false)}
        onSaved={changed}
      />
    </PageShell>
  )
}

function BadLink() {
  return (
    <PageShell section="pages">
      <div className="px-4.5 py-4">
        <Callout tone="warn">{t("pages.params.bad")}</Callout>
      </div>
    </PageShell>
  )
}

export default function Page({ match }: RouteProps) {
  const { skill, name } = match.params
  if (!skill || !name) return <PageList />
  const params = pageQuery(match.query)
  if (params === undefined) return <BadLink />
  return <OnePage key={`${skill}/${name}?${params}`} skill={skill} name={name} params={params} />
}
