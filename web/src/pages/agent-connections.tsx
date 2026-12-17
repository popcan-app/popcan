import {
  BackendCard,
  type BackendUsage,
  Button,
  CodeBlock,
  DeviceCode,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsRow,
  Switch,
  Tag,
  buttonVariants,
} from "@popcan/ui"
import { Bot, Plus } from "lucide-react"
import { useId, useState } from "react"
import {
  agentConnectionCreate,
  agentConnectionDefault,
  agentConnectionDelete,
  agentConnectionReinstall,
  agentConnectionTest,
  agentConnectionUpdate,
  agentExternalAdd,
  agentExternals,
  agentSignIn,
  agentSignInCancel,
  agentSignInFinish,
  type AgentStatus,
  type ExternalAgent,
  type ModelConnection,
  type SignIn,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { locale, t, tIf } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import {
  agentsToAdd,
  connStatus,
  draftProblem,
  emptyDraft,
  hostList,
  modelNameOk,
  providerKey,
  PROVIDERS,
  withProvider,
  type ConnectionDraft,
  type Provider,
} from "./agent-model"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function viaOf(c: ModelConnection): string {
  if (c.baseUrl) return c.keySet ? t("agentp.conn.viaServer", { url: c.baseUrl }) : c.baseUrl
  const provider = providerKey(c.provider)
  return t("agentp.conn.viaProvider", { provider: provider ? t(provider) : c.provider })
}

function ConnectDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [draft, setDraft] = useState<ConnectionDraft>(emptyDraft)
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const own = draft.provider === "compatible"
  const problem = draftProblem(draft)
  const bad = (field: typeof problem) =>
    touched && field && problem === field ? t(`agentp.conn.bad.${field}`) : undefined
  const set = (key: keyof ConnectionDraft) => (e: { target: { value: string } }) =>
    setDraft({ ...draft, [key]: e.target.value })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("agentp.conn.new")}
        description={t("agentp.conn.newDescription")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            setTouched(true)
            if (problem) return
            setBusy(true)
            setError(undefined)
            agentConnectionCreate({
              provider: draft.provider,
              name: draft.name.trim(),
              model: draft.model.trim(),
              apiKey: draft.apiKey.trim(),
              baseUrl: draft.baseUrl.trim(),
            })
              .then(onDone)
              .catch((err: unknown) => {
                setError(errText(err))
                setBusy(false)
              })
          }}
        >
          <Field label={t("agentp.conn.provider")}>
            <Select value={draft.provider} onValueChange={(v) => setDraft(withProvider(draft, v as Provider))}>
              <SelectTrigger aria-label={t("agentp.conn.provider")} />
              <SelectContent>
                {PROVIDERS.map((p) => (
                  <SelectItem key={p} value={p}>
                    {t(`agentp.provider.${p}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("agentp.conn.name")} error={bad("name")}>
            <Input value={draft.name} onChange={set("name")} maxLength={60} dir="auto" />
          </Field>
          <Field label={t("agentp.conn.model")} description={t("agentp.conn.modelHint")} error={bad("model")}>
            <Input value={draft.model} onChange={set("model")} maxLength={128} autoComplete="off" />
          </Field>
          <Field
            label={t("agentp.conn.key")}
            description={t(own ? "agentp.conn.keyOptional" : "agentp.conn.keyHint")}
            error={bad("key")}
          >
            <Input
              type="password"
              value={draft.apiKey}
              onChange={set("apiKey")}
              maxLength={4096}
              autoComplete="new-password"
            />
          </Field>
          <Field
            label={t("agentp.conn.baseUrl")}
            description={t(own ? "agentp.conn.compatibleHint" : "agentp.conn.baseUrlHint")}
            error={bad("baseUrl") ?? bad("address")}
          >
            <Input value={draft.baseUrl} onChange={set("baseUrl")} maxLength={512} autoComplete="off" />
          </Field>
          {error ? (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          ) : null}
          <Button type="submit" variant="primary" disabled={busy}>
            {t("agentp.conn.connect")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ExternalFacts({ agent }: { agent: ExternalAgent }) {
  const about = tIf(`agentp.ext.about.${agent.id}`)
  return (
    <>
      {about ? <p>{about}</p> : null}
      {agent.hosts.length > 0 ? <p>{t("agentp.ext.reach", { hosts: hostList(agent.hosts, locale) })}</p> : null}
    </>
  )
}

function ExternalNotes({ agent }: { agent: ExternalAgent }) {
  return (
    <div className="grid gap-2 text-sm text-muted-foreground">
      <p>{t("agentp.ext.planNote", { vendor: agent.vendor })}</p>
      <p>{t("agentp.ext.ownerOnly")}</p>
      <ExternalFacts agent={agent} />
      <a
        href={agent.termsUrl}
        target="_blank"
        rel="noreferrer noopener"
        className="w-fit text-primary underline-offset-2 hover:underline"
      >
        {t("agentp.ext.terms", { vendor: agent.vendor })}
      </a>
    </div>
  )
}

function ModelField({
  agent,
  value,
  onChange,
}: {
  agent: ExternalAgent
  value: string
  onChange: (value: string) => void
}) {
  const id = useId()
  return (
    <Field
      label={t("agentp.ext.model")}
      description={t("agentp.ext.modelHint")}
      error={modelNameOk(value) ? undefined : t("agentp.conn.bad.model")}
    >
      <Input
        value={value}
        list={id}
        maxLength={128}
        autoComplete="off"
        spellCheck={false}
        onChange={(e) => onChange(e.target.value)}
      />
      <datalist id={id}>
        {agent.models.map((m) => (
          <option key={m} value={m} />
        ))}
      </datalist>
    </Field>
  )
}

function ExternalDialog({
  agent,
  connection,
  onClose,
  onDone,
}: {
  agent: ExternalAgent
  connection?: ModelConnection
  onClose: () => void
  onDone: () => void
}) {
  const [model, setModel] = useState(connection?.model ?? "")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const { name, vendor, version } = agent
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={connection ? t("agentp.ext.modelTitle", { name }) : t("agentp.ext.addTitle", { name })}
        description={connection ? undefined : t("agentp.ext.addDescription", { name, vendor, version })}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!modelNameOk(model)) return
            setBusy(true)
            setError(undefined)
            const body = { model: model.trim() }
            const p = connection
              ? agentConnectionUpdate({ id: connection.id }, body)
              : agentExternalAdd({ id: agent.id }, body)
            p.then(onDone).catch((err: unknown) => {
              setError(errText(err))
              setBusy(false)
            })
          }}
        >
          {connection ? null : <ExternalNotes agent={agent} />}
          {agent.pickModel ? <ModelField agent={agent} value={model} onChange={setModel} /> : null}
          {error ? (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          ) : null}
          <Button type="submit" variant="primary" disabled={busy || !modelNameOk(model)}>
            {connection ? t("agentp.ext.modelSave") : t("agentp.ext.add")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function RemoveDialog({
  connection,
  onClose,
  onRemove,
}: {
  connection: ModelConnection
  onClose: () => void
  onRemove: (dropSignIn: boolean) => void
}) {
  const [keep, setKeep] = useState(false)
  const name = connection.name
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("agentp.ext.removeTitle", { name })}
        description={t("agentp.ext.removeDescription", { name })}
      >
        <SettingsRow label={t("agentp.ext.keepSignIn")} description={t("agentp.ext.keepSignInHint")}>
          <Switch aria-label={t("agentp.ext.keepSignIn")} checked={keep} onCheckedChange={setKeep} />
        </SettingsRow>
        <div className="flex justify-end gap-2">
          <Button onClick={onClose}>{t("common.action.cancel")}</Button>
          <Button variant="danger" onClick={() => onRemove(!keep)}>
            {t("agentp.ext.remove")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function TerminalSignIn({ command }: { command: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <details className="min-w-0 text-sm">
      <summary className="w-fit cursor-pointer text-muted-foreground">{t("agentp.ext.signIn.terminal")}</summary>
      <div className="grid min-w-0 gap-1.5 pt-1.5">
        <p>{t("agentp.ext.signIn.terminalHint")}</p>
        <CodeBlock
          {...kitProps.codeBlock}
          label={t("agentp.ext.command")}
          code={command}
          wrap
          maxHeight="sm"
          copied={copied}
          copyLabel={t("common.action.copy")}
          onCopy={(code) => void navigator.clipboard.writeText(code).then(() => setCopied(true))}
        />
      </div>
    </details>
  )
}

function SignInSteps({
  connection: c,
  vendor,
  onDone,
}: {
  connection: ModelConnection
  vendor: string
  onDone: () => void
}) {
  const now = useNow()
  const [page, setPage] = useState<SignIn>()
  const [copied, setCopied] = useState(false)
  const [code, setCode] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.catch((err: unknown) => {
      setError(
        page && err instanceof ApiError && (err.status === 422 || err.status === 409)
          ? t("agentp.ext.signIn.refused")
          : errText(err),
      )
      setPage(undefined)
    }).finally(() => {
      setCode("")
      setBusy(false)
    })
  }
  const start = () => {
    setCopied(false)
    run(
      agentSignIn({ id: c.id }).then((p) => {
        setPage(p)
        onDone()
      }),
    )
  }
  const cancel = () => run(agentSignInCancel({ id: c.id }).then(() => setPage(undefined)))
  if (page?.code && !c.signInFailed) {
    const { code: userCode } = page
    return (
      <div className="grid min-w-0 gap-2.5">
        <DeviceCode
          {...kitProps.deviceCode}
          userCode={userCode}
          verificationUrl={page.url}
          expiresAt={page.expiresAt * 1000}
          now={now}
          instruction={t("agentp.ext.signIn.deviceHint", { vendor })}
          copied={copied}
          onCopy={(text) => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
          onCancel={cancel}
          onRestart={start}
        />
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        ) : null}
      </div>
    )
  }
  return (
    <div className="grid min-w-0 gap-2.5">
      {page && !page.code ? (
        <form
          className="grid min-w-0 gap-2.5"
          onSubmit={(e) => {
            e.preventDefault()
            if (code.trim()) run(agentSignInFinish({ id: c.id }, { code: code.trim() }).then(onDone))
          }}
        >
          <a
            href={page.url}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ size: "sm", className: "w-fit" })}
          >
            {t("agentp.ext.signIn.open", { vendor })}
          </a>
          <Field label={t("agentp.ext.signIn.code")} description={t("agentp.ext.signIn.codeHint", { vendor })}>
            <Input
              value={code}
              onChange={(e) => setCode(e.target.value)}
              maxLength={4096}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
          <div className="flex gap-2">
            <Button type="submit" size="sm" variant="primary" disabled={busy || !code.trim()}>
              {t("agentp.ext.signIn.finish")}
            </Button>
            <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={cancel}>
              {t("agentp.ext.signIn.cancel")}
            </Button>
          </div>
        </form>
      ) : (
        <>
          <p className="text-sm">{t("agentp.ext.signIn.intro", { name: c.name, vendor })}</p>
          {c.signInFailed ? (
            <p role="alert" className="text-sm text-danger">
              {t("agentp.ext.signIn.deviceFailed")}
            </p>
          ) : null}
          <Button size="sm" variant="primary" className="w-fit" disabled={busy} onClick={start}>
            {t("agentp.ext.signIn.start")}
          </Button>
        </>
      )}
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
      {c.signInCommand ? <TerminalSignIn command={c.signInCommand} /> : null}
    </div>
  )
}

function ExternalCard({
  connection: c,
  agent,
  note,
  busy,
  onAct,
  onChanged,
  onEdit,
  onRemove,
  usage,
}: {
  connection: ModelConnection
  agent: ExternalAgent | undefined
  note: string | undefined
  busy: boolean
  onAct: (p: Promise<unknown>) => void
  onChanged: () => void
  onEdit: () => void
  onRemove: () => void
  usage: BackendUsage | undefined
}) {
  const now = useNow(60_000)
  const name = c.name
  const limited = c.limitUntil && c.limitUntil * 1000 > now ? c.limitUntil : undefined
  const text =
    c.state === "installing"
      ? t("agentp.ext.installing", { name })
      : c.state === "error"
        ? t("agentp.ext.failed", { name })
        : limited
          ? t("agentp.ext.limited", { time: when(limited, now) })
          : note
  return (
    <BackendCard
      {...kitProps.backendCard}
      name={name}
      via={agent ? t("agentp.ext.via", { vendor: agent.vendor }) : undefined}
      status={connStatus(c)}
      icon={<Bot />}
      isDefault={c.default}
      model={agent?.pickModel ? c.model || t("agentp.ext.autoModel") : undefined}
      usage={usage}
      note={text}
      actions={
        <>
          {c.state === "ready" ? (
            <Button size="sm" disabled={busy} onClick={() => onAct(agentConnectionTest({ id: c.id }))}>
              {t("agent.backend.test")}
            </Button>
          ) : null}
          {c.state === "error" || c.state === "off" ? (
            <Button size="sm" disabled={busy} onClick={() => onAct(agentConnectionReinstall({ id: c.id }))}>
              {t("agentp.ext.reinstall")}
            </Button>
          ) : null}
          {agent?.pickModel ? (
            <Button size="sm" variant="ghost" disabled={busy} onClick={onEdit}>
              {t("agentp.ext.model")}
            </Button>
          ) : null}
          {c.default ? null : (
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={() => onAct(agentConnectionDefault({ id: c.id }))}
            >
              {t("agent.backend.makeDefault")}
            </Button>
          )}
          <span className="flex-1" />
          <Button size="sm" variant="danger-ghost" disabled={busy} onClick={onRemove}>
            {t("agentp.ext.remove")}
          </Button>
        </>
      }
    >
      <Tag size="sm" className="w-fit">
        {t("agentp.ext.experimental")}
      </Tag>
      {agent ? (
        <div className="grid min-w-0 gap-1 text-sm text-muted-foreground">
          <p>{t("agentp.ext.version", { version: agent.version })}</p>
          <details className="min-w-0">
            <summary className="w-fit cursor-pointer">{t("agentp.group.may")}</summary>
            <div className="grid gap-1 pt-1.5">
              <ExternalFacts agent={agent} />
            </div>
          </details>
        </div>
      ) : null}
      {c.state === "sign-in" ? (
        <SignInSteps connection={c} vendor={agent?.vendor ?? c.name} onDone={onChanged} />
      ) : null}
    </BackendCard>
  )
}

export function Connections({
  list,
  status,
  onChanged,
}: {
  list: Query<ModelConnection[]>
  status: AgentStatus | undefined
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [adding, setAdding] = useState(false)
  const agents = useQuery("agent-externals", () => agentExternals())
  const [setup, setSetup] = useState<{ agent: ExternalAgent; connection?: ModelConnection }>()
  const [removing, setRemoving] = useState<ModelConnection>()
  const changed = () => {
    agents.reload()
    onChanged()
  }
  const [busy, setBusy] = useState<string>()
  const [error, setError] = useState<string>()
  const act = (id: string, p: Promise<unknown>) => {
    setBusy(id)
    setError(undefined)
    p.catch((err: unknown) => setError(errText(err))).finally(() => {
      setBusy(undefined)
      changed()
    })
  }
  const budget = status?.dailyBudget ?? 0
  const note = (c: ModelConnection) => {
    if (!c.testedAt) return undefined
    const time = when(c.testedAt, now)
    return c.testOk
      ? t("agentp.conn.testOk", { time })
      : t("agentp.conn.testFailed", { time, error: c.testError ?? "" })
  }
  const usageOf = (c: ModelConnection) =>
    c.default && budget > 0
      ? {
          value: status?.tokensToday ?? 0,
          max: budget,
          label: t("agentp.tokensToday"),
          valueText: `${(status?.tokensToday ?? 0).toLocaleString()} / ${budget.toLocaleString()}`,
        }
      : undefined
  const all = list.data ?? []
  return (
    <>
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
      <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(100%,16.25rem),1fr))] gap-2.5">
        {all
          .filter((c) => c.kind === "external")
          .map((c) => {
            const agent = agents.data?.find((a) => a.id === c.provider)
            return (
              <ExternalCard
                key={c.id}
                connection={c}
                agent={agent}
                note={note(c)}
                usage={usageOf(c)}
                busy={busy === c.id}
                onAct={(p) => act(c.id, p)}
                onChanged={changed}
                onEdit={() => agent && setSetup({ agent, connection: c })}
                onRemove={() => setRemoving(c)}
              />
            )
          })}
        {all
          .filter((c) => c.kind !== "external")
          .map((c) => (
            <BackendCard
              {...kitProps.backendCard}
              key={c.id}
              name={c.name}
              via={viaOf(c)}
              status={connStatus(c)}
              icon={<Bot />}
              isDefault={c.default}
              model={c.model}
              usage={usageOf(c)}
              note={note(c)}
              actions={
                <>
                  <Button
                    size="sm"
                    disabled={busy === c.id}
                    onClick={() => act(c.id, agentConnectionTest({ id: c.id }))}
                  >
                    {t("agent.backend.test")}
                  </Button>
                  {c.default ? null : (
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={busy === c.id}
                      onClick={() => act(c.id, agentConnectionDefault({ id: c.id }))}
                    >
                      {t("agent.backend.makeDefault")}
                    </Button>
                  )}
                  <span className="flex-1" />
                  <InlineConfirm
                    {...kitProps.inlineConfirm}
                    label={t("agent.backend.disconnect")}
                    question={t("agentp.conn.disconnectQuestion", { name: c.name })}
                    confirmLabel={t("agent.backend.disconnect")}
                    disabled={busy === c.id}
                    onConfirm={() => act(c.id, agentConnectionDelete({ id: c.id }))}
                  />
                </>
              }
            >
              {c.local ? (
                <Tag size="sm" className="w-fit">
                  {t("agentp.conn.local")}
                </Tag>
              ) : null}
            </BackendCard>
          ))}
        <BackendCard
          {...kitProps.backendCard}
          name={t("agentp.conn.add")}
          via={t("agentp.conn.addVia")}
          status="off"
          icon={<Bot />}
          note={t("agentp.conn.addNote")}
          actions={
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus aria-hidden />
              {t("agent.backend.setUp")}
            </Button>
          }
        />
        {agentsToAdd(agents.data).map((a) => (
          <BackendCard
            {...kitProps.backendCard}
            key={a.id}
            name={a.name}
            via={t("agentp.ext.via", { vendor: a.vendor })}
            status="off"
            icon={<Bot />}
            note={t("agentp.ext.cardNote", { name: a.name, vendor: a.vendor })}
            actions={
              <Button size="sm" onClick={() => setSetup({ agent: a })}>
                <Plus aria-hidden />
                {t("agentp.ext.add")}
              </Button>
            }
          >
            <Tag size="sm" className="w-fit">
              {t("agentp.ext.experimental")}
            </Tag>
          </BackendCard>
        ))}
      </div>
      {setup ? (
        <ExternalDialog
          agent={setup.agent}
          connection={setup.connection}
          onClose={() => setSetup(undefined)}
          onDone={() => {
            setSetup(undefined)
            changed()
          }}
        />
      ) : null}
      {removing ? (
        <RemoveDialog
          connection={removing}
          onClose={() => setRemoving(undefined)}
          onRemove={(dropSignIn) => {
            setRemoving(undefined)
            act(removing.id, agentConnectionDelete({ id: removing.id, dropSignIn }))
          }}
        />
      ) : null}
      {adding ? (
        <ConnectDialog
          onClose={() => setAdding(false)}
          onDone={() => {
            setAdding(false)
            changed()
          }}
        />
      ) : null}
    </>
  )
}
