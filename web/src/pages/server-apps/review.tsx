import { Field, Input, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useId, useState } from "react"
import type {
  ServerAppCheck,
  ServerAppDetail,
  ServerAppFiles,
  ServerAppInclude,
  ServerAppPlace,
  ServerAppPlan,
  ServerAppRoom,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { bytes } from "../../lib/format"
import { hard, listed } from "../machines/model"
import { Act, Group, Row } from "../settings/quiet"
import { Know } from "./beside"
import { Lead, Notice } from "./bits"
import { Changes, Wishes } from "./changes"
import { FileText } from "./file"
import { KnownPassword } from "./known"
import { Include, toNeeds } from "./include"
import {
  falloutOf,
  flipsOf,
  flipText,
  isSaid,
  sumFor,
  sumText,
  unmetOf,
  unmetText,
  withUses,
  type Uses,
} from "./include-model"
import { onlyKeeps } from "./install"
import { Notes } from "./notes"
import { askedOf, askText, firstPlace, linesOf, needsTick, partMemory, placeText, roomFor } from "./model"
import { Opens } from "./opens"
import { OwnDiff } from "./own-diff"
import { Says } from "./card"
import { SeatChoice, seatOf } from "./seats"
import { firstStorage, StorageChoiceForm, storageFits, type StorageChoice } from "./storage-choice"

export const APPS_ORIGIN = "server.appsOrigin"

function Memory({ plan, free, onLess }: { plan: ServerAppPlan; free: number; onLess?: () => void }) {
  const need = bytes(plan.memory)
  const room = roomFor(plan.memory, free)
  if (room === "full" || room === "none")
    return (
      <Notice
        title={t("serverapps.review.memoryFull")}
        end={onLess && <Act onClick={onLess}>{t("serverapps.action.limits")}</Act>}
      >
        {room === "full"
          ? t("serverapps.review.memoryFullText", { need, have: bytes(free) })
          : t("serverapps.review.memoryNone", { need })}
      </Notice>
    )
  return (
    <Row
      label={t("serverapps.review.memory")}
      value={
        room === "fits"
          ? t("serverapps.review.memoryText", { need, have: bytes(free) })
          : t("serverapps.review.memoryUnknown", { need })
      }
    />
  )
}

export function Places({
  places,
  value,
  onValue,
}: {
  places: readonly ServerAppPlace[]
  value: string
  onValue: (machine: string) => void
}) {
  const title = t("serverapps.place.title")
  return (
    <section aria-label={title} className="grid min-w-0 gap-3">
      <h2 className="text-title font-medium">{title}</h2>
      <p className="text-sm text-muted-foreground">{t("serverapps.place.text")}</p>
      <RadioGroup variant="card" aria-label={title} value={value} onValueChange={onValue}>
        {places.map((p) => (
          <RadioGroupItem
            key={p.machine}
            value={p.machine}
            disabled={hard(p.problems) !== undefined}
            label={<bdi>{p.name}</bdi>}
            description={placeText(p)}
          />
        ))}
      </RadioGroup>
      <ErrorLine text={places.every((p) => hard(p.problems)) ? t("serverapps.place.none") : undefined} />
    </section>
  )
}

/** What a file consists of, and the file itself. */
export function Insides({
  check,
  plan,
  files,
  free,
  onLess,
}: {
  check: ServerAppCheck
  plan: ServerAppPlan
  files: ServerAppFiles
  free: ServerAppRoom
  onLess?: () => void
}) {
  const made = check.secrets.some((s) => s.ask === "")
  return (
    <>
      <Group title={t("serverapps.review.parts")}>
        {check.parts.map((p) => (
          <Row key={p.name} label={p.name} hint={<bdi dir="ltr">{p.image}</bdi>} value={partMemory(p)} />
        ))}
        <Memory plan={plan} free={free.memory} onLess={onLess} />
        {free.disk > 1 && <Row label={t("serverapps.review.disk")} value={bytes(free.disk)} />}
        {check.web ? (
          <Opens secure={check.web.secure === true} />
        ) : (
          <Row label={t("serverapps.review.address")} hint={t("serverapps.review.addressNone")} />
        )}
        {made && <Row label={t("serverapps.review.passwords")} hint={t("serverapps.review.passwordsMade")} />}
      </Group>
      <div className="grid min-w-0 gap-1">
        <Notes title={t("serverapps.notes.dropped")} lines={linesOf(check, "dropped")} />
        <Notes title={t("serverapps.notes.said")} lines={linesOf(check, "said")} />
        <FileText files={files} />
      </div>
    </>
  )
}

const Flips = ({ flips, include }: { flips: readonly ServerAppInclude[]; include: readonly ServerAppInclude[] }) => (
  <ul className="grid max-w-[68ch] gap-2 text-sm">
    {flips.map((x) => (
      <li key={x.id} className="grid gap-0.5 text-pretty">
        <span className="font-medium">
          {t(x.use ? "serverapps.include.goesOn" : "serverapps.include.goesOff", { name: x.name })}
        </span>
        <span className="text-muted-foreground">{flipText(x, include)}</span>
      </li>
    ))}
  </ul>
)

/** One word for what the press does, when switching is all it does. */
function pressOf(flips: readonly ServerAppInclude[], only: boolean): MessageKey {
  if (!only || flips.length === 0) return "serverapps.review.apply"
  if (flips.every((x) => x.use)) return "serverapps.include.switchOn"
  return flips.some((x) => x.use) ? "serverapps.review.apply" : "serverapps.include.switchOff"
}

/** Everything a file would do, before anything is done. */
export function Review({
  check,
  plan,
  files,
  detail,
  edited,
  uses,
  old,
  moved,
  busy,
  onUse,
  onStart,
  onSettings,
  onFile,
  onDiscard,
}: {
  check: ServerAppCheck
  plan: ServerAppPlan
  files: ServerAppFiles
  detail?: ServerAppDetail
  /** There is something the server does not have yet */
  edited: boolean
  uses: Uses
  /** The look is not at these uses yet */
  old: boolean
  /** The file came to mean something else since it was looked at */
  moved: boolean
  busy: boolean
  /** Without it the parts are only shown */
  onUse?: (uses: Uses) => void
  onStart: (
    secrets: Record<string, string>,
    yes: boolean,
    machine: string,
    storage: StorageChoice,
    seat: string,
  ) => void
  onSettings?: () => void
  onFile?: () => void
  onDiscard?: () => void
}) {
  const tick = useId()
  const [agreedTo, setAgreedTo] = useState<string>()
  const agreed = agreedTo === plan.hash
  const [missed, setMissed] = useState(false)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [picked, setMachine] = useState<string>()
  const machine = check.places.find((p) => p.machine === picked)?.machine ?? firstPlace(check.places)
  const [onDisk, setDisk] = useState<string>()
  const [stored, setStorage] = useState<StorageChoice>()
  const storage = { ...firstStorage(check.storage), ...stored }
  const place = check.places.find((p) => p.machine === machine)
  const free = place?.room ?? check.room
  const { rooms, seat } = seatOf(check.seats, place, onDisk)
  const title = check.title || check.app
  const again = detail?.state === "removed"
  const installed = !again && Boolean(detail?.plan)
  const include = old ? withUses(check.include, uses) : check.include
  const flips = installed ? flipsOf(detail?.include ?? [], include) : []
  const all = installed ? plan.changes : []
  const changes = all.filter((c) => !isSaid(c, flips, check.checked === "checked"))
  const same = onlyKeeps(check, detail)
  const more = changes.some(needsTick)
  const unmet = unmetOf(include)
  const fallout = flips.some((x) => !x.use) && onUse ? falloutOf(include) : []
  const [lacking] = unmet
  const needsWord = installed ? more : plan.wishes.length > 0
  const asked = askedOf(check.secrets)
  const room = roomFor(plan.memory, free.memory)
  const blocked =
    lacking !== undefined ||
    old ||
    !storageFits(check.storage, storage) ||
    room === "full" ||
    room === "none" ||
    seat === undefined ||
    (place !== undefined && hard(place.problems) !== undefined)
  const waits = detail?.draft
  const theirs = waits?.hash === plan.hash || Object.keys(uses).length > 0
  const byAgent = !again && theirs && waits?.approved === 0 && waits.by.startsWith("token:")
  const start = () => {
    if (needsWord && !agreed) {
      setMissed(true)
      document.getElementById(tick)?.focus()
      return
    }
    onStart(secrets, needsWord ? agreed : all.some(needsTick), machine, storage, seat ?? "")
  }
  return (
    <form
      className="grid min-w-0 gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        if (!busy && !blocked) start()
      }}
    >
      <Lead title={installed ? t("serverapps.review.changeTitle", { title }) : t("serverapps.review.title", { title })}>
        {again ? (
          <p>{t("serverapps.review.againText")}</p>
        ) : installed ? (
          <p>{t(same && edited ? "serverapps.review.keepText" : "serverapps.review.restarts")}</p>
        ) : (
          <p>{t("serverapps.review.ready")}</p>
        )}
        {byAgent && <p className="text-foreground">{t("serverapps.review.byAgent")}</p>}
        {moved && (
          <p role="alert" className="text-foreground">
            {t("serverapps.review.moved")}
          </p>
        )}
      </Lead>
      {!installed && !again && check.says && <Says text={check.says} folded />}
      {check.known && <KnownPassword known={check.known} />}
      <Include
        include={include}
        title={t(installed || again ? "serverapps.include.here" : "serverapps.include.title")}
        sum={sumText(sumFor(plan.memory, check.include, include, "memory"), 0, free.memory)}
        onUse={onUse && ((id, on) => onUse({ [id]: on }))}
      />
      {flips.some((x) => x.use) && detail && <Know know={detail.know} />}
      {fallout.length > 0 && (
        <Notice
          title={unmet.map((x) => unmetText(include, x)).join(" ")}
          end={
            <Act onClick={() => onUse?.(Object.fromEntries(fallout.map((x) => [x.id, false])))}>
              {t("serverapps.include.offToo", { names: listed(fallout.map((x) => x.name)) })}
            </Act>
          }
        />
      )}
      {installed && (
        <Changes changes={changes}>{flips.length > 0 && <Flips flips={flips} include={include} />}</Changes>
      )}
      {detail && !again && waits && <OwnDiff app={detail.id} hash={waits.hash} fresh={!installed} />}
      <Wishes
        wishes={plan.wishes}
        label={needsWord ? t(installed ? "serverapps.review.allowChanges" : "serverapps.review.allow") : undefined}
        tick={tick}
        agreed={agreed}
        missed={missed}
        onAgreed={(on) => setAgreedTo(on ? plan.hash : undefined)}
      />
      {asked.length > 0 && (
        <section aria-label={t("serverapps.review.passwords")} className="grid min-w-0 gap-4">
          <h2 className="text-title font-medium">{t("serverapps.review.passwords")}</h2>
          {asked.map((s) => (
            <Field key={s.name} label={askText(s)} description={t("serverapps.review.passwordHint")}>
              <Input
                type="password"
                autoComplete="off"
                value={secrets[s.name] ?? ""}
                onChange={(e) => setSecrets({ ...secrets, [s.name]: e.target.value })}
              />
            </Field>
          ))}
        </section>
      )}
      <StorageChoiceForm storage={check.storage} title={title} value={storage} onValue={setStorage} />
      {check.places.length > 0 && <Places places={check.places} value={machine} onValue={setMachine} />}
      <SeatChoice rooms={rooms} seat={seat} onSeat={setDisk} />
      <Insides
        check={check}
        plan={plan}
        files={files}
        free={rooms.length > 0 ? { ...free, disk: 0 } : free}
        onLess={onSettings}
      />
      <div className="flex flex-wrap items-center gap-2">
        {lacking && (
          <Act variant="neutral" onClick={() => toNeeds(lacking)}>
            {t("serverapps.include.choose", { name: lacking.name })}
          </Act>
        )}
        {!lacking && (
          <Act
            type="submit"
            variant="neutral"
            loading={busy || old}
            disabled={blocked || asked.some((s) => !secrets[s.name]) || (same && !edited)}
          >
            {t(
              again
                ? "serverapps.review.again"
                : same && edited
                  ? "serverapps.review.keep"
                  : installed
                    ? pressOf(flips, changes.length === 0)
                    : "serverapps.review.install",
            )}
          </Act>
        )}
        {onSettings && <Act onClick={onSettings}>{t("serverapps.app.settings")}</Act>}
        {onFile && <Act onClick={onFile}>{t("serverapps.file.edit")}</Act>}
        {onDiscard && (
          <Act variant="danger-ghost" className="ms-2" onClick={onDiscard}>
            {t(installed ? "serverapps.review.refuse" : "serverapps.review.discard")}
          </Act>
        )}
      </div>
    </form>
  )
}
