import { Button, Dialog, DialogContent, Field, Input, SettingsGroup, SettingsRow, SettingsSelect } from "@popcan/ui"
import { useState } from "react"
import {
  aliasesConnect,
  aliasesDisconnect,
  aliasesDomain,
  aliasesDomains,
  aliasesGet,
  type AliasDomain,
  type AliasStatus,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, ErrorLine } from "../lib/act"
import { useQuery } from "../lib/use-query"
import { needsReauth } from "../shell/reauth"

const NAMES = { simplelogin: "SimpleLogin", addy: "addy.io" } as const
type Service = keyof typeof NAMES

const ERRORS = ["domain", "key", "limit", "refused", "unreachable"] as const
const AUTO = "auto"

export function aliasError(e: unknown): string {
  const body = e instanceof ApiError ? e.body : undefined
  const code = typeof body === "object" && body !== null && "code" in body ? body.code : undefined
  return t(`mailp.aliases.error.${ERRORS.find((x) => x === code) ?? "other"}`)
}

export function AliasRows({
  st,
  domains,
  problem,
  onConnect,
  onDisconnect,
  onDomain,
}: {
  st: AliasStatus
  domains: readonly AliasDomain[] | undefined
  problem: string | undefined
  onConnect: () => void
  onDisconnect: () => void
  onDomain: (domain: string) => void
}) {
  if (st.service === "none")
    return (
      <SettingsRow label={t("mailp.aliases.none.label")} description={t("mailp.aliases.none.description")}>
        <Button size="sm" onClick={onConnect}>
          {t("mailp.aliases.connect.action")}
        </Button>
      </SettingsRow>
    )
  const names = new Set([...(domains ?? []).map((d) => d.name), ...(st.domain ? [st.domain] : [])])
  return (
    <>
      <SettingsRow label={NAMES[st.service]} description={t("mailp.aliases.on.description")}>
        <Button size="sm" onClick={onDisconnect}>
          {t("mailp.aliases.disconnect.action")}
        </Button>
      </SettingsRow>
      <SettingsRow label={t("mailp.aliases.domain.label")} description={t("mailp.aliases.domain.description")}>
        <SettingsSelect
          label={t("mailp.aliases.domain.label")}
          value={st.domain || AUTO}
          options={[
            { value: AUTO, label: t("mailp.aliases.domain.auto") },
            ...[...names].map((name) => ({
              value: name,
              label: domains?.some((d) => d.name === name && !d.own)
                ? t("mailp.aliases.domain.shared", { domain: name })
                : name,
            })),
          ]}
          onValueChange={(v) => onDomain(v === AUTO ? "" : v)}
        />
      </SettingsRow>
      {problem && (
        <div className="px-3 py-2">
          <ErrorLine text={problem} />
        </div>
      )}
    </>
  )
}

function Connect({ close, done }: { close: () => void; done: () => void }) {
  const [service, setService] = useState<Service>("simplelogin")
  const [key, setKey] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string>()
  const connect = () =>
    void attempt(async () => {
      setBusy(true)
      setProblem(undefined)
      try {
        await aliasesConnect({ service, key: key.trim() })
        done()
      } catch (e) {
        if (needsReauth(e)) throw e
        setProblem(aliasError(e))
      } finally {
        setBusy(false)
      }
    })
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("mailp.aliases.connect.title")}
      description={t("mailp.aliases.connect.description")}
      footer={
        <>
          <Button onClick={close}>{t("common.action.cancel")}</Button>
          <Button variant="primary" disabled={busy || !key.trim()} onClick={connect}>
            {t("mailp.aliases.connect.action")}
          </Button>
        </>
      }
    >
      <Field label={t("mailp.aliases.connect.service")}>
        <SettingsSelect
          label={t("mailp.aliases.connect.service")}
          value={service}
          options={Object.entries(NAMES).map(([value, label]) => ({ value, label }))}
          onValueChange={(v) => setService(v === "addy" ? "addy" : "simplelogin")}
        />
      </Field>
      <Field label={t("mailp.aliases.connect.key.label")} description={t("mailp.aliases.connect.key.description")}>
        <Input
          type="password"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          translate="no"
          dir="ltr"
          maxLength={512}
          value={key}
          onChange={(e) => setKey(e.currentTarget.value)}
        />
      </Field>
      <ErrorLine text={problem} />
    </DialogContent>
  )
}

export function AliasService() {
  const q = useQuery("aliases", () => aliasesGet())
  const [open, setOpen] = useState(false)
  const [problem, setProblem] = useState<string>()
  const st = q.data
  const service = st?.service ?? "none"
  const domains = useQuery(`aliases:domains:${service}`, () =>
    service === "none" ? Promise.resolve([]) : aliasesDomains(),
  )
  if (!st) return null
  const reload = () => {
    q.reload()
    domains.reload()
  }
  const run = (p: Promise<unknown>) => {
    setProblem(undefined)
    p.then(reload).catch((e: unknown) => setProblem(aliasError(e)))
  }
  return (
    <SettingsGroup title={t("mailp.aliases.title")}>
      <AliasRows
        st={st}
        domains={domains.data}
        problem={problem ?? (domains.error ? aliasError(domains.error) : undefined)}
        onConnect={() => setOpen(true)}
        onDisconnect={() => {
          if (service === "none") return
          if (window.confirm(t("mailp.aliases.disconnect.confirm", { service: NAMES[service] })))
            run(aliasesDisconnect())
        }}
        onDomain={(domain) => run(aliasesDomain({ domain }))}
      />
      <Dialog open={open} onOpenChange={setOpen}>
        {open ? (
          <Connect
            close={() => setOpen(false)}
            done={() => {
              setOpen(false)
              reload()
            }}
          />
        ) : null}
      </Dialog>
    </SettingsGroup>
  )
}
