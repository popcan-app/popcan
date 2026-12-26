import { Checkbox, CodeHighlight, Field, Input, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useId, useState } from "react"
import type { ServerAppCheck, ServerAppDetail, ServerAppFiles, ServerAppPlace, ServerAppPlan } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { hard } from "../machines/model"
import { Act, Group, Row } from "../settings/quiet"
import { Lead, Notice } from "./bits"
import { Notes } from "./file"
import { changeText, firstPlace, linesOf, partMemory, placeText, roomFor, wishText } from "./model"
import { AREA_PATH } from "./paths"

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

function Address({ check }: { check: ServerAppCheck }) {
  const settings = useSettings()
  const local = location.hostname === "localhost"
  const missing = check.web && settings.ready && settings.get(APPS_ORIGIN) === "" && !local
  return (
    <Row
      label={t("serverapps.review.address")}
      hint={
        !check.web
          ? t("serverapps.review.addressNone")
          : missing
            ? t("serverapps.review.addressMissing")
            : t("serverapps.review.addressIs", { name: check.web.name || check.app })
      }
    >
      {missing && <Act onClick={() => navigate(AREA_PATH)}>{t("serverapps.review.addressSet")}</Act>}
    </Row>
  )
}

function Places({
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

/** Everything a file would do, before anything is done. */
export function Review({
  check,
  plan,
  files,
  detail,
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
  /** The file came to mean something else since it was looked at */
  moved: boolean
  busy: boolean
  onStart: (secrets: Record<string, string>, yes: boolean, machine: string) => void
  onSettings?: () => void
  onFile?: () => void
  onDiscard?: () => void
}) {
  const tick = useId()
  const [agreed, setAgreed] = useState(false)
  const [missed, setMissed] = useState(false)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const [machine, setMachine] = useState(() => firstPlace(check.places))
  const place = check.places.find((p) => p.machine === machine)
  const free = place?.room ?? check.room
  const title = check.title || check.app
  const again = detail?.state === "removed"
  const installed = !again && Boolean(detail?.plan)
  const changes = installed ? plan.changes : []
  const more = changes.some((c) => c.weight === "more")
  const needsWord = installed ? more : plan.wishes.length > 0
  const asked = check.secrets.filter((s) => s.ask !== "" && !s.given)
  const made = check.secrets.some((s) => s.ask === "")
  const room = roomFor(plan.memory, free.memory)
  const blocked = room === "full" || room === "none" || (place !== undefined && hard(place.problems) !== undefined)
  const waits = detail?.draft
  const byAgent = !again && waits?.hash === plan.hash && waits.approved === 0 && waits.by.startsWith("token:")
  const answers = Object.entries(files.answers ?? {})
    .map(([name, value]) => `${name}=${value}`)
    .join("\n")
  const start = () => {
    if (needsWord && !agreed) {
      setMissed(true)
      document.getElementById(tick)?.focus()
      return
    }
    onStart(secrets, needsWord && agreed, machine)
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
          <p>{t("serverapps.review.restarts")}</p>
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
      {installed && (
        <section aria-label={t("serverapps.review.changes")} className="grid min-w-0 gap-2">
          <h2 className="text-title font-medium">{t("serverapps.review.changes")}</h2>
          {changes.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("serverapps.review.noChanges")}</p>
          ) : (
            <ul className="grid gap-2 text-sm">
              {changes.map((c) => (
                <li key={`${c.what}:${c.service}:${c.subject}`} className="[overflow-wrap:anywhere]">
                  {changeText(c)}
                  {c.weight !== "same" && (
                    <span className={c.weight === "more" ? "ms-2 text-warn" : "ms-2 text-muted-foreground"}>
                      {t(c.weight === "more" ? "serverapps.change.more" : "serverapps.change.less")}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      {(plan.wishes.length > 0 || needsWord) && (
        <section aria-label={t("serverapps.review.wishes")} className="grid min-w-0 gap-3 border-s-2 border-warn ps-4">
          {plan.wishes.length > 0 && (
            <>
              <h2 className="text-title font-medium">{t("serverapps.review.wishes")}</h2>
              <p className="text-sm text-muted-foreground">{t("serverapps.review.wishesHint")}</p>
              <ul className="grid list-disc gap-1.5 ps-5 text-sm">
                {plan.wishes.map((w) => (
                  <li key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
                    {wishText(w)}
                  </li>
                ))}
              </ul>
            </>
          )}
          {needsWord && (
            <>
              <label htmlFor={tick} className="flex min-h-8 items-center gap-2.5 text-sm font-medium max-md:min-h-11">
                <Checkbox
                  id={tick}
                  checked={agreed}
                  aria-invalid={missed && !agreed}
                  onCheckedChange={(on) => setAgreed(on === true)}
                />
                {t(installed ? "serverapps.review.allowChanges" : "serverapps.review.allow")}
              </label>
              <ErrorLine text={missed && !agreed ? t("serverapps.review.allowFirst") : undefined} />
            </>
          )}
        </section>
      )}
      {asked.length > 0 && (
        <section aria-label={t("serverapps.review.passwords")} className="grid min-w-0 gap-4">
          <h2 className="text-title font-medium">{t("serverapps.review.passwords")}</h2>
          {asked.map((s) => (
            <Field key={s.name} label={s.ask || s.name} description={t("serverapps.review.passwordHint")}>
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
      {check.places.length > 0 && <Places places={check.places} value={machine} onValue={setMachine} />}
      <Group title={t("serverapps.review.parts")}>
        {check.parts.map((p) => (
          <Row key={p.name} label={p.name} hint={<bdi dir="ltr">{p.image}</bdi>} value={partMemory(p)} />
        ))}
        <Memory plan={plan} free={free.memory} onLess={onSettings} />
        {free.disk > 1 && <Row label={t("serverapps.review.disk")} value={bytes(free.disk)} />}
        <Address check={check} />
        {made && <Row label={t("serverapps.review.passwords")} hint={t("serverapps.review.passwordsMade")} />}
      </Group>
      <div className="grid min-w-0 gap-1">
        <Notes title={t("serverapps.notes.dropped")} lines={linesOf(check, "dropped")} />
        <Notes title={t("serverapps.notes.said")} lines={linesOf(check, "said")} />
        <details className="min-w-0">
          <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
            {t("serverapps.file.title")}
          </summary>
          {[files.compose, files.override ?? "", answers]
            .filter((text) => text.trim() !== "")
            .map((text) => (
              <pre
                key={text}
                dir="ltr"
                translate="no"
                className="my-2 max-h-96 min-w-0 overflow-auto rounded-lg bg-hover p-3 text-xs [scrollbar-width:thin]"
              >
                <CodeHighlight code={text} language="yaml" />
              </pre>
            ))}
        </details>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Act
          type="submit"
          variant="neutral"
          loading={busy}
          disabled={
            blocked || asked.some((s) => !secrets[s.name]) || (installed && changes.length === 0 && !detail?.asks)
          }
        >
          {t(again ? "serverapps.review.again" : installed ? "serverapps.review.apply" : "serverapps.review.install")}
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
