import { ExternalLink } from "lucide-react"
import { useCallback, useEffect, useState } from "react"
import { calendarPhone, pagesList, sharedPages, tunnelGet, type SharedPages } from "../../api/api.gen"
import { t } from "../../i18n"
import { pageQuery } from "../../lib/links"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery, type Query } from "../../lib/use-query"
import { useWidgetEvents } from "../../lib/widget-events"
import type { RouteProps } from "../../routes"
import { PageShell } from "../../shell/page-shell"
import { Big, Column, Main, Note } from "./bits"
import { OwnPage } from "./own"
import { askForPage, OwnList } from "./own-list"
import { previewStatus, usePreview } from "./preview"
import { canShare, hostOf, Review, ShareFlow, stepWords, titleOfFlow, type Step } from "./share"
import { SharedDetail } from "./shared-detail"
import { askToShare, NeedAddress, SharedList } from "./shared-list"
import { books, noTimesFor, SHARED_PATH, sharedPath, takenNames, throughTunnel, waitingCount } from "./shared-model"

const LOOK_MS = 60_000
/** While a preview is opening its answer is asked for sooner. */
const LOOKING_MS = 3_000

function Lists({ shared }: { shared: boolean }) {
  const now = useNow(LOOK_MS)
  const own = useQuery("pages-list", () => pagesList(), LOOK_MS)
  const visitors = useQuery("shared-pages", () => sharedPages(), LOOK_MS)
  useWidgetEvents(own.reload)
  const list = shared ? visitors.data?.pages : own.data
  return (
    <PageShell
      section="pages"
      pageKey={shared ? "pages:shared" : "pages"}
      tabs={{
        label: t("pages.tabs.label"),
        value: shared ? "shared" : "own",
        onChange: (id) => navigate(id === "shared" ? SHARED_PATH : "/pages"),
        items: [
          { id: "own", label: t("pages.tabs.own") },
          { id: "shared", label: t("pages.tabs.shared") },
        ],
      }}
      actions={
        list && list.length > 0
          ? [
              {
                id: "ask",
                label: t("pages.ask.button"),
                variant: "ghost" as const,
                onSelect: shared ? askToShare : askForPage,
              },
            ]
          : undefined
      }
    >
      {shared ? (
        <SharedList q={visitors} now={now} />
      ) : (
        <OwnList q={own} waiting={waitingCount(visitors.data?.pages ?? [])} now={now} />
      )}
    </PageShell>
  )
}

type Part = "detail" | "share" | "review"

function OneShared({
  q,
  data,
  name,
  part,
  onLooking,
}: {
  q: Query<SharedPages>
  data: SharedPages
  name: string
  part: Part
  onLooking: (on: boolean) => void
}) {
  const now = useNow(LOOK_MS)
  const narrow = useNarrow()
  const page = data.pages.find((p) => p.name === name)
  const asksTimes = page !== undefined && books(page)
  const phone = useQuery(
    `calendar-phone:${String(asksTimes)}`,
    () => (asksTimes ? calendarPhone() : Promise.resolve(undefined)),
    LOOK_MS,
  )
  const tunnel = useQuery("tunnel", () => tunnelGet())
  const preview = usePreview(name, page?.version, q.reload)
  const [step, setStep] = useState<Step>("look")
  const [making, setMaking] = useState(false)
  const toStep = useCallback((next: Step) => setStep(next), [])
  const seeing = preview.state === "opened" && page?.previewed === false
  useEffect(() => onLooking(seeing), [seeing, onLooking])
  if (part !== "share" && step !== "look") setStep("look")

  if (!page)
    return (
      <PageShell section="pages" pageKey={`shared:${name}`} onBack={() => navigate(SHARED_PATH)}>
        <Column width="max-w-140">
          <div className="grid gap-7 pt-[8vh] max-md:pt-4">
            <Big title={t("pages.shared.gone.title")}>{t("pages.shared.gone.about")}</Big>
            <div>
              <Main onClick={() => navigate(SHARED_PATH)}>{t("pages.shared.gone.back")}</Main>
            </div>
          </div>
        </Column>
      </PageShell>
    )

  const detail = () => navigate(sharedPath(name))
  const flow = part === "share" && (canShare(page) || step === "done")
  const at = part === "share" && !flow ? "detail" : part
  const host = hostOf(data.address)
  const back = () => {
    if (at === "detail") navigate(SHARED_PATH)
    else if (at === "share" && step === "warning") setStep("link")
    else if (at === "share" && step === "link") setStep("look")
    else detail()
  }
  const status = at === "share" ? (host ? stepWords(step) : undefined) : at === "detail" && previewStatus(preview)
  const body = () => {
    if (at !== "detail" && !host)
      return (
        <Column>
          <div className="pt-[8vh] max-md:pt-4">
            <NeedAddress onBack={detail} />
          </div>
        </Column>
      )
    if (at === "share")
      return (
        <ShareFlow
          page={page}
          host={host}
          taken={takenNames(data.pages)}
          hidden={throughTunnel(data.address, tunnel.data)}
          narrow={narrow}
          now={now}
          preview={preview}
          step={step}
          onStep={toStep}
          onChanged={q.reload}
          onClose={detail}
          onNew={() => {
            setMaking(true)
            detail()
          }}
        />
      )
    if (at === "review")
      return <Review page={page} host={host} now={now} preview={preview} onChanged={q.reload} onClose={detail} />
    return (
      <SharedDetail
        page={page}
        host={host}
        taken={takenNames(data.pages)}
        noTimes={noTimesFor(page, phone.data)}
        now={now}
        making={making}
        onAsked={() => setMaking(false)}
        onChanged={q.reload}
      />
    )
  }
  return (
    <PageShell
      section="pages"
      pageKey={`shared:${name}/${at}`}
      title={at === "share" ? titleOfFlow(page, narrow) : <bdi>{page.title}</bdi>}
      status={narrow || !status ? undefined : <span role="status">{status}</span>}
      onBack={back}
      actions={
        at === "detail" && host
          ? [
              {
                id: "preview",
                label: t("pages.shared.preview"),
                icon: <ExternalLink aria-hidden />,
                variant: "ghost" as const,
                onSelect: preview.look,
              },
            ]
          : undefined
      }
    >
      {narrow && at === "detail" && status && (
        <p role="status" className="px-4 pt-4 text-sm text-muted-foreground">
          {status}
        </p>
      )}
      {body()}
    </PageShell>
  )
}

function Shared({ name, part }: { name: string; part: Part }) {
  const [looking, setLooking] = useState(false)
  const q = useQuery("shared-pages", () => sharedPages(), looking ? LOOKING_MS : LOOK_MS)
  if (!q.data)
    return (
      <PageShell section="pages" pageKey={`shared:${name}`} onBack={() => navigate(SHARED_PATH)}>
        <SharedList q={q} now={0} />
      </PageShell>
    )
  return <OneShared q={q} data={q.data} name={name} part={part} onLooking={setLooking} />
}

function BadLink() {
  return (
    <PageShell section="pages" onBack={() => navigate("/pages")}>
      <Column>
        <Note title={t("pages.gone")}>{t("pages.params.bad")}</Note>
      </Column>
    </PageShell>
  )
}

const partOf = (part: string | undefined): Part => (part === "share" || part === "review" ? part : "detail")

export default function Page({ match }: RouteProps) {
  const { skill, name, shared, part } = match.params
  if (shared) return <Shared key={shared} name={shared} part={partOf(part)} />
  if (!skill || !name) return <Lists shared={location.pathname === SHARED_PATH} />
  const params = pageQuery(match.query)
  if (params === undefined) return <BadLink />
  return <OwnPage key={`${skill}/${name}?${params}`} skill={skill} name={name} params={params} />
}
