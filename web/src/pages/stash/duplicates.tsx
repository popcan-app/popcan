import { Button, IconButton, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { CircleAlert, Eye, EyeOff } from "lucide-react"
import { useState, type ReactNode } from "react"
import { stashApart, stashJoin, stashReveal, type StashAlike, type StashSide } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { useNow } from "../../lib/use-now"
import { codeOf } from "../mail/mail-model"
import type { PhoneApps } from "./apps"
import { Ask, hairline, Mark } from "./parts"
import { useRun } from "./run"
import { ACCESS_NAMES, CANNOT, cannotOf, stricter, useText } from "./stash-model"

function Compare({
  label,
  a,
  b,
  differs,
  action,
  note,
}: {
  label: string
  a: ReactNode
  b: ReactNode
  differs?: boolean
  action?: ReactNode
  note?: string | false
}) {
  return (
    <div className="grid min-w-0 grid-cols-2 gap-x-5 gap-y-0.5 border-t border-border py-2.5">
      <span className="col-span-2 flex items-center justify-between gap-3 text-xs text-muted-foreground">
        <span className={differs ? "font-medium text-foreground" : undefined}>
          {differs ? t("stash.join.different", { label }) : label}
        </span>
        {action}
      </span>
      <span className="min-w-0 [overflow-wrap:anywhere]">{a}</span>
      <span className="min-w-0 [overflow-wrap:anywhere]">{b}</span>
      {note && <p className="col-span-2 pt-1 leading-normal">{note}</p>}
    </div>
  )
}

const keyOf = (p: StashAlike) => `${p.into.id}:${p.from.id}`

function Pair({
  pair,
  at,
  total,
  apps,
  onJoined,
  onApart,
  onClose,
}: {
  pair: StashAlike
  at: number
  total: number
  apps: PhoneApps
  onJoined: (into: string) => void
  onApart: () => void
  onClose: () => void
}) {
  const now = useNow(60_000)
  const { busy, error, run } = useRun()
  const [keep, setKeep] = useState("")
  const [other, setOther] = useState(false)
  const [passwords, setPasswords] = useState<readonly [string, string]>()
  const [cannot, setCannot] = useState(pair.cannot)
  const { into: a, from: b } = pair
  const secretDiffers = pair.differs.length > 0
  const passwordDiffers = pair.differs.includes("password")
  const codeDiffers = pair.differs.includes("code")
  const kept = keep === b.id ? b : a
  const left = kept === a ? b : a
  const name = other ? left.name : kept.name
  const access = stricter(a.access, b.access)
  const none = t("stash.join.none")
  const show = () =>
    passwords
      ? setPasswords(undefined)
      : run(async () => {
          const [x, y] = await Promise.all([stashReveal({ id: a.id }), stashReveal({ id: b.id })])
          setPasswords([x.value, y.value])
        })
  const password = (side: StashSide, index: 0 | 1) =>
    !side.password ? (
      none
    ) : passwords ? (
      <span dir="ltr" className="font-mono">
        {passwords[index]}
      </span>
    ) : (
      <span className="tracking-widest text-muted-foreground">
        <span aria-hidden>••••••••</span>
        <span className="sr-only">{t("stash.join.hidden")}</span>
      </span>
    )
  const places = (side: StashSide) => [...side.sites, ...side.apps.map(apps.nameOf)].join(", ") || none
  const keys = (side: StashSide) => (side.passkeys > 0 ? t("stash.join.passkeys", { count: side.passkeys }) : none)
  const join = () =>
    run(
      async () => {
        await stashJoin({ id: kept.id }, { from: left.id, keep: secretDiffers, name })
        onJoined(kept.id)
      },
      (e) => {
        const code = cannotOf(codeOf(e))
        if (code) setCannot(code)
        return code !== undefined
      },
    )
  return (
    <Ask
      title={t("stash.join.title")}
      description={total > 1 ? t("stash.join.of", { at, total }) : t("stash.join.nothingYet")}
      showClose
      className={hairline}
      onClose={onClose}
      footer={
        <>
          <Button
            variant="ghost"
            className="me-auto"
            disabled={busy}
            onClick={() => run(() => stashApart({ a: a.id, b: b.id }).then(onApart))}
          >
            {t("stash.join.apart")}
          </Button>
          <Button
            variant="neutral"
            disabled={cannot !== undefined || (secretDiffers && !keep)}
            loading={busy}
            onClick={join}
          >
            {t("stash.join.action")}
          </Button>
        </>
      }
    >
      <div className="grid min-w-0 gap-3 pt-2">
        <ErrorLine text={error} />
        {cannot && (
          <p role="alert" className="flex gap-2 leading-normal text-danger">
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            {t(CANNOT[cannot])}
          </p>
        )}
        {secretDiffers && !cannot && <p className="leading-normal">{t("stash.join.which")}</p>}
        <div className="min-w-0">
          {secretDiffers ? (
            <RadioGroup
              variant="card"
              value={keep}
              onValueChange={(next) => {
                setKeep(next)
                setOther(false)
              }}
              disabled={cannot !== undefined}
              aria-label={t("stash.join.whichLabel")}
              className="mb-3 grid-cols-2"
            >
              {[a, b].map((side) => (
                <RadioGroupItem
                  key={side.id}
                  value={side.id}
                  icon={<Mark item={side} />}
                  label={side.name}
                  description={t(keep === side.id ? "stash.join.works" : "stash.join.choose")}
                  className="min-h-14 rounded-xl bg-transparent shadow-none inset-ring inset-ring-control hover:bg-hover data-[state=checked]:bg-selected data-[state=checked]:ring-foreground max-md:[&_[data-slot=radio-group-icon]]:hidden [&_[dir=auto]]:[overflow-wrap:anywhere] [&_[dir=auto]]:whitespace-normal"
                />
              ))}
            </RadioGroup>
          ) : (
            <div className="mb-3 grid grid-cols-2 gap-x-5">
              {[a, b].map((side) => (
                <div key={side.id} className="flex min-w-0 items-center gap-2.5">
                  <Mark item={side} />
                  <span dir="auto" className="min-w-0 truncate font-medium">
                    {side.name}
                  </span>
                </div>
              ))}
            </div>
          )}
          {!cannot && (!secretDiffers || keep) && (
            <div className="-mt-1 mb-2 flex min-h-8 min-w-0 flex-wrap items-center justify-between gap-x-3">
              <p className="min-w-0 [overflow-wrap:anywhere]">{t("stash.join.called", { name })}</p>
              {a.name !== b.name && (
                <Button variant="ghost" className="-mx-2.75" onClick={() => setOther(!other)}>
                  <span className="min-w-0 truncate">
                    {t("stash.join.callIt", { name: other ? kept.name : left.name })}
                  </span>
                </Button>
              )}
            </div>
          )}
          <Compare
            label={t("stash.field.login")}
            a={a.username || t("stash.join.noName")}
            b={b.username || t("stash.join.noName")}
            differs={pair.differs.includes("username")}
          />
          <Compare
            label={t("stash.field.password")}
            a={password(a, 0)}
            b={password(b, 1)}
            differs={passwordDiffers}
            action={
              passwordDiffers && (
                <IconButton
                  size="sm"
                  className="-my-3 -me-1.5"
                  label={t(passwords ? "stash.join.hide" : "stash.join.show")}
                  disabled={busy}
                  onClick={show}
                >
                  {passwords ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
                </IconButton>
              )
            }
          />
          {(a.code || b.code) && (
            <Compare
              label={t("stash.field.codes")}
              a={a.code ? t("stash.join.yes") : none}
              b={b.code ? t("stash.join.yes") : none}
              differs={codeDiffers}
            />
          )}
          <Compare
            label={t("stash.access.title")}
            a={t(ACCESS_NAMES[a.access])}
            b={t(ACCESS_NAMES[b.access])}
            differs={a.access !== b.access}
            note={
              !cannot &&
              a.access !== b.access &&
              t(access === "ask" ? "stash.join.stricterAsk" : "stash.join.stricterMe")
            }
          />
          {a.passkeys + b.passkeys > 0 && <Compare label={t("stash.field.passkeys")} a={keys(a)} b={keys(b)} />}
          <Compare label={t("stash.field.places")} a={places(a)} b={places(b)} />
          <Compare label={t("stash.join.lastUse")} a={useText(a.lastUse, now)} b={useText(b.lastUse, now)} />
        </div>
        {!cannot && (
          <p className="text-xs leading-normal text-muted-foreground">
            {t(secretDiffers ? "stash.join.keptAside" : "stash.join.nothingLost")}
          </p>
        )}
      </div>
    </Ask>
  )
}

export function DuplicatesDialog({
  pairs,
  apps,
  onJoined,
  onChanged,
  onClose,
}: {
  pairs: readonly StashAlike[]
  apps: PhoneApps
  onJoined: (into: string) => void
  onChanged: () => void
  onClose: () => void
}) {
  const [total] = useState(pairs.length)
  const [done, setDone] = useState<ReadonlySet<string>>(new Set())
  const [gone, setGone] = useState<ReadonlySet<string>>(new Set())
  const [joined, setJoined] = useState(0)
  const left = pairs.filter((p) => !done.has(keyOf(p)) && !gone.has(p.into.id) && !gone.has(p.from.id))
  const pair = left[0]
  if (!pair)
    return (
      <Ask
        size="sm"
        title={t("stash.join.last")}
        onClose={onClose}
        footer={
          <Button variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Button>
        }
      >
        <p className="pt-1 leading-normal">
          {joined === 0 ? t("stash.join.noneJoined") : t("stash.join.joined", { count: joined })}
        </p>
      </Ask>
    )
  return (
    <Pair
      key={keyOf(pair)}
      pair={pair}
      at={Math.max(1, total - left.length + 1)}
      total={total}
      apps={apps}
      onClose={onClose}
      onApart={() => {
        setDone(new Set(done).add(keyOf(pair)))
        onChanged()
      }}
      onJoined={(into) => {
        setJoined(joined + 1)
        setGone(new Set(gone).add(into === pair.into.id ? pair.from.id : pair.into.id))
        onChanged()
        onJoined(into)
      }}
    />
  )
}
