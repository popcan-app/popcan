import { Button } from "@popcan/ui"
import { useMemo } from "react"
import { agentConnections, agentStatus, tokensList, type AgentStatus, type ModelConnection } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { problemOf, problemPage } from "../agent-model"
import { AgentPolicy } from "./agent-policy"
import { problemText } from "./agent-problem"
import type { BodyProps } from "./body"
import { Grants } from "./grants"
import { useHead } from "./head"
import { settingsPath } from "./map"
import { splitTokens } from "./model"
import { Group, PageRow } from "./quiet"

export function ProblemNote({
  status,
  connections,
  className = "",
}: {
  status: AgentStatus | undefined
  connections: readonly ModelConnection[]
  className?: string
}) {
  const p = status
    ? problemOf(
        status,
        connections.find((c) => c.default),
      )
    : undefined
  if (!p) return null
  return (
    <div className={`flex min-w-0 flex-wrap items-center gap-2 rounded-lg bg-warn-soft px-3 py-2 text-sm ${className}`}>
      <span className="min-w-0 flex-1">{problemText(p, status)}</span>
      <Button size="sm" className="max-md:min-h-11" onClick={() => navigate(settingsPath(problemPage(p)))}>
        {t("agentp.problem.fix")}
      </Button>
    </div>
  )
}

export function Agents({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("approvals.work.description") }), []))
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const list = useQuery("agent-connections", () => agentConnections(), 30_000)
  const tokens = useQuery("settings-tokens", () => tokensList())
  const { mcp, api } = splitTokens(tokens.data ?? [])
  return (
    <>
      <ProblemNote status={status.data} connections={list.data ?? []} />
      <AgentPolicy s={s} status={status.data} onSaved={status.reload} />
      <Grants />
      <Group title={t("settings.map.more")}>
        <PageRow page="agents/services" />
        <PageRow
          page="account/keys"
          value={tokens.data && t("settings.access.count", { count: mcp.length + api.length })}
        />
        <PageRow page="agents/models" />
        <PageRow page="agents/rules" />
      </Group>
    </>
  )
}
