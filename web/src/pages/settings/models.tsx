import { agentConnections, agentStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { Connections } from "./agent-connections"
import { McpServers } from "./agent-mcp-servers"
import { ModelRoles } from "./agent-roles"
import { AgentGroup, Loaded } from "./agents"

/** What agents run on: connections, tool servers and the model of each kind of work. */
export function Models() {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const list = useQuery("agent-connections", () => agentConnections(), 5000)
  const changed = () => {
    status.reload()
    list.reload()
  }
  return (
    <>
      <p className="max-w-[64ch] text-sm leading-normal text-muted-foreground">{t("agentp.connections.intro")}</p>
      <Loaded q={list}>
        <Connections list={list} status={status.data} onChanged={changed} />
      </Loaded>
      <McpServers />
      <AgentGroup title={t("agentp.group.model")} keys={["agent.enabled", "agent.consent"]} />
      <p className="text-xs text-muted-foreground">{t("agentp.consentNote")}</p>
      <Loaded q={list}>{list.data ? <ModelRoles connections={list.data} onChanged={changed} /> : null}</Loaded>
    </>
  )
}
