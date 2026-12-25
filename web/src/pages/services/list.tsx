import { Button } from "@popcan/ui"
import { ArrowRight, KeyRound, Plus } from "lucide-react"
import type { McpService, McpServiceDraft, SkillApply } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { H, OpenRow, Page, rows, State } from "./bits"
import { DOTS, draftPath, draftTitle, newPath, pendingOf, readsOf, sendsOf, servicePath, stateOf } from "./model"

const add = (
  <Button variant="neutral" size="lg" onClick={() => navigate(newPath)}>
    <Plus aria-hidden />
    {t("services.new")}
  </Button>
)

function ServiceRow({ service, pending }: { service: McpService; pending: SkillApply | undefined }) {
  const state = stateOf(service, pending)
  return (
    <OpenRow
      label={service.title}
      line={service.description}
      onClick={() => navigate(servicePath(service.name))}
      end={
        <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 md:justify-end">
          {state === "ok" &&
            (service.readsAndSends ? (
              <span>{t("services.list.risk", { reads: readsOf(service.tools), sends: sendsOf(service.tools) })}</span>
            ) : (
              service.callsToday > 0 && (
                <span className="tabular-nums">{t("services.list.calls", { count: service.callsToday })}</span>
              )
            ))}
          <State status={DOTS[state]}>{t(`services.state.${state}`)}</State>
        </span>
      }
    />
  )
}

export function List({
  services,
  drafts,
  applies,
}: {
  services: readonly McpService[]
  drafts: readonly McpServiceDraft[]
  applies: readonly SkillApply[]
}) {
  if (services.length + drafts.length === 0) return <EmptyList />
  return (
    <Page lead={t("services.lead")} end={add}>
      <ul aria-label={t("services.list.label")} className={rows}>
        {drafts.map((draft) => (
          <OpenRow
            key={`draft:${draft.name}`}
            label={draftTitle(draft)}
            line={draft.description}
            onClick={() => navigate(draftPath(draft.name))}
            end={
              <State status={draft.state === "writing" ? "busy" : "warn"}>{t(`services.draft.${draft.state}`)}</State>
            }
          />
        ))}
        {services.map((service) => (
          <ServiceRow key={service.name} service={service} pending={pendingOf(service, applies)} />
        ))}
      </ul>
    </Page>
  )
}

const arrow = (
  <ArrowRight aria-hidden className="mt-0.5 size-4 text-muted-foreground max-md:rotate-90 rtl:-scale-x-100" />
)

function Step({ title, about, icon }: { title: string; about: string; icon?: boolean }) {
  return (
    <p className="grid min-w-0 content-start gap-1">
      <span className="flex items-center gap-1.5 font-medium">
        {icon && <KeyRound aria-hidden className="size-3.5" />}
        {title}
      </span>
      <span className="text-muted-foreground">{about}</span>
    </p>
  )
}

function EmptyList() {
  return (
    <Page>
      <div className="grid max-w-128 justify-items-start gap-3">
        <H className="text-title font-medium">{t("services.empty.title")}</H>
        <p className="text-sm text-muted-foreground">{t("services.empty.about")}</p>
        <Button variant="neutral" size="lg" className="mt-2" onClick={() => navigate(newPath)}>
          {t("services.new")}
        </Button>
      </div>
      <div className="grid max-w-128 grid-cols-[1fr_auto_1fr_auto_1fr] items-start gap-4 border-t border-border pt-8 text-sm max-md:grid-cols-1">
        <Step title={t("services.empty.program")} about={t("services.empty.programAbout")} />
        {arrow}
        <Step icon title={t("services.empty.key")} about={t("services.empty.keyAbout")} />
        {arrow}
        <Step title={t("services.empty.service")} about={t("services.empty.serviceAbout")} />
      </div>
    </Page>
  )
}
