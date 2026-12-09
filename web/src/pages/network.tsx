import { SegmentedControl, SegmentedControlItem, Skeleton } from "@popcan/ui"
import { useState, useSyncExternalStore } from "react"
import {
  netDnsAllow,
  netDnsGet,
  netDnsPut,
  netExits,
  netResolvers,
  netRulesGet,
  netRulesPut,
  netSafetyGet,
  netSafetyPut,
  type DNSSettings,
  type RulesInput,
  type RulesView,
  type SafetyView,
} from "../api/api.gen"
import { t } from "../i18n"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { useDirectory } from "./internet/directory"
import { addAllow, dnsInput, listsPending, resolverInUse } from "./internet/dns-model"
import { DnsView } from "./internet/dns-view"
import { errText } from "./internet/errors"
import { connectedCount, exitChoices } from "./internet/exits-model"
import { ErrorNote, Failed, kitExits } from "./internet/parts"
import { deepLink, referencedExits, viewOf, viewPath, type View } from "./internet/route-model"
import { RouteView } from "./internet/route-view"
import { createSaved } from "./internet/saved"
import { VpnView } from "./internet/vpn-view"

function useSaved<T>(key: string, fetcher: () => Promise<T>, interval: (value: T | undefined) => number) {
  const [saved] = useState(() => createSaved(fetcher))
  const { value, saving } = useSyncExternalStore(saved.subscribe, saved.get)
  const { error, reload } = useQuery(key, saved.load, interval(value))
  return { data: value, saving, error, reload, save: saved.save, latest: () => saved.get().value }
}

const everyMinute = () => 60_000
const dnsInterval = (dns: DNSSettings | undefined) => (dns && listsPending(dns.lists) ? 10_000 : 60_000)

function Loading() {
  return (
    <div className="grid gap-3">
      <Skeleton className="h-24" />
      <Skeleton className="h-40" />
    </div>
  )
}

function failed(q: { error: Error | undefined; data: unknown; reload: () => void }) {
  return q.error && !q.data ? <Failed error={q.error} onRetry={q.reload} /> : null
}

export default function Page({ match }: RouteProps) {
  const link = deepLink(match.query)
  const dir = useDirectory()
  const dnsQ = useSaved<DNSSettings>("net:dns", () => netDnsGet(), dnsInterval)
  const resolversQ = useQuery("net:resolvers", () => netResolvers())
  const exitsQ = useQuery("net:exits", () => netExits(), 15_000)
  const rulesQ = useSaved<RulesView>("net:rules", () => netRulesGet(), everyMinute)
  const safetyQ = useSaved<SafetyView>("net:safety", () => netSafetyGet(), everyMinute)
  const dns = dnsQ.data
  const rules = rulesQ.data
  const [error, setError] = useState<string>()
  const [rulesError, setRulesError] = useState<string>()

  const exits = exitsQ.data ?? []
  const choices = kitExits(exitChoices(exits, referencedExits(rules)))
  const resolvers = resolversQ.data ?? []
  const enabledRules = rules?.rules.filter((r) => r.enabled).length ?? 0

  const saveDns = (change: (current: DNSSettings) => DNSSettings) => {
    setError(undefined)
    dnsQ.save({ apply: change, send: (next) => netDnsPut(dnsInput(next)) }).catch((e: unknown) => setError(errText(e)))
  }
  const allow = (domain: string) =>
    dnsQ.save({
      apply: (cur) => ({ ...cur, allow: addAllow(cur.allow, domain) }),
      send: () => netDnsAllow({ domain }),
    })
  const saveSafety = (patch: Partial<SafetyView>) => {
    setError(undefined)
    safetyQ
      .save({
        apply: (cur) => ({ ...cur, ...patch }),
        send: ({ killSwitch, vpnDns, reconnect }) => netSafetyPut({ killSwitch, vpnDns, reconnect }),
      })
      .catch((e: unknown) => setError(errText(e)))
  }
  const saveRules = async (next: RulesInput) => {
    setRulesError(undefined)
    await rulesQ.save({
      apply: (cur) => ({ ...cur, default: next.default, rules: next.rules }),
      send: () => netRulesPut(next),
    })
    exitsQ.reload()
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
    dns && rules && exitsQ.data && resolversQ.data
      ? t("internet.page.status", {
          resolver: resolverInUse(dns, resolvers).name,
          connected: connectedCount(exits),
          rules: enabledRules,
        })
      : undefined

  let body
  if (view === "dns") {
    body =
      failed(dnsQ) ??
      failed(resolversQ) ??
      (dns && resolversQ.data ? (
        <DnsView dns={dns} resolvers={resolvers} devices={dir.devices} names={dir} onSave={saveDns} onAllow={allow} />
      ) : (
        <Loading />
      ))
  } else if (view === "vpn") {
    body =
      failed(exitsQ) ??
      (exitsQ.data ? (
        <VpnView
          exits={exits}
          safety={safetyQ.data}
          safetyError={safetyQ.error}
          onSafetyRetry={safetyQ.reload}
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
      failed(exitsQ) ??
      (rules && exitsQ.data ? (
        <RouteView
          view={rules}
          exits={choices}
          named={exits}
          devices={dir.devices}
          apps={dir.apps}
          names={dir}
          link={link}
          saving={rulesQ.saving}
          error={rulesError}
          onRules={(next) => void saveRules(next).catch((e: unknown) => setRulesError(errText(e)))}
          onRuleSave={saveRules}
          latest={rulesQ.latest}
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
