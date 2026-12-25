import {
  AlertDialog,
  AlertDialogContent,
  Button,
  cn,
  Dialog,
  DialogContent,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
} from "@popcan/ui"
import { useState } from "react"
import {
  aliasesConnect,
  aliasesDisconnect,
  aliasesDomain,
  aliasesDomains,
  aliasesGet,
  type AliasDomain,
  type AliasStatus,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import { ALIAS_NAMES, aliasProblem, type AliasProblem, type AliasServiceId } from "./mail-model"
import { field, Leave, Row, Rows, Section, soft, tallButton, tallButtons, Trouble } from "./parts"

const AUTO = "auto"

const PROBLEMS: Record<Exclude<AliasProblem, "domain">, { title: MessageKey; text: MessageKey }> = {
  key: { title: "mailp.aliases.key.title", text: "mailp.aliases.key.text" },
  refused: { title: "mailp.aliases.refused.title", text: "mailp.aliases.refused.text" },
  limit: { title: "mailp.aliases.limit.title", text: "mailp.aliases.limit.text" },
  unreachable: { title: "mailp.aliases.away.title", text: "mailp.aliases.away.text" },
  service: { title: "mailp.aliases.service.title", text: "mailp.aliases.service.text" },
}

const KEY_ERRORS: Record<AliasProblem | "missing", MessageKey> = {
  key: "mailp.aliases.connect.refused",
  refused: "mailp.aliases.connect.refused",
  missing: "mailp.aliases.connect.missing",
  unreachable: "mailp.aliases.connect.away",
  limit: "mailp.aliases.connect.limit",
  domain: "mailp.aliases.connect.other",
  service: "mailp.aliases.connect.other",
}

function Connect({ start, onClose, onDone }: { start: AliasServiceId; onClose: () => void; onDone: () => void }) {
  const [service, setService] = useState<AliasServiceId>(start)
  const [key, setKey] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<AliasProblem | "missing">()
  const name = ALIAS_NAMES[service]
  const connect = () => {
    if (!key.trim()) return setProblem("missing")
    void attempt(async () => {
      setBusy(true)
      setProblem(undefined)
      try {
        await aliasesConnect({ service, key: key.trim() })
        onDone()
      } catch (e) {
        if (needsReauth(e)) throw e
        setProblem(aliasProblem(e))
      } finally {
        setBusy(false)
      }
    })
  }
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("mailp.aliases.connect.title")}
      description={t("mailp.aliases.connect.description")}
      footer={
        <>
          <Button className={tallButton} onClick={onClose}>
            {t("common.action.cancel")}
          </Button>
          <Button variant="neutral" className={tallButton} loading={busy} onClick={connect}>
            {t("mailp.dialog.go")}
          </Button>
        </>
      }
    >
      <div className="grid gap-5 pt-3 pb-2">
        <RadioGroup
          aria-label={t("mailp.aliases.connect.service")}
          value={service}
          onValueChange={(next) => {
            setService(next === "addy" ? "addy" : "simplelogin")
            setProblem(undefined)
          }}
          className="grid-cols-2 max-md:*:min-h-11 max-md:*:items-center"
        >
          <RadioGroupItem value="simplelogin" label={ALIAS_NAMES.simplelogin} />
          <RadioGroupItem value="addy" label={ALIAS_NAMES.addy} />
        </RadioGroup>
        <Field
          label={t("mailp.aliases.connect.key.label", { name })}
          description={t("mailp.aliases.connect.key.description")}
          error={problem && t(KEY_ERRORS[problem], { name })}
        >
          <Input
            className={field}
            type="password"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            translate="no"
            dir="ltr"
            maxLength={512}
            value={key}
            onChange={(e) => {
              setKey(e.target.value)
              setProblem(undefined)
            }}
          />
        </Field>
        <p className="text-pretty text-muted-foreground">{t("mailp.aliases.connect.learns", { name })}</p>
      </div>
    </DialogContent>
  )
}

function Connected({
  st,
  domains,
  problem,
  onRetry,
  onKey,
  onLeave,
  onDomain,
}: {
  st: AliasStatus & { service: AliasServiceId }
  domains: readonly AliasDomain[] | undefined
  problem: AliasProblem | undefined
  onRetry: () => void
  onKey: () => void
  onLeave: () => void
  onDomain: (domain: string) => void
}) {
  const name = ALIAS_NAMES[st.service]
  const lost = problem === "domain"
  const wrong = problem && problem !== "domain" ? PROBLEMS[problem] : undefined
  const names = [...new Set([...(domains ?? []).map((d) => d.name), ...(st.domain ? [st.domain] : [])])]
  const shared = (domain: string) => domains?.some((d) => d.name === domain && !d.own) ?? false
  const gone = (domain: string) => lost && !domains?.some((d) => d.name === domain)
  return (
    <>
      <Row
        title={name}
        detail={wrong ? undefined : t("mailp.aliases.on")}
        note={wrong && <Trouble title={t(wrong.title, { name })}>{t(wrong.text, { name })}</Trouble>}
      >
        {problem === "key" ? (
          <Button variant="ghost" className={soft} onClick={onKey}>
            {t("mailp.aliases.newKey")}
          </Button>
        ) : (
          wrong && (
            <Button variant="ghost" className={soft} onClick={onRetry}>
              {t("common.action.retry")}
            </Button>
          )
        )}
        <Leave onClick={onLeave}>{t("mailp.aliases.disconnect.action")}</Leave>
      </Row>
      {problem !== "key" && (
        <Row
          title={t("mailp.aliases.domain.label")}
          detail={lost ? undefined : t("mailp.aliases.domain.description", { name })}
          note={lost && <Trouble title={t("mailp.aliases.domain.lost")}>{t("mailp.aliases.domain.choose")}</Trouble>}
        >
          <SettingsSelect
            label={t("mailp.aliases.domain.label")}
            className={cn(
              "max-w-64 max-md:min-h-11",
              lost
                ? "border-danger"
                : "-me-2 border-transparent bg-transparent text-muted-foreground shadow-none inset-ring-0 hover:bg-hover hover:text-foreground max-md:-ms-2.75",
            )}
            value={st.domain || AUTO}
            invalid={lost}
            onValueChange={(next) => onDomain(next === AUTO ? "" : next)}
            options={[
              { value: AUTO, label: t("mailp.aliases.domain.auto", { name }) },
              ...names.map((domain) => ({
                value: domain,
                label: shared(domain) ? t("mailp.aliases.domain.shared", { domain }) : domain,
                disabled: gone(domain),
              })),
            ]}
          />
        </Row>
      )}
    </>
  )
}

export function Aliases() {
  const q = useQuery("aliases", () => aliasesGet())
  const [dialog, setDialog] = useState<"connect" | "leave">()
  const [failed, setFailed] = useState<AliasProblem>()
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
    setFailed(undefined)
    p.catch((e: unknown) => setFailed(aliasProblem(e))).finally(reload)
  }
  const problem = failed ?? (domains.error ? aliasProblem(domains.error) : st.problem)
  const name = service === "none" ? "" : ALIAS_NAMES[service]
  return (
    <Section title={t("mailp.aliases.title")} lead={t("mailp.aliases.lead")}>
      <Rows label={t("mailp.aliases.title")}>
        {st.service === "none" ? (
          <Row title={t("mailp.aliases.none.label")} detail={t("mailp.aliases.none.description")}>
            <Button variant="ghost" className={soft} onClick={() => setDialog("connect")}>
              {t("mailp.aliases.none.connect")}
            </Button>
          </Row>
        ) : (
          <Connected
            st={{ ...st, service: st.service }}
            domains={domains.data}
            problem={problem}
            onRetry={() => run(aliasesDomains())}
            onKey={() => setDialog("connect")}
            onLeave={() => setDialog("leave")}
            onDomain={(domain) => run(aliasesDomain({ domain }))}
          />
        )}
      </Rows>
      <Dialog open={dialog === "connect"} onOpenChange={(open) => !open && setDialog(undefined)}>
        {dialog === "connect" && (
          <Connect
            start={service === "none" ? "simplelogin" : service}
            onClose={() => setDialog(undefined)}
            onDone={() => {
              setDialog(undefined)
              setFailed(undefined)
              reload()
            }}
          />
        )}
      </Dialog>
      <AlertDialog open={dialog === "leave"} onOpenChange={(open) => !open && setDialog(undefined)}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={tallButtons}
          title={t("mailp.aliases.disconnect.title", { name })}
          description={t("mailp.aliases.disconnect.text", { name })}
          confirmLabel={t("mailp.aliases.disconnect.action")}
          onConfirm={() => run(aliasesDisconnect())}
        />
      </AlertDialog>
    </Section>
  )
}
