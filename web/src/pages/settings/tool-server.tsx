import { Field, Input, MoreMenu, StatusLabel, Tag, type Status } from "@popcan/ui"
import { useId, useMemo, useState, type ReactNode } from "react"
import {
  mcpServerCheck,
  mcpServerClient,
  mcpServerDelete,
  mcpServerSignIn,
  mcpServerTool,
  mcpServerUpdate,
  type ExternalServer,
  type ExternalTool,
  type McpServerToolRequest,
  type ServerSignIn,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt, ErrorLine, useAct } from "../../lib/act"
import { confirmKey, mayOpen, MCP_SIGN_IN_PATH, problemKey, returnsHere, signInStateKey } from "../mcp-sign-in-model"
import {
  failureKey,
  overLimit,
  schemaText,
  SERVER_REACHES,
  serverStatus,
  STATUS_DOT,
  toolUse,
  toolPatch,
  type ServerReach,
  type ServerStatus,
  type ToolUse,
} from "./agent-mcp-servers-model"
import { toConnections } from "./connection-page"
import { useHead } from "./head"
import { Act, Ask, Dlg, DlgActions, Flip, Group, NoRows, Pick, Row } from "./quiet"
import { saidWhen } from "./said"

/** Says a refusal of a tool server or its provider in the panel's own words. */
export async function inWords<T>(go: () => Promise<T>): Promise<T> {
  try {
    return await go()
  } catch (err) {
    const key = problemKey(err)
    throw key ? new Error(t(key), { cause: err }) : err
  }
}

const WORDS: Readonly<Record<ServerStatus, MessageKey>> = {
  off: "common.state.off",
  never: "agentp.mcpServers.neverChecked",
  error: "agentp.conn.state.error",
  waiting: "agentp.mcpServers.waiting",
  ok: "agentp.conn.state.ready",
}

export function serverLook(server: ExternalServer): readonly [Status, MessageKey] {
  if (server.enabled && server.signIn && server.signIn.state !== "ok") return ["warn", "agentp.conn.state.signIn"]
  const status = serverStatus(server)
  return [STATUS_DOT[status], WORDS[status]]
}

export const reachOptions = () =>
  SERVER_REACHES.map((value) => ({ value, label: t(`agentp.mcpServers.reach.${value}`) }))

const nameOf = (tool: ExternalTool) => tool.title || tool.name

const Schema = ({ tool }: { tool: ExternalTool }) => (
  <pre
    dir="ltr"
    className="max-h-60 overflow-auto rounded-lg bg-hover p-3 font-mono text-2xs whitespace-pre-wrap [overflow-wrap:anywhere]"
    // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
    tabIndex={0}
  >
    {schemaText(tool.schema)}
  </pre>
)

type Change = (tool: ExternalTool, body: McpServerToolRequest) => void

function NewTool({ tool, onChange }: { tool: ExternalTool; onChange: Change }) {
  const name = nameOf(tool)
  const answer = (enabled: boolean) => onChange(tool, { allow: true, hash: tool.hash, enabled })
  return (
    <div className="min-w-0 pb-3">
      <Row
        label={
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            {name}
            <Tag tone="warn">
              {t(
                tool.state === "changed" ? "agentp.mcpServers.tool.state.changed" : "agentp.mcpServers.tool.state.new",
              )}
            </Tag>
          </span>
        }
        hint={<ToolWords tool={tool} />}
      >
        <Act aria-label={t("agentp.mcpServers.tool.keepOffOf", { name })} onClick={() => answer(false)}>
          {t("agentp.mcpServers.tool.keepOff")}
        </Act>
        <Act aria-label={t("agentp.mcpServers.tool.allowOf", { name })} onClick={() => answer(true)}>
          {t("agentp.mcpServers.tool.allow")}
        </Act>
      </Row>
      <details className="min-w-0 text-sm">
        <summary className="w-fit cursor-pointer text-muted-foreground max-md:py-3">
          {t("agentp.mcpServers.tool.schema")}
        </summary>
        <div className="pt-2">
          <Schema tool={tool} />
        </div>
      </details>
    </div>
  )
}

const ToolWords = ({ tool }: { tool: ExternalTool }) => (
  <>
    {tool.title && (
      <span dir="ltr" className="block font-mono text-2xs">
        {tool.name}
      </span>
    )}
    <span dir="auto" className="whitespace-pre-wrap">
      {tool.description}
    </span>
  </>
)

function ToolDialog({ tool, onClose, onChange }: { tool: ExternalTool; onClose: () => void; onChange: Change }) {
  return (
    <Dlg onClose={onClose} title={nameOf(tool)} description={<ToolWords tool={tool} />}>
      <Flip
        label={t("agentp.mcpServers.tool.mutates")}
        hint={t("agentp.mcpServers.tool.mutatesHint")}
        checked={tool.mutates}
        onChange={(mutates) => onChange(tool, { mutates })}
      />
      <div className="grid min-w-0 gap-2">
        <h3 className="text-sm font-medium">{t("agentp.mcpServers.tool.schema")}</h3>
        <Schema tool={tool} />
      </div>
    </Dlg>
  )
}

function Tools({ server, onChange }: { server: ExternalServer; onChange: Change }) {
  const [open, setOpen] = useState<string>()
  const waiting = server.tools.filter((x) => x.state !== "ok")
  const known = server.tools.filter((x) => x.state === "ok")
  const one = known.find((x) => x.name === open)
  return (
    <>
      {waiting.length > 0 && (
        <Group title={t("agentp.mcpServers.waits.title")} description={t("agentp.mcpServers.tool.stateHint")}>
          {waiting.map((x) => (
            <NewTool key={x.name} tool={x} onChange={onChange} />
          ))}
        </Group>
      )}
      <Group title={t("agentp.mcpServers.toolsTitle")} description={t("agentp.mcpServers.toolsHint")}>
        {known.map((x) => (
          <div key={x.name} className="flex min-w-0 items-center gap-2">
            <div className="min-w-0 flex-1">
              <Pick
                label={nameOf(x)}
                hint={
                  <>
                    <span dir="auto" className="line-clamp-2">
                      {x.description}
                    </span>
                    {overLimit(server, x) && (
                      <span className="block text-warn">{t("agentp.mcpServers.tool.overLimit")}</span>
                    )}
                  </>
                }
                value={toolUse(x)}
                options={(["off", "ask", "free"] as const).map((value) => ({
                  value,
                  label: t(`agentp.mcpServers.tool.use.${value}`),
                }))}
                onValueChange={(v) => onChange(x, toolPatch(v as ToolUse))}
              />
            </div>
            <MoreMenu
              label={t("agentp.mcpServers.tool.more", { name: nameOf(x) })}
              className="max-md:size-11"
              items={[{ id: "about", label: t("agentp.mcpServers.tool.about"), onSelect: () => setOpen(x.name) }]}
            />
          </div>
        ))}
        {known.length === 0 && (
          <NoRows>
            {t(
              waiting.length > 0
                ? "agentp.mcpServers.noneAllowed"
                : server.checkedAt > 0
                  ? "agentp.mcpServers.noTools"
                  : "agentp.mcpServers.neverChecked",
            )}
          </NoRows>
        )}
      </Group>
      {one && <ToolDialog tool={one} onClose={() => setOpen(undefined)} onChange={onChange} />}
    </>
  )
}

function ClientDialog({
  id,
  signIn,
  address,
  onClose,
  onDone,
}: {
  id: string
  signIn: ServerSignIn
  address: string
  onClose: () => void
  onDone: () => void
}) {
  const form = useId()
  const [clientId, setClientId] = useState(signIn.clientId ?? "")
  const [secret, setSecret] = useState("")
  const { busy, error, act } = useAct(onDone)
  const ready = clientId.trim() !== "" || secret.trim() === ""
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.mcpServers.oauth.client.title")}
      description={t("agentp.mcpServers.oauth.client.intro", { address })}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("common.action.save")}
          busy={busy !== undefined}
          disabled={!ready}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready) return
          act("save", () =>
            inWords(() =>
              mcpServerClient({ id }, { clientId: clientId.trim(), clientSecret: secret.trim() || undefined }),
            ).then(onClose),
          )
        }}
      >
        <Field label={t("agentp.mcpServers.oauth.client.id")}>
          <Input
            dir="ltr"
            value={clientId}
            maxLength={1024}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setClientId(e.target.value)}
          />
        </Field>
        <Field
          label={t("agentp.mcpServers.oauth.client.secret")}
          description={t("agentp.mcpServers.oauth.client.secretHint")}
        >
          <Input
            type="password"
            value={secret}
            maxLength={2048}
            autoComplete="off"
            onChange={(e) => setSecret(e.target.value)}
          />
        </Field>
      </form>
      <ErrorLine text={error} />
    </Dlg>
  )
}

const warn = (text: string): ReactNode => <span className="block text-warn">{text}</span>

function ProviderSignIn({
  server,
  signIn,
  onChanged,
}: {
  server: ExternalServer
  signIn: ServerSignIn
  onChanged: () => void
}) {
  const [editing, setEditing] = useState(false)
  const [provider, setProvider] = useState<string>()
  const here = returnsHere(window.location)
  const address = window.location.origin + MCP_SIGN_IN_PATH
  const open = (agreed?: string) =>
    void attempt(() =>
      inWords(async () => {
        const { url, provider: named } = await mcpServerSignIn({ id: server.id }, { provider: agreed })
        if (!url) {
          setProvider(named)
          return
        }
        if (!mayOpen(url)) throw new Error(t("agentp.mcpServers.failure.url"))
        window.location.assign(url)
      }),
    )
  const said = t(signInStateKey(signIn), { address, provider: signIn.provider || server.name })
  return (
    <Group title={t("agentp.mcpServers.oauth.title")}>
      <Row
        label={t(signIn.state === "ok" ? "agentp.mcpServers.oauth.signedIn" : "agentp.mcpServers.signIn")}
        hint={
          <>
            {signIn.state === "again" || signIn.state === "scope" ? warn(said) : said}
            {!here && warn(t("agentp.mcpServers.oauth.problem.panelAddress"))}
            {here && signIn.waiting && warn(t("agentp.mcpServers.oauth.refusedAddress", { address }))}
          </>
        }
      >
        <Act variant={signIn.state === "ok" ? "ghost" : "neutral"} disabled={!here} onClick={() => open()}>
          {t(signIn.state === "new" ? "agentp.mcpServers.oauth.start" : "agentp.mcpServers.oauth.again")}
        </Act>
      </Row>
      <Row
        label={t("agentp.mcpServers.oauth.client.title")}
        hint={
          !signIn.clientId
            ? t("agentp.mcpServers.oauth.client.none")
            : signIn.hasSecret
              ? t("agentp.mcpServers.oauth.client.withSecret", { id: signIn.clientId })
              : signIn.clientId
        }
      >
        <Act aria-label={t("agentp.mcpServers.oauth.client.setLabel")} onClick={() => setEditing(true)}>
          {t("settings.action.set")}
        </Act>
      </Row>
      {editing && (
        <ClientDialog
          id={server.id}
          signIn={signIn}
          address={address}
          onClose={() => setEditing(false)}
          onDone={onChanged}
        />
      )}
      <Ask
        open={provider !== undefined}
        onClose={() => setProvider(undefined)}
        title={t("agentp.mcpServers.oauth.confirm.title")}
        description={t(confirmKey(signIn), { server: server.name, provider: provider ?? "" })}
        confirm={t("settings.action.goOn")}
        tone="primary"
        onConfirm={() => open(provider)}
      />
    </Group>
  )
}

/** One tool server: its new tools first, then what each tool may do, and how it is reached. */
export function ToolServer({
  server,
  now,
  onChanged,
  onLeft,
}: {
  server: ExternalServer
  now: number
  onChanged: () => void
  onLeft: (provider: string | undefined) => void
}) {
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)
  const { id, name } = server
  const [dot, word] = serverLook(server)
  useHead(
    useMemo(
      () => ({
        title: name,
        description: t("agentp.mcpServers.about"),
        aside: (
          <span role="status">
            <StatusLabel status={dot}>{t(word)}</StatusLabel>
          </span>
        ),
        parent: { label: t("settings.map.models.label"), onBack: toConnections },
      }),
      [name, dot, word],
    ),
  )
  const run = (go: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(() => inWords(go)).then(() => {
      setBusy(false)
      onChanged()
    })
  }
  return (
    <>
      {server.signIn && <ProviderSignIn server={server} signIn={server.signIn} onChanged={onChanged} />}
      <Tools server={server} onChange={(tool, body) => run(() => mcpServerTool({ id, name: tool.name }, body))} />
      <Group title={t("agentp.mcpServers.connection")}>
        <Flip
          label={t("agentp.mcpServers.enabled")}
          checked={server.enabled}
          disabled={busy}
          onChange={(enabled) => run(() => mcpServerUpdate({ id }, { enabled }))}
        />
        <Pick
          label={t("agentp.mcpServers.who")}
          hint={t("agentp.mcpServers.whoHint")}
          value={server.reach}
          disabled={busy}
          options={reachOptions()}
          onValueChange={(v) => run(() => mcpServerUpdate({ id }, { reach: v as ServerReach }))}
        />
        <Row
          label={t("agentp.mcpServers.url")}
          hint={
            <>
              <span dir="ltr" className="select-text">
                {server.url}
              </span>
              {server.private && <span className="block">{t("agentp.mcpServers.private")}</span>}
            </>
          }
        />
        <Row
          label={t("agentp.mcpServers.list")}
          hint={
            <span role="status" className={server.error ? "text-danger" : undefined}>
              {server.error
                ? t("agentp.mcpServers.error", { error: t(failureKey(server.error)) })
                : server.checkedAt
                  ? t("agentp.mcpServers.checked", { time: saidWhen(server.checkedAt, now) })
                  : t("agentp.mcpServers.neverChecked")}
            </span>
          }
        >
          <Act loading={busy} onClick={() => run(() => mcpServerCheck({ id }))}>
            {t("agentp.mcpServers.check")}
          </Act>
        </Row>
      </Group>
      <Act
        variant="danger-ghost"
        className="justify-self-start text-danger"
        disabled={busy}
        onClick={() => setRemoving(true)}
      >
        {t("settings.action.removeOf", { name })}
      </Act>
      <Ask
        open={removing}
        onClose={() => setRemoving(false)}
        title={t("agentp.conn.removeTitle", { name })}
        description={t("agentp.mcpServers.removeHint")}
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={() =>
          run(() =>
            mcpServerDelete({ id }).then((r) => {
              onLeft(r.signInLeftAt)
              toConnections()
            }),
          )
        }
      />
    </>
  )
}
