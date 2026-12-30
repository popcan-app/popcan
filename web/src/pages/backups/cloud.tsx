import { buttonVariants, Callout, Checkbox, Field, Input } from "@popcan/ui"
import { ExternalLink } from "lucide-react"
import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react"
import {
  backupsPlacesAdd,
  backupsPlacesChange,
  backupsPlacesSignIn,
  backupsPlacesSignInCode,
  backupsPlacesSignInDrop,
  backupsPlacesSignInGet,
  type BackupPhoneToo,
  type BackupPlace,
  type BackupPlaceTest,
  type BackupSignIn,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { clock } from "../../lib/format"
import { pollWhileShown } from "../../lib/page-visible"
import { ask } from "./ask"
import { Act, Dlg, Note, Row, Rows } from "./bits"
import { BigCode, Failed, PhoneToo, PlaceName, Testing } from "./place-bits"
import { PLACE_KIND, placeName, troubleText, VENDOR, type Cloud } from "./words"

const EVERY = 2_000

export interface SignInCalls {
  get: (id: string) => Promise<BackupSignIn>
  code: (id: string, code: string) => Promise<BackupSignIn>
  drop?: (id: string) => Promise<unknown>
}

export interface SignInNow {
  now: BackupSignIn | undefined
  begin: (s: BackupSignIn) => void
  give: (code: string) => Promise<void>
  /** Ends it, also at the server. */
  leave: () => void
}

/** Follows one sign-in until the cloud has answered. It asks at once when the owner comes back from the other page. */
export function useSignIn(calls: SignInCalls, onReady?: (s: BackupSignIn) => void): SignInNow {
  const [now, setNow] = useState<BackupSignIn>()
  const ready = useRef("")
  const land = (next: BackupSignIn) => {
    setNow((s) => (s?.id === next.id && s.state === "waiting" ? next : s))
    if (next.state !== "ready" || ready.current === next.id || now?.id !== next.id) return
    ready.current = next.id
    onReady?.(next)
  }
  const look = useEffectEvent((id: string) =>
    calls.get(id).then(land, (e: unknown) => {
      if (e instanceof ApiError && e.status === 404)
        setNow((s) => (s?.id === id && s.state === "waiting" ? { ...s, state: "expired" } : s))
    }),
  )
  const waits = now?.state === "waiting" ? now.id : undefined
  useEffect(() => (waits ? pollWhileShown(() => void look(waits), EVERY) : undefined), [waits])
  return {
    now,
    begin: setNow,
    give: async (code) => {
      if (now) land(await calls.code(now.id, code))
    },
    leave: () => {
      if (now) calls.drop?.(now.id).catch(() => undefined)
      setNow(undefined)
    },
  }
}

/** The address of a page without what comes after it. */
export function pageOf(url: string): string | undefined {
  try {
    const at = new URL(url)
    return at.protocol === "https:" ? at.host + at.pathname.replace(/\/$/, "") : undefined
  } catch {
    return undefined
  }
}

/** Why a sign-in ended without an account. */
export function endOf(s: BackupSignIn): string {
  if (s.state === "denied") return t("backups.cloud.denied")
  if (s.state === "expired") return t("backups.cloud.expired")
  return troubleText(s.error ?? "failed", s.cloud)
}

function Paste({ s, onGive }: { s: BackupSignIn; onGive: (code: string) => Promise<unknown> }) {
  const [code, setCode] = useState("")
  const [busy, setBusy] = useState(false)
  const [given, setGiven] = useState(false)
  const give = () => {
    if (busy || !code.trim()) return
    setBusy(true)
    void onGive(code.trim()).finally(() => {
      setBusy(false)
      setGiven(true)
    })
  }
  return (
    <div className="grid gap-3">
      <Field
        label={t("backups.cloud.paste")}
        description={t("backups.cloud.pasteHint", { cloud: VENDOR[s.cloud] })}
        error={s.wrong && given && !busy ? t("backups.cloud.pasteWrong") : undefined}
      >
        <Input
          name="code"
          dir="ltr"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={2048}
          className="font-mono max-md:min-h-11"
          value={code}
          onChange={(e) => {
            setCode(e.target.value)
            setGiven(false)
          }}
          onKeyDown={(e) => {
            if (e.key !== "Enter") return
            e.preventDefault()
            give()
          }}
        />
      </Field>
      <Act className="justify-self-start" loading={busy} disabled={!code.trim()} onClick={give}>
        {t("auth.action.continue")}
      </Act>
    </div>
  )
}

/** What to do at the page of the cloud. It goes on by itself once the owner is through. */
export function AtCloud({ s, onGive }: { s: BackupSignIn; onGive: (code: string) => Promise<unknown> }) {
  const cloud = VENDOR[s.cloud]
  const host = pageOf(s.page)
  return (
    <div className="grid min-w-0 gap-5">
      {s.code ? (
        <div className="grid gap-2">
          <div className="grid gap-0.5">
            <h3 className="text-sm font-medium">{t("backups.cloud.code")}</h3>
            <Note>{t("backups.cloud.codeHint", { cloud })}</Note>
          </div>
          <BigCode code={s.code} label={t("backups.cloud.code")} />
        </div>
      ) : null}
      {host ? (
        <div className="grid gap-2">
          <a
            href={s.page}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({
              variant: "neutral",
              className: "min-h-10 justify-self-start rounded-lg px-4 max-md:min-h-11 max-md:justify-self-stretch",
            })}
          >
            {t("backups.cloud.open", { cloud })}
            <ExternalLink aria-hidden />
          </a>
          <Note>{t("backups.cloud.check", { host, cloud })}</Note>
        </div>
      ) : null}
      {s.paste ? <Paste s={s} onGive={onGive} /> : <Testing label="backups.cloud.waiting" />}
      {s.code ? <Note>{t("backups.cloud.until", { time: clock(s.until) })}</Note> : null}
    </div>
  )
}

export interface OwnClient {
  client: string
  secret: string
}

export const clientOf = (own: OwnClient | undefined) =>
  own ? { client: own.client.trim(), ...(own.secret ? { clientSecret: own.secret.trim() } : {}) } : {}

export function OwnFields({
  cloud,
  own,
  wrong,
  className,
  input,
  onChange,
}: {
  cloud: Cloud
  own: OwnClient
  wrong: boolean
  className?: string
  input?: string
  onChange: (own: OwnClient) => void
}) {
  return (
    <>
      <Field
        label={t("backups.cloud.ownClient")}
        description={cloud === "google" ? t("backups.cloud.ownGoogle") : undefined}
        error={wrong ? t("backups.places.wrong") : undefined}
        className={className}
      >
        <Input
          name="client"
          dir="ltr"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={256}
          className={input ?? "max-md:min-h-11"}
          value={own.client}
          onChange={(e) => onChange({ ...own, client: e.target.value })}
        />
      </Field>
      {cloud === "google" ? (
        <Field label={t("backups.cloud.ownSecret")} className={className}>
          <Input
            name="clientSecret"
            type="password"
            dir="ltr"
            autoComplete="new-password"
            maxLength={1024}
            className={input ?? "max-md:min-h-11"}
            value={own.secret}
            onChange={(e) => onChange({ ...own, secret: e.target.value })}
          />
        </Field>
      ) : null}
    </>
  )
}

/** What Popcan can see at a cloud. With a registration of the owner's own that depends on how it was made. */
export const cloudRights = (cloud: Cloud, own: boolean): string =>
  [own ? "" : t("backups.cloud.rights"), t("backups.cloud.sealed", { cloud: VENDOR[cloud] })].filter(Boolean).join(" ")

const CALLS: SignInCalls = {
  get: (id) => backupsPlacesSignInGet({ id }),
  code: (id, code) => backupsPlacesSignInCode({ id }, { code }),
  drop: (id) => backupsPlacesSignInDrop({ id }),
}

const fieldsOf = (e: unknown): string[] =>
  e instanceof ApiError && e.status === 422 ? e.errors.map((x) => x.location.replace(/^body\./, "")) : []

/** A place at a cloud: signing in there, its name and its test. */
export function CloudForm({
  cloud,
  of,
  again,
  phone,
  known,
  ownToo,
  onSaved,
  onBack,
  onClose,
}: {
  cloud: Cloud
  of?: BackupPlace
  /** Only the sign-in is renewed. */
  again?: boolean
  phone?: BackupPhoneToo
  /** Popcan is registered there. */
  known: boolean
  /** The owner may use a registration of their own. */
  ownToo: boolean
  onSaved: () => void
  onBack: () => void
  onClose: () => void
}) {
  const [name, setName] = useState(of?.name ?? t(PLACE_KIND[cloud]))
  const [withPhone, setWithPhone] = useState(true)
  const [own, setOwn] = useState<OwnClient | undefined>(known || of ? undefined : { client: "", secret: "" })
  const [busy, setBusy] = useState<"begin" | "test">()
  const [failed, setFailed] = useState<BackupPlaceTest>()
  const [problem, setProblem] = useState<string>()
  const [wrong, setWrong] = useState<ReadonlySet<string>>(new Set())
  /** A sign-in the server did not take. */
  const [spent, setSpent] = useState<string>()
  const vendor = VENDOR[cloud]
  const asks = of ? undefined : phone

  const save = (signIn: string | undefined) => {
    setBusy("test")
    setFailed(undefined)
    setProblem(undefined)
    void ask(async () => {
      const input = {
        kind: cloud,
        name: name.trim(),
        ...(signIn ? { signIn } : {}),
        ...(asks && withPhone ? { phone: true } : {}),
      }
      try {
        const test = await (of ? backupsPlacesChange({ id: of.id }, input) : backupsPlacesAdd(input))
        if (test.place) onSaved()
        else setFailed(test)
      } catch (e) {
        const fields = fieldsOf(e)
        if (fields.includes("signIn")) {
          setSpent(signIn)
          setProblem(
            of?.account && at.now?.account !== of.account
              ? t("backups.cloud.another", { account: of.account })
              : t("backups.cloud.expired"),
          )
        } else if (fields.includes("name")) setWrong(new Set(["name"]))
        else throw e
      }
    }).then(() => setBusy(undefined))
  }
  const at = useSignIn(CALLS, (s) => {
    if (again) save(s.id)
  })
  const begin = () => {
    at.leave()
    setBusy("begin")
    setFailed(undefined)
    setProblem(undefined)
    setWrong(new Set())
    void ask(async () => {
      try {
        at.begin(await backupsPlacesSignIn({ cloud, ...(of ? { place: of.id } : clientOf(own)) }))
      } catch (e) {
        if (!fieldsOf(e).some((f) => f.startsWith("client"))) throw e
        setWrong(new Set(["client"]))
      }
    }).then(() => setBusy(undefined))
  }
  const leave = () => {
    if (busy === "test") return
    at.leave()
    onClose()
  }
  const s = at.now?.id === spent ? undefined : at.now
  const state = s?.state
  const ended = s && state !== "waiting" && state !== "ready" ? endOf(s) : problem
  const ready = state === "ready"
  const settled = ready || (of !== undefined && !again && !s && !problem)
  const signInLabel = t("backups.cloud.signIn", { cloud: vendor })

  let main: ReactNode
  if (state === "waiting") main = null
  else if (settled)
    main = (
      <Act variant="neutral" loading={busy === "test"} disabled={!name.trim()} onClick={() => save(s?.id)}>
        {t(of ? "common.action.save" : "common.action.add")}
      </Act>
    )
  else
    main = (
      <Act
        variant="neutral"
        loading={busy === "begin"}
        disabled={own !== undefined && !own.client.trim()}
        onClick={begin}
      >
        {ended ? t("backups.cloud.begin") : signInLabel}
      </Act>
    )

  return (
    <Dlg
      onClose={leave}
      title={of ? <bdi>{placeName(of)}</bdi> : t(PLACE_KIND[cloud])}
      description={
        state === "waiting" || again ? signInLabel : cloudRights(cloud, own !== undefined || Boolean(of?.client))
      }
      footer={
        <>
          <Act
            disabled={busy === "test"}
            onClick={() => {
              if (of) leave()
              else if (s) at.leave()
              else onBack()
            }}
          >
            {t(of ? "common.action.cancel" : "common.action.back")}
          </Act>
          {main}
        </>
      }
    >
      {failed ? (
        <Failed test={failed} kind={cloud} title={t(of ? "backups.places.failedChange" : "backups.places.failed")} />
      ) : null}
      {ended ? (
        <Callout tone="danger" role="alert" title={t("backups.cloud.failed")}>
          {ended}
        </Callout>
      ) : null}
      {s && state === "waiting" ? (
        <AtCloud s={s} onGive={(code) => ask(() => at.give(code))} />
      ) : settled ? (
        <>
          {ready ? (
            <p role="status" className="text-sm text-ok [overflow-wrap:anywhere]">
              {t("backups.cloud.ready", { account: s?.account ?? vendor })}
            </p>
          ) : (
            <Rows>
              <Row label={t("backups.cloud.account")} hint={<bdi>{of?.account}</bdi>}>
                <Act loading={busy === "begin"} onClick={begin}>
                  {t("backups.cloud.again")}
                </Act>
              </Row>
            </Rows>
          )}
          {again ? null : (
            <PlaceName
              value={name}
              wrong={wrong.has("name")}
              onChange={(next) => {
                setName(next)
                setWrong(new Set())
              }}
            />
          )}
          {asks ? <PhoneToo asks={asks} on={withPhone} onChange={setWithPhone} /> : null}
        </>
      ) : of ? (
        again && !ended ? (
          <Note>{t("backups.trouble.signedOut")}</Note>
        ) : null
      ) : ownToo ? (
        <>
          {known ? (
            <Field
              layout="choice"
              label={t("backups.cloud.own")}
              description={t("backups.cloud.ownHint", { cloud: vendor })}
            >
              <Checkbox
                checked={own !== undefined}
                onCheckedChange={(on) => setOwn(on === true ? { client: "", secret: "" } : undefined)}
              />
            </Field>
          ) : null}
          {own ? (
            <OwnFields
              cloud={cloud}
              own={own}
              wrong={wrong.has("client")}
              onChange={(next) => {
                setOwn(next)
                setWrong(new Set())
              }}
            />
          ) : null}
        </>
      ) : null}
      {busy === "test" ? <Testing label={again ? "backups.cloud.saving" : "backups.places.testing"} /> : null}
    </Dlg>
  )
}
