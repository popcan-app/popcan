import { Field, Input, Progress, SettingsSelect } from "@popcan/ui"
import { CircleAlert } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { tunnelConnect, tunnelGet, tunnelZones, type TunnelOverview, type TunnelZone } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import type { BodyProps } from "../settings/body"
import { settingsPath } from "../settings/map"
import { hostOf } from "./address-model"
import { Act, Outside, PageHead, StatusLine, Step, Steps, Text, Unread } from "./bits"
import { errorOf, namesProblem, tidy, tunnelError, tunnelView, type TunnelError } from "./tunnel-model"
import { CloudflareWay } from "./way"

const POLL = 3_000
const RIGHTS = [
  ["Cloudflare Tunnel", "edit"],
  ["DNS", "edit"],
  ["Zone", "read"],
] as const

const leave = () => navigate(settingsPath("address"))
const input = "min-h-10 max-md:min-h-11"

function Problem({ code }: { code: TunnelError }) {
  return (
    <p role="alert" className="flex max-w-[62ch] items-start gap-2 text-base text-danger">
      <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0">{t(`settings.address.cf.error.${code}`)}</span>
    </p>
  )
}

function Buttons({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap gap-2">{children}</div>
}

function Pair({ title, text }: { title: string; text: string }) {
  return (
    <div className="grid content-start gap-1.5">
      <dt className="text-title font-medium">{title}</dt>
      <dd className="max-w-[62ch] text-base text-muted-foreground">{text}</dd>
    </div>
  )
}

function Warning({ onNext }: { onNext: () => void }) {
  return (
    <>
      <CloudflareWay links={["open", "open"]} reads />
      <dl className="grid gap-x-10 gap-y-6 md:grid-cols-2">
        <Pair title={t("settings.address.cf.need.title")} text={t("settings.address.cf.need.text")} />
        <Pair title={t("settings.address.cf.does.title")} text={t("settings.address.cf.does.text")} />
      </dl>
      <Buttons>
        <Act variant="neutral" onClick={onNext}>
          {t("settings.address.cf.understand")}
        </Act>
        <Act onClick={() => navigate(settingsPath("address/own"))}>{t("settings.address.cf.ownInstead")}</Act>
      </Buttons>
    </>
  )
}

function NoDomain({
  busy,
  problem,
  onLook,
  onOther,
}: {
  busy: boolean
  problem?: TunnelError
  onLook: () => void
  onOther: () => void
}) {
  return (
    <>
      <dl className="grid divide-y divide-border border-y border-border [&>div]:py-4">
        <Pair title={t("settings.address.cf.none.account")} text={t("settings.address.cf.none.accountText")} />
        <Pair title={t("settings.address.cf.none.token")} text={t("settings.address.cf.none.tokenText")} />
      </dl>
      {problem ? <Problem code={problem} /> : null}
      <Buttons>
        <Act variant="neutral" loading={busy} onClick={onLook}>
          {t("settings.address.cf.none.again")}
        </Act>
        <Act onClick={onOther}>{t("settings.address.cf.none.paste")}</Act>
      </Buttons>
    </>
  )
}

function Token({
  tokenUrl,
  token,
  problem,
  busy,
  onToken,
  onLook,
}: {
  tokenUrl: string
  token: string
  problem?: TunnelError
  busy: boolean
  onToken: (v: string) => void
  onLook: () => void
}) {
  const own = problem === "token" || problem === "rights"
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (token.trim()) onLook()
      }}
    >
      <Steps>
        <Step n={1} title={t("settings.address.cf.token.form")}>
          <Text>{t("settings.address.cf.token.formText")}</Text>
          <ul className="grid max-w-md divide-y divide-border border-y border-border text-base">
            {RIGHTS.map(([name, right]) => (
              <li key={name} className="flex min-h-10 items-center justify-between gap-4">
                <span translate="no">{name}</span>
                <span className="text-muted-foreground">{t(`settings.address.cf.token.${right}`)}</span>
              </li>
            ))}
          </ul>
          <Outside href={tokenUrl} variant="neutral">
            {t("settings.address.cf.token.open")}
          </Outside>
        </Step>
        <Step n={2} title={t("settings.address.cf.token.create")}>
          <Text>{t("settings.address.cf.token.createText")}</Text>
        </Step>
        <Step n={3} title={t("settings.address.cf.token.paste")}>
          <Field
            label={t("settings.address.cf.token.label")}
            hideLabel
            description={t("settings.address.cf.token.hint")}
            error={own ? t(`settings.address.cf.error.${problem}`) : undefined}
            className="max-w-lg gap-y-2"
          >
            <Input
              type="password"
              autoComplete="off"
              dir="ltr"
              maxLength={512}
              className={input}
              placeholder={t("settings.address.cf.token.placeholder")}
              value={token}
              onChange={(e) => onToken(e.currentTarget.value)}
            />
          </Field>
          {problem && !own ? <Problem code={problem} /> : null}
          <div className="flex flex-wrap gap-2 pt-1">
            <Act type="submit" variant="neutral" disabled={!token.trim()} loading={busy}>
              {problem && !own ? t("common.action.retry") : t("settings.address.cf.token.next")}
            </Act>
            <Act onClick={leave}>{t("common.action.cancel")}</Act>
          </div>
        </Step>
      </Steps>
    </form>
  )
}

interface Refused {
  code: TunnelError
  field?: "panel" | "pages"
}

function Name({
  label,
  description,
  value,
  onChange,
  domain,
  error,
}: {
  label: string
  description?: string
  value: string
  onChange: (v: string) => void
  domain: string
  error?: string
}) {
  return (
    <Field
      label={<span className="text-sm font-medium text-foreground">{label}</span>}
      description={description}
      error={error}
      className="content-start gap-y-2"
    >
      <Input
        dir="ltr"
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        translate="no"
        maxLength={63}
        className={input}
        value={value}
        end={<span className="max-w-40 truncate pe-1.5">.{domain}</span>}
        onChange={(e) => onChange(e.currentTarget.value)}
      />
    </Field>
  )
}

interface Names {
  zone: string
  panel: string
  pages: string
}

function NameForm({
  zones,
  names,
  refused,
  busy,
  before,
  onNames,
  onMake,
  onBack,
}: {
  zones: readonly TunnelZone[]
  names: Names
  refused?: Refused
  busy: boolean
  before: string
  onNames: (n: Names) => void
  onMake: () => void
  onBack: () => void
}) {
  const domain = zones.find((z) => z.id === names.zone)?.name ?? ""
  const wrong = namesProblem(tidy(names.panel), tidy(names.pages))
  const errorAt = (field: "panel" | "pages") => {
    if (wrong?.field === field)
      return t(wrong.same ? "settings.address.cf.names.same" : "settings.address.cf.error.names")
    return refused?.field === field ? t(`settings.address.cf.error.${refused.code}`) : undefined
  }
  return (
    <form
      className="grid min-w-0 gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        if (!wrong) onMake()
      }}
    >
      <div className="grid max-w-lg gap-6">
        <Field
          label={<span className="text-sm font-medium text-foreground">{t("settings.address.cf.names.domain")}</span>}
          className="gap-y-2"
        >
          <SettingsSelect
            label={t("settings.address.cf.names.domain")}
            value={names.zone}
            onValueChange={(zone) => onNames({ ...names, zone })}
            options={zones.map((z) => ({ value: z.id, label: z.name }))}
            className={`${input} w-full max-w-none`}
          />
        </Field>
        <Name
          label={t("settings.address.cf.names.panel")}
          value={names.panel}
          onChange={(panel) => onNames({ ...names, panel })}
          domain={domain}
          error={errorAt("panel")}
        />
        <Name
          label={t("settings.address.cf.names.pages")}
          description={t("settings.address.cf.names.pagesHint")}
          value={names.pages}
          onChange={(pages) => onNames({ ...names, pages })}
          domain={domain}
          error={errorAt("pages")}
        />
      </div>
      {refused && !refused.field ? <Problem code={refused.code} /> : null}
      {wrong || refused ? null : (
        <div className="grid gap-1.5 text-base text-muted-foreground [overflow-wrap:anywhere]">
          <p>{t("settings.address.cf.names.result", { address: `https://${tidy(names.panel)}.${domain}` })}</p>
          {before ? <p>{t("settings.address.cf.names.before", { host: hostOf(before) })}</p> : null}
        </div>
      )}
      <Buttons>
        <Act type="submit" variant="neutral" disabled={wrong !== undefined} loading={busy}>
          {refused ? t("common.action.retry") : t("settings.address.cf.names.make")}
        </Act>
        <Act onClick={onBack}>{t("common.action.back")}</Act>
      </Buttons>
    </form>
  )
}

function Making() {
  return (
    <>
      <CloudflareWay links={["busy", "busy"]} />
      <div role="status" className="grid gap-3">
        <Progress value={null} label={t("settings.address.cf.making.label")} />
        <Text className="text-sm">{t("settings.address.cf.making.what")}</Text>
      </div>
    </>
  )
}

function Done({ st }: { st: TunnelOverview }) {
  const on = st.state === "connected"
  return (
    <>
      <StatusLine status={on ? "ok" : "busy"}>
        {t(on ? "settings.address.cf.done.text" : "settings.address.cf.connecting")}
      </StatusLine>
      <Buttons>
        <Outside href={`https://${st.panel}`} variant="neutral">
          {t("settings.address.open", { what: st.panel ?? "" })}
        </Outside>
        <Act onClick={leave}>{t("settings.address.form.back")}</Act>
      </Buttons>
    </>
  )
}

type Stage = "warning" | "token" | "none" | "names" | "making" | "failed" | "done"

const AT_NAMES = new Set<TunnelError>(["busy", "names", "settings", "taken", "unreachable", "zone", "other"])

const stepOf = (n: number) => t("settings.address.cf.step", { step: String(n) })

function headOf(stage: Stage, st: TunnelOverview): { title: string; text?: string; step?: string } {
  switch (stage) {
    case "warning":
      return {
        title: t("settings.address.cf.warning.title"),
        text: t("settings.address.cf.warning.text"),
        step: stepOf(1),
      }
    case "token":
      return { title: t("settings.address.cf.token.title"), text: t("settings.address.cf.token.text"), step: stepOf(2) }
    case "none":
      return { title: t("settings.address.cf.none.title"), text: t("settings.address.cf.none.text"), step: stepOf(2) }
    case "names":
      return { title: t("settings.address.cf.names.title"), text: t("settings.address.cf.names.text"), step: stepOf(3) }
    case "making":
      return { title: t("settings.address.cf.making.title"), text: t("settings.address.cf.making.text") }
    case "failed":
      return {
        title: t("settings.address.cf.failed.title"),
        text: `${t(`settings.address.cf.error.${errorOf(st.failed?.code)}`)} ${t("settings.address.cf.failed.nothing")}`,
      }
    default:
      return { title: t("settings.address.cf.done.title") }
  }
}

function Flow({ s, st, now, reload }: { s: Settings; st: TunnelOverview; now: number; reload: () => void }) {
  const [step, setStep] = useState<"start" | "warning" | "token" | "none" | "names">("start")
  const [token, setToken] = useState("")
  const [zones, setZones] = useState<TunnelZone[]>([])
  const [names, setNames] = useState<Names>({ zone: "", panel: "popcan", pages: "popcan-pages" })
  const [problem, setProblem] = useState<TunnelError>()
  const [refused, setRefused] = useState<Refused>()
  const [busy, setBusy] = useState(false)
  const [making, setMaking] = useState(false)
  const view = tunnelView(st, now)
  if (view === "making" && !making) setMaking(true)

  const stands = view !== "off" && view !== "making" && !making
  useEffect(() => {
    if (stands) navigate(settingsPath("address"), true)
  }, [stands])
  if (stands) return null

  const work = (run: () => Promise<unknown>, failed: (e: Refused) => void) => {
    setBusy(true)
    setProblem(undefined)
    setRefused(undefined)
    void attempt(async () => {
      try {
        await run()
      } catch (e) {
        const known = needsReauth(e) ? undefined : tunnelError(e)
        if (!known) throw e
        failed(known)
      }
    }).then(() => setBusy(false))
  }

  const look = () =>
    work(
      async () => {
        const found = await tunnelZones({ token: token.trim() })
        setZones(found)
        const first = found[0]
        if (first && !found.some((z) => z.id === names.zone)) setNames({ ...names, zone: first.id })
        setStep(first ? "names" : "none")
      },
      (e) => {
        setProblem(e.code)
        if (e.code === "token" || e.code === "rights") setStep("token")
      },
    )

  const make = () =>
    work(
      async () => {
        const panel = tidy(names.panel)
        const pages = tidy(names.pages)
        await tunnelConnect({ token: token.trim(), zone: names.zone, panel, ...(pages ? { pages } : {}) })
        setToken("")
        setMaking(true)
        s.reload()
        reload()
      },
      (e) => {
        setMaking(false)
        if (e.code === "token" || e.code === "rights") {
          setProblem(e.code)
          setStep("token")
        } else if (AT_NAMES.has(e.code)) setRefused(e)
        else setStep("start")
        reload()
      },
    )

  const stage: Stage =
    view === "making"
      ? "making"
      : view !== "off"
        ? "done"
        : step === "start"
          ? st.failed?.doing === "connect"
            ? "failed"
            : "warning"
          : step
  const before = s.get("server.origin")
  return (
    <>
      <PageHead {...headOf(stage, st)} />
      {stage === "warning" ? <Warning onNext={() => setStep("token")} /> : null}
      {stage === "token" ? (
        <Token
          tokenUrl={st.tokenUrl}
          token={token}
          problem={problem}
          busy={busy}
          onToken={(v) => {
            setToken(v)
            setProblem(undefined)
          }}
          onLook={look}
        />
      ) : null}
      {stage === "none" ? (
        <NoDomain
          busy={busy}
          problem={problem}
          onLook={look}
          onOther={() => {
            setToken("")
            setProblem(undefined)
            setStep("token")
          }}
        />
      ) : null}
      {stage === "names" ? (
        <NameForm
          zones={zones}
          names={names}
          refused={refused}
          busy={busy}
          before={before}
          onNames={(n) => {
            setNames(n)
            setRefused(undefined)
          }}
          onMake={make}
          onBack={() => setStep("token")}
        />
      ) : null}
      {stage === "making" ? <Making /> : null}
      {stage === "failed" ? (
        <>
          <CloudflareWay links={["off", "broken"]} still={before !== ""} />
          <Buttons>
            <Act variant="neutral" onClick={() => (token && names.zone ? setStep("names") : setStep("token"))}>
              {t("common.action.retry")}
            </Act>
            <Act onClick={leave}>{t("settings.address.cf.failed.notNow")}</Act>
          </Buttons>
        </>
      ) : null}
      {stage === "done" ? <Done st={st} /> : null}
    </>
  )
}

export function CloudflareTunnel({ s, now }: BodyProps) {
  const q = useQuery("tunnel", () => tunnelGet(), POLL)
  return (
    <div className="grid min-w-0 gap-8">
      {q.data?.state === "unavailable" ? (
        <>
          <PageHead title={t("settings.map.cloudflare.label")} text={t("settings.address.noTunnel")} />
          <Act variant="neutral" className="justify-self-start" onClick={() => navigate(settingsPath("address/own"))}>
            {t("settings.address.cf.ownInstead")}
          </Act>
        </>
      ) : s.ready && q.data ? (
        <Flow s={s} st={q.data} now={now} reload={q.reload} />
      ) : (
        <Unread of={[q]} />
      )}
    </div>
  )
}
