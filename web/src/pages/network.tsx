import { LoadError, SegmentedControl, SegmentedControlItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  netDnsGet,
  netDnsPut,
  netExits,
  netResolvers,
  netRulesGet,
  netRulesPut,
  netSafetyGet,
  netSafetyPut,
  type DNSSettings,
  type Rule,
  type RulesView,
  type Safety,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { useDirectory } from "./internet/directory"
import { dnsInput, resolverName } from "./internet/dns-model"
import { DnsView } from "./internet/dns-view"
import { connectedCount, exitChoices } from "./internet/exits-model"
import { errText, ErrorNote, kitExits } from "./internet/parts"
import { deepLink, referencedExits, viewOf, viewPath, type View } from "./internet/route-model"
import { RouteView } from "./internet/route-view"
import { VpnView } from "./internet/vpn-view"

interface Override<T> {
  base: T | undefined
  value: T
}

function useOverride<T>(data: T | undefined) {
  const [o, setO] = useState<Override<T>>()
  const value = o && o.base === data ? o.value : data
  return [value, (v: T | undefined) => setO(v === undefined ? undefined : { base: data, value: v })] as const
}

function Loading() {
  return (
    <div className="grid gap-3">
      <Skeleton className="h-24" />
      <Skeleton className="h-40" />
    </div>
  )
}

function failed(q: { error: Error | undefined; data: unknown; reload: () => void }) {
  return q.error && !q.data ? <LoadError {...kitProps.loadError} title={errText(q.error)} onRetry={q.reload} /> : null
}

export default function Page({ match }: RouteProps) {
  const link = deepLink(match.query)
  const dir = useDirectory()
  const dnsQ = useQuery("net:dns", () => netDnsGet())
  const resolversQ = useQuery("net:resolvers", () => netResolvers())
  const exitsQ = useQuery("net:exits", () => netExits(), 15_000)
  const rulesQ = useQuery("net:rules", () => netRulesGet(), 60_000)
  const safetyQ = useQuery("net:safety", () => netSafetyGet())
  const [dns, setDns] = useOverride<DNSSettings>(dnsQ.data)
  const [rules, setRules] = useOverride<RulesView>(rulesQ.data)
  const [safety, setSafety] = useOverride<Safety>(safetyQ.data)
  const [error, setError] = useState<string>()
  const [rulesError, setRulesError] = useState<string>()
  const [saving, setSaving] = useState(false)

  const exits = exitsQ.data ?? []
  const choices = kitExits(exitChoices(exits, referencedExits(rules)))
  const resolvers = resolversQ.data ?? []
  const current = resolvers.find((r) => r.id === dns?.resolver)
  const enabledRules = rules?.rules.filter((r) => r.enabled).length ?? 0

  const saveDns = (next: DNSSettings) => {
    setError(undefined)
    setDns(next)
    netDnsPut(dnsInput(next))
      .then(setDns)
      .catch((e: unknown) => {
        setDns(undefined)
        setError(errText(e))
      })
  }
  const saveSafety = (next: Safety) => {
    setError(undefined)
    setSafety(next)
    netSafetyPut(next).catch((e: unknown) => {
      setSafety(undefined)
      setError(errText(e))
    })
  }
  const saveRules = (next: { default: string; rules: Rule[] }) => {
    if (!rules) return
    setRulesError(undefined)
    setSaving(true)
    setRules({ ...rules, ...next })
    netRulesPut({ ...next, version: rules.version })
      .then((v) => {
        setRules(v)
        exitsQ.reload()
      })
      .catch((e: unknown) => {
        setRules(undefined)
        setRulesError(errText(e))
        if (e instanceof ApiError && e.status === 409) rulesQ.reload()
      })
      .finally(() => setSaving(false))
  }

  const view: View = link.view
  const tabs = (
    <SegmentedControl
      aria-label={t("internet.tabs.label")}
      value={view}
      onValueChange={(v) => navigate(viewPath(viewOf(v), match.query))}
    >
      <SegmentedControlItem value="dns">{t("internet.tabs.dns")}</SegmentedControlItem>
      <SegmentedControlItem value="vpn">{t("internet.tabs.vpn")}</SegmentedControlItem>
      <SegmentedControlItem value="route">{t("internet.tabs.routing")}</SegmentedControlItem>
    </SegmentedControl>
  )
  const status =
    dns && rules
      ? t("internet.page.status", {
          resolver: current ? resolverName(current) : dns.resolver,
          connected: connectedCount(exits),
          rules: enabledRules,
        })
      : undefined

  let body
  if (view === "dns") {
    body =
      failed(dnsQ) ??
      failed(resolversQ) ??
      (dns ? (
        <DnsView
          dns={dns}
          resolvers={resolvers}
          devices={dir.devices}
          names={dir}
          onSave={saveDns}
          onSaved={(next) => {
            setDns(next)
            dnsQ.reload()
          }}
        />
      ) : (
        <Loading />
      ))
  } else if (view === "vpn") {
    body =
      failed(exitsQ) ??
      (exitsQ.data ? (
        <VpnView
          exits={exits}
          safety={safety}
          devices={dir.devices}
          names={{
            device: dir.device,
            app: dir.app,
            rule: (id) => {
              const i = rules?.rules.findIndex((r) => r.id === id) ?? -1
              return i >= 0 ? i + 1 : undefined
            },
          }}
          onExitsChanged={() => {
            exitsQ.reload()
            rulesQ.reload()
          }}
          onSafety={saveSafety}
        />
      ) : (
        <Loading />
      ))
  } else {
    body =
      failed(rulesQ) ??
      (rules ? (
        <RouteView
          view={rules}
          exits={choices}
          named={exits}
          devices={dir.devices}
          apps={dir.apps}
          names={dir}
          link={link}
          saving={saving}
          error={rulesError}
          onRules={saveRules}
        />
      ) : (
        <Loading />
      ))
  }

  return (
    <PageShell
      section="network"
      title={t("internet.page.title")}
      subtitle={t("internet.page.subtitle")}
      tabs={tabs}
      status={status}
    >
      <div className="grid max-w-220 min-w-0 gap-4.5 px-5.5 pt-4 pb-8">
        <ErrorNote text={error} />
        {body}
      </div>
    </PageShell>
  )
}
