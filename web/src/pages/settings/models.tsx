import { StatusLabel } from "@popcan/ui"
import { useMemo, useState } from "react"
import {
  agentConnections,
  agentExternals,
  agentStatus,
  mcpServers,
  type ExternalServer,
  type ModelConnection,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { ModelRoles } from "./agent-roles"
import type { BodyProps } from "./body"
import { AddConnection } from "./connection-add"
import { ConnectionPage, connectionPath, lookOf } from "./connection-page"
import { useHead } from "./head"
import { Act, Group, NoRows, OpenRow, Quiet, SettingFlip } from "./quiet"
import { serverLook, ToolServer } from "./tool-server"

function about(c: ModelConnection, vendor: string | undefined): string {
  const kind =
    c.kind === "external"
      ? t("agentp.conn.kind.app", { vendor: vendor ?? c.provider })
      : t("agentp.conn.kind.model", { model: c.model })
  const local = c.local ? t("agentp.conn.kind.local", { kind }) : kind
  return c.default ? t("agentp.conn.kind.default", { kind: local }) : local
}

function All({
  s,
  now,
  list,
  servers,
  vendorOf,
  left,
  onAdd,
  onChanged,
}: {
  s: Settings
  now: number
  list: ReturnType<typeof useQuery<ModelConnection[]>>
  servers: ReturnType<typeof useQuery<ExternalServer[]>>
  vendorOf: (id: string) => string | undefined
  left: string | undefined
  onAdd: () => void
  onChanged: () => void
}) {
  useHead(useMemo(() => ({ description: t("agentp.connections.intro") }), []))
  const empty = list.data?.length === 0 && servers.data?.length === 0
  return (
    <>
      <Group
        title={t("agent.connections.label")}
        action={
          <Act aria-label={t("agentp.add.button")} onClick={onAdd}>
            {t("common.action.add")}
          </Act>
        }
      >
        <Loaded q={list}>
          {(all) =>
            all.map((c) => {
              const [status, word] = lookOf(c, now)
              return (
                <OpenRow
                  key={c.id}
                  label={c.name}
                  hint={about(c, vendorOf(c.provider))}
                  value={<StatusLabel status={status}>{t(word)}</StatusLabel>}
                  href={connectionPath(c.id)}
                />
              )
            })
          }
        </Loaded>
        <Loaded q={servers}>
          {(all) =>
            all.map((x) => {
              const [status, word] = serverLook(x)
              return (
                <OpenRow
                  key={x.id}
                  label={x.name}
                  hint={t("agentp.conn.kind.tools", { count: x.tools.length })}
                  value={<StatusLabel status={status}>{t(word)}</StatusLabel>}
                  href={connectionPath(x.id)}
                />
              )
            })
          }
        </Loaded>
        {empty && <NoRows>{t("agentp.conn.none")}</NoRows>}
      </Group>
      {left && (
        <p role="status" className="text-sm text-warn">
          {t("agentp.mcpServers.oauth.leftAt", { provider: left })}
        </p>
      )}
      <Group title={t("agentp.leaves.title")} description={t("agentp.leaves.hint")}>
        <SettingFlip
          s={s}
          k="agent.consent"
          label={t("agentp.setting.agent.consent")}
          hint={t("agentp.settingHint.agent.consent")}
          saved={onChanged}
        />
        <SettingFlip
          s={s}
          k="models.consent"
          label={t("agentp.role.consent")}
          hint={t("agentp.role.consentHint")}
          saved={onChanged}
        />
      </Group>
      {s.ready && s.get("agent.consent") !== "true" && (
        <p role="status" className="text-sm text-warn">
          {t("agentp.leaves.off")}
        </p>
      )}
      {list.data && <ModelRoles connections={list.data} changes={s.get("models.consent")} onChanged={onChanged} />}
      <Group title={t("agentp.group.model")}>
        <SettingFlip
          s={s}
          k="agent.enabled"
          label={t("agentp.setting.agent.enabled")}
          hint={t("agentp.settingHint.agent.enabled")}
          saved={onChanged}
        />
      </Group>
    </>
  )
}

/** What agents run on: model keys, agent apps and tool servers, and the model of each kind of work. */
export function Models({ s, now, item }: BodyProps) {
  const status = useQuery("agent-status", () => agentStatus(), 10_000)
  const list = useQuery("agent-connections", () => agentConnections(), 5000)
  const agents = useQuery("agent-externals", () => agentExternals())
  const servers = useQuery("mcp-servers", () => mcpServers())
  const [adding, setAdding] = useState(false)
  const [left, setLeft] = useState<string>()
  const changed = () => {
    status.reload()
    list.reload()
    agents.reload()
    servers.reload()
  }
  const connection = list.data?.find((c) => c.id === item)
  const server = servers.data?.find((x) => x.id === item)
  const agentOf = (id: string) => agents.data?.find((a) => a.id === id)
  if (connection)
    return (
      <ConnectionPage
        key={connection.id}
        c={connection}
        agent={connection.kind === "external" ? agentOf(connection.provider) : undefined}
        status={status.data}
        now={now}
        onChanged={changed}
      />
    )
  if (server) return <ToolServer key={server.id} server={server} now={now} onChanged={changed} onLeft={setLeft} />
  if (item !== undefined)
    return <Loaded q={list}>{() => <Loaded q={servers}>{() => <Quiet>{t("agentp.conn.gone")}</Quiet>}</Loaded>}</Loaded>
  return (
    <>
      <All
        s={s}
        now={now}
        list={list}
        servers={servers}
        vendorOf={(id) => agentOf(id)?.vendor}
        left={left}
        onAdd={() => {
          setLeft(undefined)
          setAdding(true)
        }}
        onChanged={changed}
      />
      {adding && (
        <AddConnection
          agents={agents.data}
          onClose={() => setAdding(false)}
          onAdded={(id) => {
            setAdding(false)
            changed()
            navigate(connectionPath(id))
          }}
        />
      )}
    </>
  )
}
