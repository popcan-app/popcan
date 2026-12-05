import {
  AppIcon,
  AsyncView,
  Button,
  Callout,
  Empty,
  IntegrationOffNotice,
  LoadError,
  PlanTable,
  ProviderCard,
  SegmentedControl,
  SegmentedControlItem,
} from "@popcan/ui"
import { Info, RefreshCw, Server } from "lucide-react"
import { useMemo, useState } from "react"
import { linkHosting, linkRefresh, linkStatus } from "../api/api.gen"
import { has, locale, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { isHostingSort, planCount, providerView, type HostingSort, type HostingText } from "./hosting-model"
import { emptyReason, humanize, viewStatus } from "./link-model"

const infoIcon = <Info />

const text: HostingText = {
  badge: (slug) => (has(`hostingp.badge.${slug}`) ? t(`hostingp.badge.${slug}`) : humanize(slug)),
  cpu: (count) => t("hostingp.plan.cpu", { count }),
  size: (size) => t("hostingp.plan.size", { size }),
  disk: (size, kind) => (kind ? t("hostingp.plan.disk", { size, kind }) : t("hostingp.plan.size", { size })),
  perHour: (price) => t("hostingp.plan.perHour", { price }),
  perYear: (price) => t("hostingp.plan.perYear", { price }),
  promo: t("hostingp.promo"),
  offer: t("hostingp.offer"),
}

export default function Page() {
  const [sort, setSort] = useState<HostingSort>("popular")
  const q = useQuery(`link-hosting-${sort}`, () => linkHosting({ sort, locale }), 300_000)
  const status = useQuery("link-status", () => linkStatus(), 60_000)
  const [busy, setBusy] = useState(false)
  const data = q.data
  const off = data?.off ?? false
  const providers = useMemo(() => (data?.providers ?? []).map((p) => providerView(p, locale, text)), [data])

  const refresh = async () => {
    setBusy(true)
    try {
      await linkRefresh()
    } catch {
      setBusy(false)
      status.reload()
      return
    }
    setBusy(false)
    q.reload()
    status.reload()
  }

  const tabs = useMemo(
    () => (
      <SegmentedControl
        aria-label={t("hosting.sort.label")}
        value={sort}
        onValueChange={(v) => isHostingSort(v) && setSort(v)}
      >
        <SegmentedControlItem value="popular">{t("hosting.sort.popular")}</SegmentedControlItem>
        <SegmentedControlItem value="price">{t("hosting.sort.price")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [sort],
  )

  const why = emptyReason(status.data)
  const statusText = off
    ? t("hosting.page.statusOff")
    : data
      ? t("hosting.page.status", { providers: providers.length, plans: planCount(providers) })
      : undefined

  return (
    <PageShell
      section="hosting"
      title={t("hosting.page.title")}
      subtitle={t("hosting.page.subtitle")}
      tabs={off ? undefined : tabs}
      status={statusText}
    >
      <div className="grid max-w-220 min-w-0 content-start gap-4 px-5.5 pt-4 pb-8">
        {off ? (
          <IntegrationOffNotice
            title={t("hosting.off.title")}
            description={t("hosting.off.description")}
            actionLabel={t("hosting.off.action")}
            onOpenSettings={() => navigate("/settings/link")}
          />
        ) : (
          <Callout tone="info" icon={infoIcon} title={t("hosting.need.title")}>
            {t("hosting.need.description")}
          </Callout>
        )}
        {off ? null : (
          <AsyncView
            {...kitProps.asyncView}
            status={viewStatus({ error: q.error, hasData: !!data, empty: providers.length === 0 })}
            error={<LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />}
            empty={
              <Empty
                icon={<Server />}
                title={t("hostingp.empty.title")}
                description={
                  why === "unpinned"
                    ? t("hostingp.empty.unpinned")
                    : why === "portal"
                      ? t("news.list.error")
                      : t("hostingp.empty.description")
                }
                action={
                  status.data?.pinned ? (
                    <Button size="sm" variant="flat" disabled={busy} onClick={() => void refresh()}>
                      <RefreshCw aria-hidden />
                      {t("hostingp.refresh")}
                    </Button>
                  ) : undefined
                }
              />
            }
            className="grid gap-4"
          >
            {providers.map((p) => (
              <ProviderCard
                {...kitProps.providerCard}
                key={p.id}
                name={p.name}
                logo={<AppIcon name={p.name} src={p.logo} color="teal" />}
                description={p.description}
                regions={p.regions}
                badge={p.badge}
                promo={p.promo}
                href={p.href}
                linkLabel={t("hosting.provider.visit")}
                linkHint={t("hosting.provider.via")}
              >
                <PlanTable
                  {...kitProps.planTable}
                  caption={t("hosting.provider.plans", { name: p.name })}
                  plans={p.plans}
                />
              </ProviderCard>
            ))}
          </AsyncView>
        )}
      </div>
    </PageShell>
  )
}
