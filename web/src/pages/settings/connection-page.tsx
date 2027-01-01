import { Input, StatusLabel, Switch, type Status } from "@popcan/ui"
import { useId, useMemo, useState } from "react"
import {
  agentConnectionDefault,
  agentConnectionDelete,
  agentConnectionReinstall,
  agentConnectionTest,
  agentConnectionUpdate,
  type AgentStatus,
  type ExternalAgent,
  type ModelConnection,
} from "../../api/api.gen"
import { locale, t, tIf, type MessageKey } from "../../i18n"
import { attempt } from "../../lib/act"
import { Counted } from "../../lib/counted"
import { navigate } from "../../lib/router"
import { connStatus, hostList, modelNameOk, providerKey } from "../agent-model"
import { AdvicePicks } from "../usage-advice"
import { SignInSteps } from "./connection-sign-in"
import { useHead } from "./head"
import { settingsPath } from "./map"
import { Act, Ask, Dlg, DlgActions, Group, Row } from "./quiet"
import { saidWhen } from "./said"

const LIST = settingsPath("agents/models")

export const connectionPath = (id: string) => `${LIST}/${encodeURIComponent(id)}`

export const toConnections = () => navigate(LIST)

type Look = readonly [Status, MessageKey]

const LOOKS: Readonly<Record<ReturnType<typeof connStatus>, Look>> = {
  connected: ["ok", "agentp.conn.state.ready"],
  signin: ["warn", "agentp.conn.state.signIn"],
  signing: ["busy", "agentp.conn.state.installing"],
  error: ["error", "agentp.conn.state.error"],
  off: ["off", "common.state.off"],
}

const planUsedUp = (c: ModelConnection, now: number): number | undefined =>
  c.limitUntil && c.limitUntil * 1000 > now ? c.limitUntil : undefined

const LIMITED: Look = ["warn", "agentp.conn.state.limit"]

export const lookOf = (c: ModelConnection, now: number): Look => (planUsedUp(c, now) ? LIMITED : LOOKS[connStatus(c)])

const hostOf = (url: string) => (URL.canParse(url) ? new URL(url).host : url)

export function makerOf(c: ModelConnection): string {
  const key = providerKey(c.provider)
  return key ? t(key) : c.provider
}

function ModelRow({
  c,
  models,
  onSave,
}: {
  c: ModelConnection
  models: readonly string[]
  onSave: (model: string) => void
}) {
  const own = c.kind === "external"
  const list = useId()
  const [bad, setBad] = useState(false)
  return (
    <>
      <Row
        label={t("agentp.conn.model")}
        hint={
          bad ? (
            <span role="alert" className="text-danger">
              {t("agentp.conn.bad.model")}
            </span>
          ) : (
            t(own ? "agentp.ext.modelHint" : "agentp.conn.modelHint")
          )
        }
      >
        <Input
          key={c.model}
          aria-label={t("agentp.conn.model")}
          aria-invalid={bad || undefined}
          defaultValue={c.model}
          placeholder={own ? t("agentp.ext.autoModel") : undefined}
          list={list}
          maxLength={128}
          dir="ltr"
          autoComplete="off"
          spellCheck={false}
          className="w-52 max-w-full max-md:min-h-11 max-md:w-40"
          onBlur={(e) => {
            const next = e.currentTarget.value.trim()
            const ok = modelNameOk(next) && (own || next !== "")
            setBad(!ok)
            if (ok && next !== c.model) onSave(next)
          }}
        />
        <datalist id={list}>
          {models.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
      </Row>
      <AdvicePicks provider={c.provider} model={c.model} onPick={onSave} />
    </>
  )
}

function RemoveApp({
  c,
  onClose,
  onRemove,
}: {
  c: ModelConnection
  onClose: () => void
  onRemove: (drop: boolean) => void
}) {
  const [keep, setKeep] = useState(false)
  return (
    <Dlg
      onClose={onClose}
      title={t("agentp.conn.removeTitle", { name: c.name })}
      description={t("agentp.ext.removeDescription")}
      footer={<DlgActions onCancel={onClose} label={t("common.action.remove")} danger onDo={() => onRemove(!keep)} />}
    >
      <Row label={t("agentp.ext.keepSignIn")} hint={t("agentp.ext.keepSignInHint")}>
        <Switch
          aria-label={t("agentp.ext.keepSignIn")}
          checked={keep}
          onCheckedChange={setKeep}
          className="max-md:before:-inset-3.5"
        />
      </Row>
    </Dlg>
  )
}

/** One model key or one agent app: what it is for, whether it works, and the way to take it out. */
export function ConnectionPage({
  c,
  agent,
  status,
  now,
  onChanged,
}: {
  c: ModelConnection
  agent: ExternalAgent | undefined
  status: AgentStatus | undefined
  now: number
  onChanged: () => void
}) {
  const app = c.kind === "external"
  const vendor = agent?.vendor ?? c.name
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState(false)
  const maker = makerOf(c)
  const host = c.baseUrl && hostOf(c.baseUrl)
  const { name, local } = c
  const [dot, word] = lookOf(c, now)
  const description = app
    ? t("agentp.ext.about.page", { vendor })
    : local
      ? t("agentp.conn.aboutLocal", { address: host || maker })
      : t(host ? "agentp.conn.aboutAt" : "agentp.conn.about", { provider: maker, address: host ?? "" })
  useHead(
    useMemo(
      () => ({
        title: name,
        description,
        aside: (
          <span role="status">
            <StatusLabel status={dot}>{t(word)}</StatusLabel>
          </span>
        ),
        parent: { label: t("settings.map.models.label"), onBack: toConnections },
      }),
      [name, description, dot, word],
    ),
  )
  const run = (go: () => Promise<unknown>) => {
    setBusy(true)
    return attempt(go).then((ok) => {
      setBusy(false)
      onChanged()
      return ok
    })
  }
  const remove = (dropSignIn?: boolean) =>
    void run(() => agentConnectionDelete({ id: c.id, dropSignIn })).then((ok) => ok && toConnections())
  const usable = !app || c.state === "ready"
  const broken = app && (c.state === "error" || c.state === "off")
  const limit = planUsedUp(c, now)
  const about = agent && tIf(`agentp.ext.about.${agent.id}`)
  const budget = status?.dailyBudget ?? 0
  return (
    <>
      {app && c.state === "installing" && (
        <p role="status" className="text-sm">
          {t("agentp.ext.installing", { name, vendor })}
        </p>
      )}
      {broken && (
        <section className="grid min-w-0 justify-items-start gap-3">
          <h3 className="text-title font-medium">{t("agentp.ext.failedTitle")}</h3>
          <p className="max-w-[68ch] text-sm text-muted-foreground">{t("agentp.ext.failed")}</p>
          <Act variant="neutral" loading={busy} onClick={() => void run(() => agentConnectionReinstall({ id: c.id }))}>
            {t("agentp.ext.reinstall")}
          </Act>
        </section>
      )}
      {limit && (
        <section className="grid min-w-0 gap-1">
          <h3 className="text-title font-medium">{t("agentp.ext.limitedTitle")}</h3>
          <p className="max-w-[68ch] text-sm text-muted-foreground">
            {t("agentp.ext.limited", { time: saidWhen(limit, now), vendor })}
          </p>
        </section>
      )}
      {app && c.state === "sign-in" && (
        <section className="grid min-w-0 gap-3">
          <h3 className="text-title font-medium">{t("agentp.ext.signIn.start")}</h3>
          <SignInSteps connection={c} vendor={vendor} onDone={onChanged} />
        </section>
      )}
      {usable && (
        <Group title={t("agentp.conn.use")}>
          <Row
            label={t("agentp.conn.default.label")}
            hint={t("agentp.conn.default.hint")}
            value={c.default ? t("approvals.answer.yes") : undefined}
          >
            {!c.default && (
              <Act disabled={busy} onClick={() => void run(() => agentConnectionDefault({ id: c.id }))}>
                {t("agentp.conn.default.set")}
              </Act>
            )}
          </Row>
          {(!app || agent?.pickModel) && (
            <ModelRow
              c={c}
              models={agent?.models ?? []}
              onSave={(model) => void run(() => agentConnectionUpdate({ id: c.id }, { model }))}
            />
          )}
          <Row
            label={t("agentp.conn.test.label")}
            hint={
              <span role="status">
                {busy
                  ? t("agentp.conn.test.busy")
                  : !c.testedAt
                    ? t("agentp.conn.test.never")
                    : c.testOk
                      ? t("agentp.conn.testOk", { time: saidWhen(c.testedAt, now) })
                      : t("agentp.conn.testFailed", { time: saidWhen(c.testedAt, now), error: c.testError ?? "" })}
              </span>
            }
          >
            <Act disabled={busy} onClick={() => void run(() => agentConnectionTest({ id: c.id }))}>
              {t("agent.backend.test")}
            </Act>
          </Row>
          {c.default && status && (
            <Row
              label={t("agentp.tokensToday")}
              hint={
                <Counted
                  of={(n) =>
                    budget > 0
                      ? t("agentp.conn.usedOf", { used: n(status.tokensToday), budget: n(budget) })
                      : t("agentp.conn.used", { used: n(status.tokensToday) })
                  }
                />
              }
            />
          )}
        </Group>
      )}
      {app && agent && (
        <Group title={t("agentp.ext.aboutTitle")}>
          {about && <Row label={t("agentp.group.may")} hint={about} />}
          <Row
            label={t("agentp.ext.reachLabel")}
            hint={
              agent.hosts.length > 0
                ? t("agentp.ext.reach", { hosts: hostList(agent.hosts, locale) })
                : t("agentp.ext.reachAny")
            }
          />
          <Row label={t("agentp.ext.version", { version: agent.version })} hint={t("agentp.ext.versionHint")} />
          <Row
            label={
              <a
                href={agent.termsUrl}
                target="_blank"
                rel="noreferrer noopener"
                className="underline underline-offset-2"
              >
                {t("agentp.ext.terms", { vendor })}
              </a>
            }
            hint={t("agentp.ext.experimental")}
          />
        </Group>
      )}
      <Act
        variant="danger-ghost"
        className="justify-self-start text-danger"
        disabled={busy}
        onClick={() => setRemoving(true)}
      >
        {t("settings.action.removeOf", { name })}
      </Act>
      {removing && app && (
        <RemoveApp
          c={c}
          onClose={() => setRemoving(false)}
          onRemove={(drop) => {
            setRemoving(false)
            remove(drop)
          }}
        />
      )}
      <Ask
        open={removing && !app}
        onClose={() => setRemoving(false)}
        title={t("agentp.conn.removeTitle", { name })}
        description={t("agentp.conn.removeHint")}
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={() => remove()}
      />
    </>
  )
}
