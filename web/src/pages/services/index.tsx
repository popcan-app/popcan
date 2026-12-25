import { Button, LoadError, Skeleton } from "@popcan/ui"
import { useCallback, useMemo } from "react"
import {
  calendarSources,
  mailAccountsList,
  mcpServiceDrafts,
  mcpServiceReady,
  mcpServices,
  skillsApplies,
  type McpService,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "../settings/body"
import { AskChange, NewService } from "./ask"
import { Page } from "./bits"
import { Builder } from "./builder"
import { Draft } from "./draft"
import { List } from "./list"
import { pendingOf, placeOf, servicesPath } from "./model"
import { ServicePage } from "./service"

const LOOK_MS = 30_000

const wait = <Skeleton className="h-40 w-full" />

function Failed({ onRetry }: { onRetry: () => void }) {
  return (
    <Page>
      <LoadError
        {...kitProps.loadError}
        className="max-w-128"
        title={t("services.failed.title")}
        description={t("services.failed.about")}
        onRetry={onRetry}
      />
    </Page>
  )
}

function Gone() {
  return (
    <Page title={t("services.gone.title")} lead={t("services.gone.about")}>
      <div>
        <Button variant="neutral" size="lg" onClick={() => navigate(servicesPath)}>
          {t("services.gone.back")}
        </Button>
      </div>
    </Page>
  )
}

function useBoxes() {
  const mail = useQuery("mail-accounts", () => mailAccountsList())
  const boxes = useMemo(() => new Map((mail.data?.items ?? []).map((a) => [a.id, a.address] as const)), [mail.data])
  return { boxes, loading: !mail.data && !mail.error }
}

function Build({
  service,
  services,
  origin,
  onSaved,
}: {
  service?: McpService
  services: readonly McpService[]
  origin: string
  onSaved: () => void
}) {
  const ready = useQuery("mcp-ready-tools", () => mcpServiceReady())
  const calendars = useQuery("calendar-sources", () => calendarSources())
  const { boxes, loading } = useBoxes()
  if (ready.error && !ready.data)
    return (
      <Page title={t("services.build.title")}>
        <LoadError
          {...kitProps.loadError}
          className="max-w-128"
          title={t("services.build.failed")}
          onRetry={ready.reload}
        />
      </Page>
    )
  if (!ready.data || loading || (!calendars.data && !calendars.error))
    return <Page title={t("services.build.title")}>{wait}</Page>
  return (
    <Builder
      service={service}
      services={services}
      ready={ready.data}
      choices={{ calendars: [...new Set((calendars.data?.sources ?? []).map((c) => c.name))], boxes }}
      origin={origin}
      onSaved={onSaved}
    />
  )
}

/** The owner's own services for other programs: the list, one service, and the ways to make one. */
export function Services({ s, now, item }: BodyProps) {
  const list = useQuery("mcp-services", () => mcpServices(), LOOK_MS)
  const drafts = useQuery("mcp-service-drafts", () => mcpServiceDrafts(), LOOK_MS)
  const applies = useQuery("skills-applies:services", () => skillsApplies({ limit: 100 }), LOOK_MS)
  const names = useBoxes()
  const [reloadList, reloadDrafts, reloadApplies] = [list.reload, drafts.reload, applies.reload]
  const changed = useCallback(() => {
    reloadList()
    reloadDrafts()
    reloadApplies()
  }, [reloadList, reloadDrafts, reloadApplies])
  const place = placeOf(item)
  const origin = s.get("server.origin")
  if (place.kind === "new") return <NewService now={now} />
  if (list.error && !list.data) return <Failed onRetry={changed} />
  if (!list.data) return <Page title={place.kind === "list" ? undefined : t("services.back")}>{wait}</Page>
  const services = list.data
  const waiting = applies.data ?? []
  if (place.kind === "build") return <Build services={services} origin={origin} onSaved={changed} />
  if (place.kind === "list") return <List services={services} drafts={drafts.data ?? []} applies={waiting} />
  const service = services.find((x) => "name" in place && x.name === place.name)
  if (place.kind === "draft") {
    const draft = drafts.data?.find((d) => d.name === place.name)
    if (draft) return <Draft key={draft.state} draft={draft} applies={waiting} now={now} onChanged={changed} />
    if (!drafts.data && !drafts.error) return <Page title={t("services.back")}>{wait}</Page>
    if (!service) return <Gone />
  }
  if (!service) return <Gone />
  if (place.kind === "service" && place.part === "tools" && !service.file)
    return <Build key={service.name} service={service} services={services} origin={origin} onSaved={changed} />
  if (place.kind === "service" && place.part === "ask" && service.file)
    return (
      <AskChange
        key={service.name}
        service={service}
        start={location.search === "?limit=1" ? `${t("services.change.limit")} ` : ""}
        now={now}
      />
    )
  return (
    <ServicePage
      key={service.name}
      service={service}
      pending={pendingOf(service, waiting)}
      names={names}
      origin={origin}
      now={now}
      onChanged={changed}
    />
  )
}
