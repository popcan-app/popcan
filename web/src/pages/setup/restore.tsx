import { PopcanLogo } from "@popcan/brand"
import { Button, Callout, cn, Field, Input, Progress, SplitFrame } from "@popcan/ui"
import { useEffect, useState, type ReactNode } from "react"
import {
  sessionState,
  setupRestoreClouds,
  setupRestoreDisks,
  setupRestoreFile,
  setupRestoreGet,
  setupRestoreKey,
  setupRestoreLook,
  setupRestorePlace,
  setupRestoreRestart,
  setupRestoreShow,
  setupRestoreSignIn,
  setupRestoreSignInCode,
  setupRestoreSignInGet,
  setupRestoreStart,
  setupRestoreStop,
  setupRestoreUpload,
  type ArrivalView,
  type BackupHost,
  type BackupLeftFacts,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { Command, ServerCommand } from "../../auth/frame"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { bytes } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { told } from "../backups/ask"
import { momentOf } from "../backups/bits"
import { diskSize } from "../settings/disks-model"
import { AtCloud, clientOf, cloudRights, endOf, OwnFields, useSignIn, type OwnClient } from "../backups/cloud"
import { CLOUDS, FIELDS, inputOf, needed, OF, valuesOf, type FieldId, type Kind } from "../backups/places"
import { isCloud, PLACE_KIND, TROUBLE, troubleText, VENDOR, type Cloud } from "../backups/words"
import { Answer, field, Group, input, Note, wide } from "./parts"
import { upload, type UploadNews } from "./upload"

const OFF_COMMAND = "popcan-off"
const RESTART_COMMAND = "podman restart popcan"
const KINDS = ["webdav", "disk", "sftp", "s3"] as const
const MAIN = cn(wide, "min-w-40 max-lg:w-full")
const SIDE = cn(wide, "px-4 max-lg:w-full max-lg:text-base")
const FAST = 1_500

/** Pages with fields, where Enter goes on. */
const TYPED: ReadonlySet<string> = new Set(["place", "key"])

type Asking = "way" | "file" | "place"

const leftText = (seconds: number | undefined): string => {
  if (seconds === undefined) return ""
  const minutes = Math.max(1, Math.round(seconds / 60))
  return minutes < 90
    ? t("setup.restore.minutes", { count: minutes })
    : t("setup.restore.hours", { count: Math.round(minutes / 60) })
}

function Facts({ rows }: { rows: readonly (readonly [string, string | undefined])[] }) {
  return (
    <dl className="grid divide-y divide-border border-y border-border">
      {rows.map(([name, value]) =>
        value ? (
          <div key={name} className="grid grid-cols-[8rem_1fr] gap-4 py-3 text-base max-sm:grid-cols-1 max-sm:gap-0.5">
            <dt className="text-muted-foreground">{name}</dt>
            <dd className="min-w-0 [overflow-wrap:anywhere]">{value}</dd>
          </div>
        ) : null,
      )}
    </dl>
  )
}

function After({ facts }: { facts: BackupLeftFacts | undefined }) {
  const { address } = facts ?? {}
  const moved = address !== undefined && address !== window.location.origin
  const items = [
    moved && [t("setup.restore.doneAddress"), t("setup.restore.doneAddressText", { address })],
    moved && [t("setup.restore.donePasskeys"), t("setup.restore.donePasskeysText")],
    [t("setup.restore.doneLines"), t("setup.restore.doneLinesText")],
    [t("setup.restore.donePlaces"), t("setup.restore.donePlacesText")],
  ].filter((x) => x !== false)
  return (
    <ul className="grid divide-y divide-border border-y border-border">
      {items.map(([title, text]) => (
        <li key={title} className="py-3">
          <span className="block text-title font-medium">{title}</span>
          <span className="block text-base text-muted-foreground [overflow-wrap:anywhere]">{text}</span>
        </li>
      ))}
    </ul>
  )
}

interface Page {
  id: string
  title: string
  text?: string
  body?: ReactNode
  main?: { label: string; onClick?: () => void; disabled?: boolean }
  side?: { label: string; onClick: () => void }
  back?: () => void
}

/** The other way into a new server: with a backup of an old one, before there is an owner. */
export function Restore({
  token,
  stage,
  end,
  onBack,
  onDone,
}: {
  token: string
  stage: ReactNode
  /** The picture of the last page */
  end: ReactNode
  onBack: () => void
  onDone: () => void
}) {
  const [asking, setAsking] = useState<Asking>("way")
  const [way, setWay] = useState<"file" | "place">("file")
  const [seen, setSeen] = useState<ArrivalView>()
  const [news, setNews] = useState<UploadNews & { size: number }>()
  const [picked, setKind] = useState<Kind>()
  const [own, setOwn] = useState<OwnClient>()
  const [disk, setDisk] = useState<string>()
  const [v, setV] = useState(() => valuesOf(undefined))
  const [wrong, setWrong] = useState<ReadonlySet<string>>(new Set())
  const [host, setHost] = useState<BackupHost>()
  const [key, setKey] = useState("")
  const [day, setDay] = useState<string>()
  const [facts, setFacts] = useState<BackupLeftFacts>()
  const [sure, setSure] = useState(false)
  const [alone, setAlone] = useState(false)
  const [waits, setWaits] = useState(false)
  const [done, setDone] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [sending, setSending] = useState<AbortController>()
  const now = useNow(30_000)

  const state = seen?.state ?? "none"
  const offered = useQuery(`setup:clouds:${asking === "place"}`, () =>
    asking === "place" ? setupRestoreClouds({ token }) : Promise.resolve(undefined),
  ).data
  const clouds = CLOUDS.filter((c) => offered?.own || offered?.items.includes(c))
  const kind = picked ?? "sftp"
  const onDisk = asking === "place" && kind === "disk"
  const plugged = useQuery(
    `setup:disks:${token}:${onDisk}`,
    () => (onDisk ? setupRestoreDisks({ token }) : Promise.resolve(undefined)),
    onDisk ? FAST : 0,
  )
  const disks = plugged.data?.items ?? []
  const chosen = disks.find((d) => d.id === disk) ?? (disks.length === 1 ? disks[0] : undefined)
  const works = ["unpacking", "looking", "opening", "restoring"].includes(state)
  const live = useQuery("setup:restore", () => setupRestoreGet({ token }), works ? FAST : 0)
  const [taken, setTaken] = useState(live.data)
  if (live.data !== taken) {
    setTaken(live.data)
    if (live.data && !waits) setSeen(live.data)
  }
  useEffect(() => () => sending?.abort(), [sending])

  const byHand = state === "ready" && seen?.canRestart === false
  const watch = waits || byHand
  const back = useQuery(`setup:back:${watch}`, async () => watch && (await sessionState()).hasOwner, watch ? FAST : 0)
  if (watch && back.data === true && !done) setDone(true)

  const run = (job: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    setError("")
    setWrong(new Set())
    job()
      .catch((e: unknown) => {
        const fields = e instanceof ApiError && e.status === 422 ? e.errors : []
        const marks = fields
          .map((x) => x.location.replace(/^body\./, ""))
          .filter((id) => id in FIELDS || id === "client")
        if (marks.length > 0) {
          setHost(undefined)
          setWrong(new Set(marks))
        } else if (fields.some((x) => x.location === "body.signIn")) setError(t("backups.cloud.expired"))
        else setError(errorText(told(e)))
      })
      .finally(() => setBusy(false))
  }
  const forget = (to: Asking, keep = false) =>
    run(async () => {
      sending?.abort()
      await setupRestoreStop({ token, keep })
      setNews(undefined)
      setSeen(undefined)
      setFacts(undefined)
      setSure(false)
      setHost(undefined)
      setAsking(to)
      live.reload()
    })
  const bring = (file: File) =>
    run(async () => {
      const at = await setupRestoreUpload({ token, name: file.name, size: file.size })
      const { got } = at.upload ?? { got: 0 }
      const stop = new AbortController()
      setSending(stop)
      setSeen(at)
      setNews({ got, size: file.size })
      upload({ token, file, from: got, signal: stop.signal, onNews: (n) => setNews({ ...n, size: file.size }) })
        .catch((e: unknown) =>
          setError(
            e instanceof ApiError && e.status === 415
              ? t("setup.restore.otherText")
              : e instanceof ApiError && e.status === 507
                ? t("backups.trouble.noSpace")
                : e instanceof ApiError && e.status === 403
                  ? t("setup.link.expiredText")
                  : errorText(e),
          ),
        )
        .finally(() => {
          if (stop.signal.aborted) return
          setNews(undefined)
          live.reload()
        })
    })
  const at = useSignIn(
    {
      get: (id) => setupRestoreSignInGet({ token, id }),
      code: (id, code) => setupRestoreSignInCode({ token, id, code }),
    },
    (s) =>
      run(async () => {
        const place = { kind: s.cloud, name: t(PLACE_KIND[s.cloud]), signIn: s.id }
        setSeen(await setupRestorePlace({ token, place }))
      }),
  )
  const ownFor = (cloud: Cloud): OwnClient | undefined =>
    own ?? (offered?.items.includes(cloud) ? undefined : { client: "", secret: "" })
  const signIn = (cloud: Cloud) =>
    run(async () => at.begin(await setupRestoreSignIn({ token, cloud, ...clientOf(ownFor(cloud)) })))
  const look = () =>
    run(async () => {
      if (kind === "sftp" && !host) {
        const found = await setupRestoreLook({ token, host: v.host.trim(), port: Number(v.port) || 22 })
        if (found.error || !found.hostKey) throw new Error(t(TROUBLE[found.error ?? "failed"]))
        setHost(found)
        return
      }
      const place = {
        ...inputOf(kind, { ...v, name: t(PLACE_KIND[kind]) }, false, host?.hostKey),
        ...(kind === "disk" && chosen ? { disk: chosen.id } : {}),
      }
      setSeen(await setupRestorePlace({ token, place }))
      setHost(undefined)
    })

  const working = (id: string, title: string, text: string, value: number | undefined, to: Asking): Page => ({
    id,
    title,
    text,
    body: <Progress value={value ?? null} label={title} className="h-1.5" />,
    side: { label: t("setup.restore.cancel"), onClick: () => forget(to, true) },
  })

  const fill = (id: FieldId, value: string) => {
    setV({ ...v, [id]: value })
    setWrong(new Set([...wrong].filter((w) => w !== id)))
  }
  const placePage = (): Page => {
    if (host)
      return {
        id: "host",
        title: t("backups.places.hostKey"),
        text: t("backups.places.hostKeyText"),
        body: (
          <p dir="ltr" className="rounded-xl bg-hover px-4 py-3.5 font-mono text-base [overflow-wrap:anywhere]">
            {host.fingerprint}
          </p>
        ),
        main: { label: t("backups.places.accept"), onClick: look },
        back: () => setHost(undefined),
      }
    const { now: s } = at
    if (s && s.state !== "ready")
      return {
        id: "cloud",
        title: t("backups.cloud.signIn", { cloud: VENDOR[s.cloud] }),
        text: s.state === "waiting" ? undefined : endOf(s),
        body:
          s.state === "waiting" ? (
            <div className="[&_h3]:text-base [&_p]:text-base">
              <AtCloud
                s={s}
                onGive={(code) =>
                  at.give(code).catch((e: unknown) => {
                    setError(errorText(told(e)))
                  })
                }
              />
            </div>
          ) : null,
        main: s.state === "waiting" ? undefined : { label: t("backups.cloud.begin"), onClick: () => signIn(s.cloud) },
        back: at.leave,
      }
    const cloud = isCloud(kind) ? kind : undefined
    const mine = cloud && ownFor(cloud)
    const fields = OF[kind].filter((id) => id !== "name")
    const ready =
      needed(kind, false, false).every((id) => id === "name" || v[id].trim() !== "") &&
      (kind !== "disk" || chosen !== undefined)
    const { error: why } = seen ?? {}
    return {
      id: "place",
      title: t(
        why === "none" ? "setup.restore.noneTitle" : why ? "setup.restore.failedTitle" : "setup.restore.placeTitle",
      ),
      text:
        why === "none"
          ? t(kind === "disk" ? "setup.restore.noneDisk" : "setup.restore.noneText")
          : why
            ? [
                troubleText(why, kind),
                kind !== "disk" && (why === "away" || why === "slow") ? t("setup.restore.away") : "",
              ]
                .filter(Boolean)
                .join(" ")
            : t("setup.restore.placeText"),
      body: (
        <>
          <Group label={t("setup.restore.kind")} hide>
            {[...clouds, ...KINDS].map((k) => (
              <Answer
                key={k}
                type="radio"
                name="kind"
                title={t(PLACE_KIND[k])}
                checked={kind === k}
                onChange={() => {
                  setKind(k)
                  setOwn(undefined)
                  setWrong(new Set())
                }}
              />
            ))}
          </Group>
          {cloud ? <Note>{cloudRights(cloud, mine !== undefined)}</Note> : null}
          {cloud && offered?.own && offered.items.includes(cloud) ? (
            <Answer
              type="checkbox"
              name="own"
              title={t("backups.cloud.own")}
              checked={mine !== undefined}
              onChange={(on) => setOwn(on ? { client: "", secret: "" } : undefined)}
            >
              {t("backups.cloud.ownHint", { cloud: VENDOR[cloud] })}
            </Answer>
          ) : null}
          <div className="grid gap-5 empty:hidden">
            {cloud && mine ? (
              <OwnFields
                cloud={cloud}
                own={mine}
                wrong={wrong.has("client")}
                className={field}
                input={input}
                onChange={(next) => {
                  setOwn(next)
                  setWrong(new Set())
                }}
              />
            ) : null}
            {fields.map((id) => (
              <Field
                key={id}
                label={t(FIELDS[id])}
                error={wrong.has(id) ? t("backups.places.wrong") : undefined}
                className={field}
              >
                <Input
                  name={id}
                  type={id === "password" || id === "secret" ? "password" : "text"}
                  inputMode={id === "port" ? "numeric" : undefined}
                  dir="ltr"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  className={input}
                  value={v[id]}
                  onChange={(e) => fill(id, id === "port" ? e.target.value.replace(/\D/g, "") : e.target.value)}
                />
              </Field>
            ))}
          </div>
          {kind === "disk" ? (
            disks.length > 0 ? (
              <Group label={t("setup.restore.disks")}>
                {disks.map((d) => (
                  <Answer
                    key={d.id}
                    type="radio"
                    name="disk"
                    title={[d.model || t("disks.drive.nameless"), diskSize(d.size)].join(", ")}
                    checked={chosen?.id === d.id}
                    onChange={() => setDisk(d.id)}
                  >
                    {d.serial ? t("disks.drive.serial", { serial: d.serial }) : t("disks.drive.noSerial")}
                  </Answer>
                ))}
              </Group>
            ) : plugged.error ? (
              <Note>{t("setup.restore.disksUnseen")}</Note>
            ) : plugged.data ? (
              <Note>{t("setup.restore.disksNone")}</Note>
            ) : null
          ) : null}
          {kind === "disk" && disks.length > 0 ? <Note>{t("setup.restore.disksText")}</Note> : null}
          {kind === "sftp" ? <Note>{t("setup.restore.sftpKey")}</Note> : null}
        </>
      ),
      main: cloud
        ? {
            label: t("backups.cloud.signIn", { cloud: VENDOR[cloud] }),
            onClick: () => signIn(cloud),
            disabled: mine !== undefined && !mine.client.trim(),
          }
        : { label: t("setup.restore.look"), onClick: look, disabled: !ready },
      back: () => setAsking("way"),
    }
  }

  const filePage = (): Page => {
    const { error: why, upload: open, files = [] } = seen ?? {}
    const bad = why === "other" || why === "cut"
    return {
      id: "file",
      title: t(bad ? `setup.restore.${why}Title` : why ? "setup.restore.failedTitle" : "setup.restore.fileTitle"),
      text: bad ? t(`setup.restore.${why}Text`) : why ? t(TROUBLE[why]) : t("setup.restore.fileText"),
      body: (
        <>
          {open ? (
            <p role="status" className="text-base">
              {t("setup.restore.fileResume", { percent: Math.floor((open.got / open.size) * 100), name: open.name })}
            </p>
          ) : null}
          {files.length > 0 ? (
            <Group label={t("setup.restore.fileHere")}>
              {files.map((f) => (
                <Button
                  key={f.name}
                  variant="ghost"
                  className={cn(wide, "justify-between bg-hover")}
                  onClick={() => run(async () => setSeen(await setupRestoreFile({ token, name: f.name })))}
                >
                  <span className="min-w-0 truncate">{f.name}</span>
                  <span className="text-muted-foreground">{bytes(f.size)}</span>
                </Button>
              ))}
            </Group>
          ) : null}
          <Note>{t("setup.restore.fileHint")}</Note>
          <input
            id="restore-file"
            type="file"
            accept=".popcan"
            aria-label={t("setup.restore.choose")}
            tabIndex={-1}
            className="sr-only"
            onChange={(e) => {
              const [file] = e.target.files ?? []
              e.target.value = ""
              if (file) bring(file)
            }}
          />
        </>
      ),
      main: { label: t("setup.restore.choose"), onClick: () => document.getElementById("restore-file")?.click() },
      back: () => setAsking("way"),
    }
  }

  const page = (): Page => {
    if (done)
      return {
        id: "done",
        title: t("setup.restore.doneTitle"),
        text: t("setup.restore.doneText"),
        body: <After facts={facts} />,
        main: { label: t("auth.signIn.submit"), onClick: onDone },
      }
    if (waits)
      return {
        id: "restarting",
        title: t("setup.restore.restarting"),
        text: t("setup.restore.restartingText"),
        body: <Progress value={null} label={t("setup.restore.restarting")} className="h-1.5" />,
      }
    if (news)
      return {
        id: "upload",
        title: t("setup.restore.uploadTitle"),
        text: t("setup.restore.uploadText"),
        body: (
          <div className="grid gap-2.5">
            <Progress
              value={Math.floor((news.got / news.size) * 100)}
              label={t("setup.restore.uploadTitle")}
              className="h-1.5"
            />
            <p className="text-base text-muted-foreground tabular-nums">
              {news.broken
                ? t("setup.restore.lineBroke")
                : [t("setup.restore.received", { done: bytes(news.got), total: bytes(news.size) }), leftText(news.left)]
                    .filter(Boolean)
                    .join(", ")}
            </p>
          </div>
        ),
        side: {
          label: t("setup.restore.stop"),
          onClick: () => {
            sending?.abort()
            setNews(undefined)
            live.reload()
          },
        },
      }
    const { progress, found = [], error: why, from } = seen ?? {}
    const home: Asking = from === "place" ? "place" : "file"
    switch (state) {
      case "unpacking":
        return working(state, t("setup.restore.unpacking"), t("setup.restore.unpackingText"), progress, home)
      case "looking":
        return working(state, t("setup.restore.looking"), t("setup.restore.lookingText"), progress, home)
      case "opening":
        return working(state, t("setup.restore.opening"), t("setup.restore.openingText"), progress, home)
      case "restoring":
        return working(state, t("setup.restore.working"), t("setup.restore.workingText"), progress, home)
      case "locked":
        return {
          id: "key",
          title: t("setup.restore.keyTitle"),
          text: t("setup.restore.keyText"),
          body: (
            <>
              <Field
                label={t("setup.restore.keyLabel")}
                description={t("setup.restore.keyHint")}
                error={why ? t(why === "key" ? "setup.restore.keyWrong" : TROUBLE[why]) : undefined}
                className={field}
              >
                <Input
                  name="key"
                  dir="ltr"
                  autoComplete="off"
                  autoCapitalize="characters"
                  spellCheck={false}
                  maxLength={200}
                  className={cn(input, "font-mono")}
                  value={key}
                  onChange={(e) => setKey(e.target.value)}
                />
              </Field>
              <Note>{t("setup.restore.keyNote")}</Note>
            </>
          ),
          main: {
            label: t("setup.restore.keyOpen"),
            disabled: key.trim() === "",
            onClick: () => run(async () => setSeen(await setupRestoreKey({ token, key: key.trim() }))),
          },
          side: from === "file" ? { label: t("setup.restore.keyAnother"), onClick: () => forget("file") } : undefined,
          back: from === "file" ? onBack : () => forget(home),
        }
      case "found": {
        const chosen = day ?? found[0]?.id ?? ""
        if (sure && facts) {
          const comes = facts.phone && !facts.phone.other ? facts.phone : undefined
          const phone = comes !== undefined && !alone
          return {
            id: "sure",
            title: t("setup.restore.sureTitle"),
            text: t("setup.restore.sureText", { time: momentOf(facts.made, now) }),
            body: (
              <>
                {why ? (
                  <p role="alert" className="text-base text-danger">
                    {t(TROUBLE[why])}
                  </p>
                ) : null}
                <Facts
                  rows={[
                    [t("setup.restore.sureOwner"), facts.owner],
                    [t("setup.restore.sureAddress"), facts.address],
                    [t("setup.restore.sureHolds"), t("backups.restore.backDataText")],
                    [t("setup.restore.sureVersion"), facts.version && `Popcan ${facts.version}`],
                    [
                      t("setup.restore.sureNeeds"),
                      facts.free
                        ? t("setup.restore.sureNeedsText", { needed: bytes(facts.needed), free: bytes(facts.free) })
                        : bytes(facts.needed),
                    ],
                  ]}
                />
                {comes ? (
                  <Answer
                    type="checkbox"
                    name="phone"
                    title={t("setup.restore.surePhone")}
                    checked={phone}
                    onChange={(on) => setAlone(!on)}
                  >
                    {t("setup.restore.surePhoneText", { time: momentOf(comes.made, now), needed: bytes(comes.needed) })}
                  </Answer>
                ) : (
                  <Note>{t(facts.phone ? "setup.restore.surePhoneOther" : "setup.restore.surePhoneNone")}</Note>
                )}
                <Note>{t("setup.restore.sureNote")}</Note>
              </>
            ),
            main: {
              label: t("setup.restore.do"),
              onClick: () => run(async () => setSeen(await setupRestoreStart({ token, id: facts.id, phone }))),
            },
            back: () => setSure(false),
          }
        }
        return {
          id: "day",
          title: t("setup.restore.dayTitle"),
          text: t("setup.restore.dayText"),
          body: (
            <>
              {seen?.partly ? <Callout tone="warn" role="status" title={t("setup.restore.dayPartly")} /> : null}
              <Group label={t("setup.restore.day")} hide>
                {found.map((b) => (
                  <Answer
                    key={b.id}
                    type="radio"
                    name="day"
                    title={momentOf(b.made, now)}
                    checked={chosen === b.id}
                    onChange={() => setDay(b.id)}
                  >
                    {[bytes(b.size), b.server].filter(Boolean).join(", ")}
                  </Answer>
                ))}
              </Group>
            </>
          ),
          main: {
            label: t("auth.action.continue"),
            onClick: () =>
              run(async () => {
                setFacts(await setupRestoreShow({ token, id: chosen }))
                setSure(true)
              }),
          },
          back: () => {
            setDay(undefined)
            if (seen) setSeen({ ...seen, state: "locked", error: undefined })
          },
        }
      }
      case "ready":
        return {
          id: "off",
          title: t("setup.restore.offTitle"),
          text: t("setup.restore.offText"),
          body: (
            <>
              <div className="grid gap-2.5">
                <p className="text-base">{t("setup.restore.offCommand")}</p>
                <Command>{OFF_COMMAND}</Command>
              </div>
              {byHand ? (
                <div className="grid gap-2.5">
                  <p className="text-base">{t("setup.restore.byHand")}</p>
                  <ServerCommand>{RESTART_COMMAND}</ServerCommand>
                </div>
              ) : null}
            </>
          ),
          main: byHand
            ? undefined
            : {
                label: t("setup.restore.offRestart"),
                onClick: () =>
                  run(async () => {
                    await setupRestoreRestart({ token })
                    setWaits(true)
                  }),
              },
          side: { label: t("setup.restore.cancel"), onClick: () => forget("way", true) },
        }
      default:
        if (asking === "file") return filePage()
        if (asking === "place") return placePage()
        return {
          id: "way",
          title: t("setup.restore.wayTitle"),
          text: t("setup.restore.wayText"),
          body: (
            <Group label={t("setup.restore.wayLabel")} hide>
              <Answer
                type="radio"
                name="way"
                title={t("setup.restore.wayFile")}
                checked={way === "file"}
                onChange={() => setWay("file")}
              >
                {t("setup.restore.wayFileText")}
              </Answer>
              <Answer
                type="radio"
                name="way"
                title={t("setup.restore.wayPlace")}
                checked={way === "place"}
                onChange={() => setWay("place")}
              >
                {t("setup.restore.wayPlaceText")}
              </Answer>
            </Group>
          ),
          main: { label: t("auth.action.continue"), onClick: () => setAsking(way) },
          side: { label: t("setup.restore.instead"), onClick: onBack },
          back: onBack,
        }
    }
  }
  const p = page()

  return (
    <SplitFrame
      {...kitProps.splitFrame}
      step={`restore-${p.id}`}
      title={p.title}
      description={p.text}
      brand={<PopcanLogo size={24} decorative />}
      onBack={p.back}
      stage={done ? end : stage}
      footer={
        <>
          <p role="alert" className="basis-full text-base text-danger empty:hidden [overflow-wrap:anywhere]">
            {error}
          </p>
          {p.main ? (
            <Button
              variant="neutral"
              className={MAIN}
              loading={busy}
              disabled={p.main.disabled || !live.data}
              {...(TYPED.has(p.id) ? { type: "submit", form: "restore-form" } : { onClick: p.main.onClick })}
            >
              {p.main.label}
            </Button>
          ) : null}
          {p.side ? (
            <Button variant="ghost" className={SIDE} onClick={p.side.onClick}>
              {p.side.label}
            </Button>
          ) : null}
        </>
      }
    >
      <form
        id="restore-form"
        noValidate
        className="grid min-w-0 gap-7 max-lg:gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (!p.main?.disabled) p.main?.onClick?.()
        }}
      >
        {p.body}
      </form>
    </SplitFrame>
  )
}
