import {
  AlertDialog,
  AlertDialogContent,
  Button,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  LoadError,
  SettingsAction,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  StatusDot,
  Switch,
  Tag,
} from "@popcan/ui"
import { Plus, RefreshCw } from "lucide-react"
import { useState } from "react"
import {
  mcpServerAdd,
  mcpServerCheck,
  mcpServerClient,
  mcpServerDelete,
  mcpServers,
  mcpServerSignIn,
  mcpServerTool,
  mcpServerUpdate,
  type ExternalServer,
  type ExternalTool,
  type McpServerToolRequest,
  type ServerSignIn,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import {
  draftOk,
  EMPTY_DRAFT,
  failureKey,
  overLimit,
  schemaText,
  SERVER_AUTHS,
  SERVER_REACHES,
  serverNameOk,
  serverStatus,
  serverUrlOk,
  STATUS_DOT,
  type ServerAuth,
  type ServerDraft,
  type ServerReach,
} from "./agent-mcp-servers-model"
import { confirmKey, mayOpen, MCP_SIGN_IN_PATH, problemKey, returnsHere, signInStateKey } from "../mcp-sign-in-model"

const errText = (err: unknown) => {
  const key = problemKey(err)
  if (key) return t(key)
  return err instanceof Error && err.message ? err.message : t("app.error")
}

const returnAddress = () => window.location.origin + MCP_SIGN_IN_PATH

const reachOptions = () =>
  SERVER_REACHES.map((value) => ({
    value,
    label: t(`agentp.mcpServers.reach.${value}`),
  }))

function AddServer({ onDone }: { onDone: () => void }) {
  const [d, setD] = useState<ServerDraft>(EMPTY_DRAFT)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const set = (p: Partial<ServerDraft>) => setD({ ...d, ...p })
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (busy || !draftOk(d)) return
        setBusy(true)
        setError(undefined)
        mcpServerAdd({
          name: d.name,
          url: d.url.trim(),
          auth: d.auth,
          token: d.auth === "bearer" ? d.token : undefined,
          private: d.private,
          reach: d.reach,
        })
          .then(onDone)
          .catch((err: unknown) => setError(errText(err)))
          .finally(() => setBusy(false))
      }}
    >
      <Field
        label={t("agentp.mcpServers.name")}
        description={t("agentp.mcpServers.nameHint")}
        error={d.name && !serverNameOk(d.name) ? t("agentp.mcpServers.nameHint") : undefined}
      >
        <Input
          value={d.name}
          maxLength={12}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => set({ name: e.target.value })}
        />
      </Field>
      <Field
        label={t("agentp.mcpServers.url")}
        description={t("agentp.mcpServers.urlHint")}
        error={d.url && !serverUrlOk(d.url, d.private) ? t("agentp.mcpServers.urlHint") : undefined}
      >
        <Input
          type="url"
          value={d.url}
          maxLength={512}
          autoComplete="off"
          spellCheck={false}
          placeholder="https://"
          onChange={(e) => set({ url: e.target.value })}
        />
      </Field>
      <SettingsRow
        label={t("agentp.mcpServers.private")}
        description={t("agentp.mcpServers.privateHint")}
        className="px-0"
      >
        <Switch
          aria-label={t("agentp.mcpServers.private")}
          checked={d.private}
          onCheckedChange={(on) => set({ private: on })}
        />
      </SettingsRow>
      <SettingsRow label={t("agentp.mcpServers.signIn")} className="px-0">
        <SettingsSelect
          label={t("agentp.mcpServers.signIn")}
          value={d.auth}
          options={SERVER_AUTHS.map((value) => ({
            value,
            label: t(`agentp.mcpServers.auth.${value}`),
          }))}
          onValueChange={(v) => set({ auth: v as ServerAuth })}
        />
      </SettingsRow>
      {d.auth === "bearer" && (
        <Field label={t("agentp.mcpServers.token")} description={t("agentp.mcpServers.tokenHint")}>
          <Input
            type="password"
            value={d.token}
            maxLength={4096}
            autoComplete="off"
            onChange={(e) => set({ token: e.target.value })}
          />
        </Field>
      )}
      {d.auth === "oauth" && (
        <p className="text-xs leading-normal text-muted-foreground">{t("agentp.mcpServers.oauth.addHint")}</p>
      )}
      <SettingsRow label={t("agentp.mcpServers.who")} description={t("agentp.mcpServers.whoHint")} className="px-0">
        <SettingsSelect
          label={t("agentp.mcpServers.who")}
          value={d.reach}
          options={reachOptions()}
          onValueChange={(v) => set({ reach: v as ServerReach })}
        />
      </SettingsRow>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <Button
        type="submit"
        variant="primary"
        className="justify-self-end"
        loading={busy}
        disabled={busy || !draftOk(d)}
      >
        {t("agentp.mcpServers.add")}
      </Button>
    </form>
  )
}

function ToolRow({
  tool,
  over,
  onChange,
}: {
  tool: ExternalTool
  over: boolean
  onChange: (body: McpServerToolRequest) => void
}) {
  const waiting = tool.state !== "ok"
  return (
    <SettingsRow
      label={
        <span className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs">{tool.name}</span>
          {tool.title && (
            <span dir="auto" className="text-xs">
              {tool.title}
            </span>
          )}
          {waiting && (
            <Tag tone="warn">
              {tool.state === "changed"
                ? t("agentp.mcpServers.tool.state.changed")
                : t("agentp.mcpServers.tool.state.new")}
            </Tag>
          )}
        </span>
      }
      description={
        <>
          {tool.description && (
            <span dir="auto" className={waiting ? "block whitespace-pre-wrap" : "line-clamp-3"}>
              {tool.description}
            </span>
          )}
          {waiting && (
            <span className="mt-1 block">
              <span className="block text-2xs font-semibold">{t("agentp.mcpServers.tool.schema")}</span>
              <pre className="max-h-48 overflow-auto rounded-sm bg-muted p-2 font-mono text-2xs [overflow-wrap:anywhere] whitespace-pre-wrap">
                {schemaText(tool.schema)}
              </pre>
            </span>
          )}
          {waiting && <span className="block text-warn">{t("agentp.mcpServers.tool.stateHint")}</span>}
          {over && <span className="block text-warn">{t("agentp.mcpServers.tool.overLimit")}</span>}
        </>
      }
    >
      <span className="flex min-w-0 flex-wrap items-center justify-end gap-3">
        {waiting ? (
          <Button size="sm" variant="primary" onClick={() => onChange({ allow: true, hash: tool.hash, enabled: true })}>
            {t("agentp.mcpServers.tool.allow")}
          </Button>
        ) : (
          <label className="flex items-center gap-1.5 text-xs">
            <Switch checked={tool.enabled} onCheckedChange={(on) => onChange({ enabled: on })} />
            {t("agentp.mcpServers.tool.enabled")}
          </label>
        )}
        <label className="flex items-center gap-1.5 text-xs">
          <Switch checked={tool.ask} onCheckedChange={(on) => onChange({ ask: on })} />
          {t("agentp.mcpServers.tool.ask")}
        </label>
        <label className="flex items-center gap-1.5 text-xs">
          <Switch checked={tool.mutates} onCheckedChange={(on) => onChange({ mutates: on })} />
          {t("agentp.mcpServers.tool.mutates")}
        </label>
      </span>
    </SettingsRow>
  )
}

function ClientForm({ id, signIn, onDone }: { id: string; signIn: ServerSignIn; onDone: () => void }) {
  const [clientId, setClientId] = useState(signIn.clientId ?? "")
  const [clientSecret, setClientSecret] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const ready = clientId.trim() !== "" || clientSecret.trim() === ""
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (busy || !ready) return
        setBusy(true)
        setError(undefined)
        mcpServerClient({ id }, { clientId: clientId.trim(), clientSecret: clientSecret.trim() || undefined })
          .then(onDone)
          .catch((err: unknown) => setError(errText(err)))
          .finally(() => setBusy(false))
      }}
    >
      <Field label={t("agentp.mcpServers.oauth.client.title")}>
        <Input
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
          value={clientSecret}
          maxLength={2048}
          autoComplete="off"
          onChange={(e) => setClientSecret(e.target.value)}
        />
      </Field>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <Button type="submit" variant="primary" className="justify-self-end" loading={busy} disabled={busy || !ready}>
        {t("agentp.mcpServers.oauth.client.save")}
      </Button>
    </form>
  )
}

function SignInRows({
  server,
  signIn,
  busy,
  act,
  onChanged,
}: {
  server: ExternalServer
  signIn: ServerSignIn
  busy: boolean
  act: (p: Promise<unknown>) => void
  onChanged: () => void
}) {
  const [editing, setEditing] = useState(false)
  const here = returnsHere(window.location)
  const address = returnAddress()
  const [provider, setProvider] = useState<string>()
  const open = async (agreed?: string) => {
    const { url, provider: named } = await mcpServerSignIn({ id: server.id }, { provider: agreed })
    if (!url) {
      setProvider(named)
      return
    }
    if (!mayOpen(url)) throw new Error(t("agentp.mcpServers.failure.url"))
    window.location.assign(url)
  }
  return (
    <>
      <SettingsRow
        label={t("agentp.mcpServers.signIn")}
        description={
          <>
            <span className={signIn.state === "again" || signIn.state === "scope" ? "block text-warn" : "block"}>
              {t(signInStateKey(signIn), { address, provider: signIn.provider || server.name })}
            </span>
            {!here && <span className="block text-warn">{t("agentp.mcpServers.oauth.problem.panelAddress")}</span>}
            {here && signIn.waiting && (
              <span className="block text-warn">{t("agentp.mcpServers.oauth.refusedAddress", { address })}</span>
            )}
          </>
        }
      >
        <Button
          size="sm"
          variant={signIn.state === "ok" ? "ghost" : "primary"}
          disabled={busy || !here}
          onClick={() => act(open())}
        >
          {signIn.state === "new" ? t("agentp.mcpServers.oauth.start") : t("agentp.mcpServers.oauth.again")}
        </Button>
      </SettingsRow>
      <SettingsRow
        label={t("agentp.mcpServers.oauth.client.title")}
        description={
          <span className="[overflow-wrap:anywhere]">
            {!signIn.clientId
              ? t("agentp.mcpServers.oauth.client.none")
              : signIn.hasSecret
                ? t("agentp.mcpServers.oauth.client.withSecret", { id: signIn.clientId })
                : signIn.clientId}
          </span>
        }
      >
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => setEditing(true)}>
          {t("agentp.mcpServers.oauth.client.set")}
        </Button>
      </SettingsRow>
      <Dialog open={editing} onOpenChange={setEditing}>
        <DialogContent
          {...kitProps.dialogContent}
          showClose
          title={t("agentp.mcpServers.oauth.client.title")}
          description={t("agentp.mcpServers.oauth.client.intro", { address })}
        >
          <ClientForm
            id={server.id}
            signIn={signIn}
            onDone={() => {
              setEditing(false)
              onChanged()
            }}
          />
        </DialogContent>
      </Dialog>
      <AlertDialog open={provider !== undefined} onOpenChange={(on) => !on && setProvider(undefined)}>
        {provider !== undefined && (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            tone="primary"
            title={t("agentp.mcpServers.oauth.confirm.title")}
            description={t(confirmKey(signIn), { server: server.name, provider })}
            confirmLabel={t("agentp.mcpServers.oauth.confirm.action")}
            onConfirm={() => act(open(provider))}
          />
        )}
      </AlertDialog>
    </>
  )
}

function ServerCard({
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
  const [error, setError] = useState<string>()
  const act = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.then(onChanged)
      .catch((err: unknown) => setError(errText(err)))
      .finally(() => setBusy(false))
  }
  const status = serverStatus(server)
  const checked = server.checkedAt
    ? t("agentp.mcpServers.checked", { time: when(server.checkedAt, now) })
    : t("agentp.mcpServers.neverChecked")
  return (
    <SettingsGroup
      title={server.name}
      action={
        <span className="flex items-center gap-1.5 text-2xs text-muted-foreground">
          <StatusDot status={STATUS_DOT[status]} label={null} />
          {t("agentp.mcpServers.tools", { count: server.tools.length })}
        </span>
      }
    >
      <SettingsRow
        label={<span className="font-mono text-xs [overflow-wrap:anywhere]">{server.url}</span>}
        description={server.error ? t("agentp.mcpServers.error", { error: t(failureKey(server.error)) }) : checked}
      >
        <span className="flex items-center gap-2">
          <Button
            size="sm"
            variant="ghost"
            loading={busy}
            disabled={busy}
            onClick={() => act(mcpServerCheck({ id: server.id }))}
          >
            <RefreshCw aria-hidden />
            {t("agentp.mcpServers.check")}
          </Button>
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("agentp.mcpServers.delete")}
            question={t("agentp.mcpServers.delete")}
            confirmLabel={t("common.action.remove")}
            onConfirm={() => act(mcpServerDelete({ id: server.id }).then((r) => onLeft(r.signInLeftAt)))}
          />
        </span>
      </SettingsRow>
      {server.signIn && (
        <SignInRows server={server} signIn={server.signIn} busy={busy} act={act} onChanged={onChanged} />
      )}
      <SettingsRow label={t("agentp.mcpServers.enabled")}>
        <Switch
          aria-label={t("agentp.mcpServers.enabled")}
          checked={server.enabled}
          disabled={busy}
          onCheckedChange={(on) => act(mcpServerUpdate({ id: server.id }, { enabled: on }))}
        />
      </SettingsRow>
      <SettingsRow label={t("agentp.mcpServers.who")} description={t("agentp.mcpServers.whoHint")}>
        <SettingsSelect
          label={t("agentp.mcpServers.who")}
          value={server.reach}
          options={reachOptions()}
          disabled={busy}
          onValueChange={(v) => act(mcpServerUpdate({ id: server.id }, { reach: v as ServerReach }))}
        />
      </SettingsRow>
      {server.checkedAt > 0 && server.tools.length === 0 && <SettingsRow label={t("agentp.mcpServers.noTools")} />}
      {server.tools.map((tool) => (
        <ToolRow
          key={tool.name}
          tool={tool}
          over={overLimit(server, tool)}
          onChange={(body) => act(mcpServerTool({ id: server.id, name: tool.name }, body))}
        />
      ))}
      {error && (
        <p role="alert" className="px-3 pb-2 text-sm text-danger">
          {error}
        </p>
      )}
    </SettingsGroup>
  )
}

export function McpServers() {
  const q = useQuery("mcp-servers", () => mcpServers())
  const [adding, setAdding] = useState(false)
  const [left, setLeft] = useState<string>()
  const now = useNow(60_000)
  return (
    <section aria-labelledby="mcp-servers" className="grid min-w-0 gap-2.5">
      <h2 id="mcp-servers" className="mx-1 text-2xs font-semibold text-muted-foreground">
        {t("agentp.mcpServers.title")}
      </h2>
      <p className="mx-1 max-w-[64ch] text-sm leading-normal text-muted-foreground">{t("agentp.mcpServers.intro")}</p>
      {q.error && !q.data ? (
        <LoadError {...kitProps.loadError} onRetry={q.reload} />
      ) : (
        <>
          {(q.data ?? []).map((s) => (
            <ServerCard key={s.id} server={s} now={now} onChanged={q.reload} onLeft={setLeft} />
          ))}
          {left && (
            <p role="status" className="mx-1 text-sm text-warn">
              {t("agentp.mcpServers.oauth.leftAt", { provider: left })}
            </p>
          )}
          <SettingsAction hint={q.data?.length === 0 ? t("agentp.mcpServers.empty") : undefined}>
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus aria-hidden />
              {t("agentp.mcpServers.add")}
            </Button>
          </SettingsAction>
        </>
      )}
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent
          {...kitProps.dialogContent}
          showClose
          title={t("agentp.mcpServers.add")}
          description={t("agentp.mcpServers.intro")}
        >
          <AddServer
            onDone={() => {
              setAdding(false)
              q.reload()
            }}
          />
        </DialogContent>
      </Dialog>
    </section>
  )
}
