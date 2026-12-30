import { Field, Input, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useId, useState } from "react"
import type {
  ServerAppCheck,
  ServerAppDetail,
  ServerAppFiles,
  ServerAppPlace,
  ServerAppPlan,
  ServerAppRoom,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { bytes } from "../../lib/format"
import { hard } from "../machines/model"
import { Act, Group, Row } from "../settings/quiet"
import { Lead, Notice } from "./bits"
import { Changes, Wishes } from "./changes"
import { FileText } from "./file"
import { KnownPassword } from "./known"
import { onlyKeeps } from "./install"
import { Notes } from "./notes"
import { askedOf, askText, firstPlace, linesOf, needsTick, partMemory, placeText, roomFor } from "./model"
import { Opens } from "./opens"
import { OwnDiff } from "./own-diff"
import { Says } from "./card"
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

/** Everything a file would do, before anything is done. */
export function Review({
  check,
  plan,
  files,
  detail,
  edited,
  moved,
  busy,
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
  /** The file came to mean something else since it was looked at */
  moved: boolean
  busy: boolean
  onStart: (secrets: Record<string, string>, yes: boolean, machine: string, storage: StorageChoice) => void
  onSettings?: () => void
  onFile?: () => void
  onDiscard?: () => void
}) {
  const tick = useId()
  const [agreed, setAgreed] = useState(false)
  const [missed, setMissed] = useState(false)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [machine, setMachine] = useState(() => firstPlace(check.places))
  const [storage, setStorage] = useState(() => firstStorage(check.storage))
  const place = check.places.find((p) => p.machine === machine)
  const free = place?.room ?? check.room
  const title = check.title || check.app
  const again = detail?.state === "removed"
  const installed = !again && Boolean(detail?.plan)
  const changes = installed ? plan.changes : []
  const same = onlyKeeps(check, detail)
  const more = changes.some(needsTick)
  const needsWord = installed ? more : plan.wishes.length > 0
  const asked = askedOf(check.secrets)
  const room = roomFor(plan.memory, free.memory)
  const blocked =
    !storageFits(check.storage, storage) ||
    room === "full" ||
    room === "none" ||
    (place !== undefined && hard(place.problems) !== undefined)
  const waits = detail?.draft
  const byAgent = !again && waits?.hash === plan.hash && waits.approved === 0 && waits.by.startsWith("token:")
  const start = () => {
    if (needsWord && !agreed) {
      setMissed(true)
      document.getElementById(tick)?.focus()
      return
    }
    onStart(secrets, needsWord && agreed, machine, storage)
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
      {installed && <Changes changes={changes} />}
      {detail && !again && waits && <OwnDiff app={detail.id} hash={waits.hash} fresh={!installed} />}
      <Wishes
        wishes={plan.wishes}
        label={needsWord ? t(installed ? "serverapps.review.allowChanges" : "serverapps.review.allow") : undefined}
        tick={tick}
        agreed={agreed}
        missed={missed}
        onAgreed={setAgreed}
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
      <Insides check={check} plan={plan} files={files} free={free} onLess={onSettings} />
      <div className="flex flex-wrap items-center gap-2">
        <Act
          type="submit"
          variant="neutral"
          loading={busy}
          disabled={blocked || asked.some((s) => !secrets[s.name]) || (same && !edited)}
        >
          {t(
            again
              ? "serverapps.review.again"
              : same && edited
                ? "serverapps.review.keep"
                : installed
                  ? "serverapps.review.apply"
                  : "serverapps.review.install",
          )}
        </Act>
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
