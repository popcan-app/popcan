import { Button, Field, Input } from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import { agentConnectionCreate, agentExternalAdd, mcpServerAdd, type ExternalAgent } from "../../api/api.gen"
import { locale, t, tIf } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import {
  agentsToAdd,
  draftProblem,
  emptyDraft,
  hostList,
  modelNameOk,
  PROVIDERS,
  withProvider,
  type ConnectionDraft,
  type Provider,
} from "../agent-model"
import { AdvicePicks } from "../usage-advice"
import {
  draftOk,
  EMPTY_DRAFT,
  SERVER_AUTHS,
  serverNameOk,
  serverUrlOk,
  type ServerAuth,
  type ServerDraft,
  type ServerReach,
} from "./agent-mcp-servers-model"
import { ChooseField, Dlg, DlgActions, Flip, OpenRow, Quiet } from "./quiet"
import { inWords, reachOptions } from "./tool-server"

type Kind = "model" | "app" | "tools"

interface Step {
  onClose: () => void
  onBack: () => void
  /** Opens the page of what was added. */
  onAdded: (id: string) => void
}

const Back = ({ onBack }: { onBack: () => void }) => (
  <Button className="me-auto" variant="ghost" onClick={onBack}>
    {t("common.action.back")}
  </Button>
)

const List = ({ children }: { children: ReactNode }) => (
  <div className="grid min-w-0 divide-y divide-border">{children}</div>
)

function ModelKey({ onClose, onBack, onAdded }: Step) {
  const form = useId()
  const [draft, setDraft] = useState<ConnectionDraft>(emptyDraft)
  const [touched, setTouched] = useState(false)
  const { busy, error, act } = useAct(() => undefined)
  const own = draft.provider === "compatible"
  const problem = draftProblem(draft)
  const bad = (field: typeof problem) =>
    touched && field && problem === field ? t(`agentp.conn.bad.${field}`) : undefined
  const set = (key: keyof ConnectionDraft) => (e: { target: { value: string } }) =>
    setDraft({ ...draft, [key]: e.target.value })
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.conn.new")}
      footer={
        <DlgActions
          start={<Back onBack={onBack} />}
          onCancel={onClose}
          form={form}
          label={t("agentp.conn.connect")}
          busy={busy !== undefined}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          setTouched(true)
          if (problem) return
          act("add", () =>
            agentConnectionCreate({
              provider: draft.provider,
              name: draft.name.trim(),
              model: draft.model.trim(),
              apiKey: draft.apiKey.trim(),
              baseUrl: draft.baseUrl.trim(),
            }).then((c) => onAdded(c.id)),
          )
        }}
      >
        <Field label={t("agentp.conn.provider")}>
          <ChooseField
            label={t("agentp.conn.provider")}
            value={draft.provider}
            onValueChange={(v) => setDraft(withProvider(draft, v as Provider))}
            options={PROVIDERS.map((p) => ({ value: p, label: t(`agentp.provider.${p}`) }))}
          />
        </Field>
        <Field label={t("agentp.conn.name")} error={bad("name")}>
          <Input value={draft.name} onChange={set("name")} maxLength={60} dir="auto" />
        </Field>
        <Field label={t("agentp.conn.model")} description={t("agentp.conn.modelHint")} error={bad("model")}>
          <Input dir="ltr" value={draft.model} onChange={set("model")} maxLength={128} autoComplete="off" />
        </Field>
        <AdvicePicks
          provider={draft.provider}
          model={draft.model}
          onPick={(model) => setDraft((d) => ({ ...d, model }))}
        />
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
          <Input dir="ltr" value={draft.baseUrl} onChange={set("baseUrl")} maxLength={512} autoComplete="off" />
        </Field>
      </form>
      <ErrorLine text={error} />
    </Dlg>
  )
}

function AgentApp({ agent, onClose, onBack, onAdded }: Step & { agent: ExternalAgent }) {
  const form = useId()
  const list = useId()
  const [model, setModel] = useState("")
  const { busy, error, act } = useAct(() => undefined)
  const { name, vendor, version } = agent
  const about = tIf(`agentp.ext.about.${agent.id}`)
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.ext.addTitle", { name })}
      description={t("agentp.ext.addDescription", { name, vendor, version })}
      footer={
        <DlgActions
          start={<Back onBack={onBack} />}
          onCancel={onClose}
          form={form}
          label={t("agentp.ext.add")}
          busy={busy !== undefined}
          disabled={!modelNameOk(model)}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-3 text-sm text-muted-foreground"
        onSubmit={(e) => {
          e.preventDefault()
          if (!modelNameOk(model)) return
          act("add", () => agentExternalAdd({ id: agent.id }, { model: model.trim() }).then((c) => onAdded(c.id)))
        }}
      >
        <p>{t("agentp.ext.planNote", { vendor })}</p>
        <p>{t("agentp.ext.ownerOnly")}</p>
        {about && <p>{about}</p>}
        {agent.hosts.length > 0 && <p>{t("agentp.ext.reachNote", { hosts: hostList(agent.hosts, locale) })}</p>}
        <p>
          <a
            href={agent.termsUrl}
            target="_blank"
            rel="noreferrer noopener"
            className="text-foreground underline underline-offset-2"
          >
            {t("agentp.ext.terms", { vendor })}
          </a>
        </p>
        {agent.pickModel && (
          <Field
            label={t("agentp.ext.model")}
            description={t("agentp.ext.modelHint")}
            error={modelNameOk(model) ? undefined : t("agentp.conn.bad.model")}
            className="text-foreground"
          >
            <Input
              value={model}
              dir="ltr"
              list={list}
              maxLength={128}
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setModel(e.target.value)}
            />
          </Field>
        )}
        {agent.pickModel && <AdvicePicks provider={agent.id} model={model} onPick={setModel} />}
        <datalist id={list}>
          {agent.models.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
      </form>
      <ErrorLine text={error} />
    </Dlg>
  )
}

function ToolServerForm({ onClose, onBack, onAdded }: Step) {
  const form = useId()
  const [d, setD] = useState<ServerDraft>(EMPTY_DRAFT)
  const { busy, error, act } = useAct(() => undefined)
  const set = (p: Partial<ServerDraft>) => setD({ ...d, ...p })
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.mcpServers.add")}
      description={t("agentp.mcpServers.intro")}
      footer={
        <DlgActions
          start={<Back onBack={onBack} />}
          onCancel={onClose}
          form={form}
          label={t("common.action.add")}
          busy={busy !== undefined}
          disabled={!draftOk(d)}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!draftOk(d)) return
          act("add", () =>
            inWords(() =>
              mcpServerAdd({
                name: d.name,
                url: d.url.trim(),
                auth: d.auth,
                token: d.auth === "bearer" ? d.token : undefined,
                private: d.private,
                reach: d.reach,
              }),
            ).then((s) => onAdded(s.id)),
          )
        }}
      >
        <Field
          label={t("agentp.mcpServers.name")}
          description={t("agentp.mcpServers.nameHint")}
          error={d.name && !serverNameOk(d.name) ? t("agentp.mcpServers.nameBad") : undefined}
        >
          <Input
            dir="ltr"
            value={d.name}
            maxLength={12}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => set({ name: e.target.value })}
          />
        </Field>
        <Field
          label={t("agentp.mcpServers.url")}
          error={d.url && !serverUrlOk(d.url, d.private) ? t("agentp.mcpServers.urlHint") : undefined}
        >
          <Input
            type="url"
            dir="ltr"
            value={d.url}
            maxLength={512}
            autoComplete="off"
            spellCheck={false}
            placeholder="https://"
            onChange={(e) => set({ url: e.target.value })}
          />
        </Field>
        <Flip
          label={t("agentp.mcpServers.private")}
          hint={t("agentp.mcpServers.privateHint")}
          checked={d.private}
          onChange={(on) => set({ private: on })}
        />
        <Field
          label={t("agentp.mcpServers.signIn")}
          description={d.auth === "oauth" ? t("agentp.mcpServers.oauth.addHint") : undefined}
        >
          <ChooseField
            label={t("agentp.mcpServers.signIn")}
            value={d.auth}
            options={SERVER_AUTHS.map((value) => ({ value, label: t(`agentp.mcpServers.auth.${value}`) }))}
            onValueChange={(v) => set({ auth: v as ServerAuth })}
          />
        </Field>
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
        <Field label={t("agentp.mcpServers.who")} description={t("agentp.mcpServers.whoHint")}>
          <ChooseField
            label={t("agentp.mcpServers.who")}
            value={d.reach}
            options={reachOptions()}
            onValueChange={(v) => set({ reach: v as ServerReach })}
          />
        </Field>
      </form>
      <ErrorLine text={error} />
    </Dlg>
  )
}

/** Connecting something new: first what it is, then what it needs. */
export function AddConnection({
  agents,
  onClose,
  onAdded,
}: {
  agents: readonly ExternalAgent[] | undefined
  onClose: () => void
  onAdded: (id: string) => void
}) {
  const [kind, setKind] = useState<Kind>()
  const [agent, setAgent] = useState<ExternalAgent>()
  const step = { onClose, onAdded, onBack: () => (agent ? setAgent(undefined) : setKind(undefined)) }
  if (agent) return <AgentApp agent={agent} {...step} />
  if (kind === "model") return <ModelKey {...step} />
  if (kind === "tools") return <ToolServerForm {...step} />
  const cancel = <Button onClick={onClose}>{t("common.action.cancel")}</Button>
  if (kind === "app") {
    const left = agentsToAdd(agents)
    return (
      <Dlg
        onClose={onClose}
        title={t("agentp.add.appTitle")}
        description={t("agentp.add.appHint")}
        footer={
          <>
            <Back onBack={step.onBack} />
            {cancel}
          </>
        }
      >
        {agents && left.length === 0 ? (
          <Quiet>{t("agentp.add.appNone")}</Quiet>
        ) : (
          <List>
            {left.map((a) => (
              <OpenRow
                key={a.id}
                label={a.name}
                hint={t("agentp.add.appBy", { vendor: a.vendor })}
                onOpen={() => setAgent(a)}
              />
            ))}
          </List>
        )}
      </Dlg>
    )
  }
  return (
    <Dlg onClose={onClose} title={t("agentp.add.title")} footer={cancel}>
      <List>
        {(["model", "app", "tools"] as const).map((k) => (
          <OpenRow
            key={k}
            label={t(`agentp.add.${k}.label`)}
            hint={t(`agentp.add.${k}.hint`)}
            onOpen={() => setKind(k)}
          />
        ))}
      </List>
    </Dlg>
  )
}
