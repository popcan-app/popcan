import { Input, SettingsSelect, Switch } from "@popcan/ui"
import type { ReactNode } from "react"
import type { BackupItem, BackupKey, BackupStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes, shortDate } from "../../lib/format"
import { dailyAt, dailySpec, type Settings } from "../../lib/settings"
import { contentId, contentName, contentReason } from "../backups-model"
import { Act, Command, Dlg, momentOf, Note, Pair, RESTART, Row, Rows } from "./bits"

export const DAILY = "0 18 * * *"
const KEEP = ["3", "7", "14", "30", "90"]
const KEEP_PHONE = ["1", "2", "3", "5", "7", "14", "30"]

const pick =
  "-me-2 border-transparent bg-transparent text-muted-foreground shadow-none inset-ring-0 hover:bg-hover hover:text-foreground max-md:min-h-11"

const choices = (all: readonly string[], now: string) => (now && !all.includes(now) ? [now, ...all] : all)

export function planOf(st: BackupStatus): string {
  const keep = String(st.keep)
  const time = dailyAt(st.schedule)
  if (!st.scheduleValid) return t("backups.plan.off", { keep })
  return time ? t("backups.plan.on", { time, keep }) : t("backups.plan.own", { keep })
}

export function PlanDialog({
  st,
  s,
  onChanged,
  onClose,
}: {
  st: BackupStatus
  s: Settings
  onChanged: () => void
  onClose: () => void
}) {
  const put = (key: string, value: string) => void attempt(() => s.put(key, value).then(onChanged))
  const on = st.scheduleValid
  const time = dailyAt(st.schedule)
  const keep = s.get("backups.keep")
  const keepPhone = s.get("backups.keepPhone")
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.plan.title")}
      footer={
        <Act variant="neutral" onClick={onClose}>
          {t("common.action.done")}
        </Act>
      }
    >
      <Rows>
        <Row label={t("backups.plan.daily")} hint={on ? undefined : t("backups.plan.dailyOff")}>
          <Switch
            className="max-md:before:-inset-3.5"
            aria-label={t("backups.plan.daily")}
            checked={on}
            onCheckedChange={(next) => put("backups.schedule", next ? DAILY : "off")}
          />
        </Row>
        {on ? (
          <Row label={t("backups.plan.at")} hint={t("backups.plan.atHint")}>
            {time ? (
              <Input
                key={time}
                type="time"
                aria-label={t("backups.plan.atLabel")}
                className="w-28 tabular-nums max-md:min-h-11"
                defaultValue={time}
                onBlur={(e) => {
                  const spec = dailySpec(e.currentTarget.value)
                  if (spec && spec !== st.schedule) put("backups.schedule", spec)
                }}
              />
            ) : (
              <code className="font-mono text-xs">{st.schedule}</code>
            )}
          </Row>
        ) : null}
        <Row label={t("backups.plan.keep")} hint={t("backups.plan.keepHint")}>
          <SettingsSelect
            label={t("backups.plan.keepLabel")}
            className={pick}
            options={choices(KEEP, keep)}
            value={keep}
            onValueChange={(v) => put("backups.keep", v)}
          />
        </Row>
        {st.devicesReady ? (
          <>
            <Row label={t("backups.plan.before")} hint={t("backups.plan.beforeHint")}>
              <Switch
                className="max-md:before:-inset-3.5"
                aria-label={t("backups.plan.before")}
                checked={s.get("backups.beforeUpdates") === "true"}
                onCheckedChange={(next) => put("backups.beforeUpdates", next ? "true" : "false")}
              />
            </Row>
            <Row label={t("backups.plan.keepPhone")} hint={t("backups.plan.keepPhoneHint")}>
              <SettingsSelect
                label={t("backups.plan.keepPhoneLabel")}
                className={pick}
                options={choices(KEEP_PHONE, keepPhone)}
                value={keepPhone}
                onValueChange={(v) => put("backups.keepPhone", v)}
              />
            </Row>
          </>
        ) : null}
      </Rows>
    </Dlg>
  )
}

const Half = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="grid content-start gap-3">
    <h3 className="text-sm font-medium">{title}</h3>
    {children}
  </section>
)

function sizeText(of: BackupItem, keys: readonly BackupKey[]): string {
  const key = keys.find((k) => k.id === of.keyId)
  const size = bytes(of.size)
  return key?.created
    ? t("backups.contents.sizeKey", { size, date: shortDate(key.created) })
    : t("backups.contents.size", { size })
}

export function ContentsDialog({
  of,
  newest,
  keys,
  now,
  onClose,
}: {
  of?: BackupItem
  /** The newest backup whose skills asked for something, for what every backup holds. */
  newest?: BackupItem
  keys: readonly BackupKey[]
  now: number
  onClose: () => void
}) {
  const from = of ?? newest
  return (
    <Dlg
      size="lg"
      onClose={onClose}
      title={of ? t("backups.contents.of", { time: momentOf(of.created, now) }) : t("backups.contents.title")}
      description={of ? sizeText(of, keys) : undefined}
    >
      <div className="grid grid-cols-2 gap-x-10 gap-y-6 max-md:grid-cols-1">
        <Half title={t(of ? "backups.contents.in" : "backups.contents.every")}>
          <Pair
            items={[
              [t("backups.contents.data"), t("backups.contents.dataText")],
              [t("backups.contents.stash"), t("backups.contents.stashText")],
              [t("backups.contents.skills"), t("backups.contents.skillsText")],
              [t("backups.contents.pictures"), t("backups.contents.picturesText")],
            ]}
          />
        </Half>
        <Half title={t("backups.contents.out")}>
          <Pair
            items={[
              [t("backups.contents.noPhone"), t("backups.contents.noPhoneText")],
              [t("backups.contents.noSound"), t("backups.contents.noSoundText")],
              [t("backups.contents.noFiles"), t("backups.contents.noFilesText")],
              [t("backups.contents.noKey"), t("backups.contents.noKeyText")],
            ]}
          />
        </Half>
      </div>
      {from && from.contents.length > 0 ? (
        <div className="grid gap-3">
          <div className="grid gap-0.5">
            <h3 className="text-sm font-medium">{t("backups.contents.asked")}</h3>
            {of ? null : <Note>{t("backups.contents.askedNote", { time: momentOf(from.created, now) })}</Note>}
          </div>
          <Rows>
            {from.contents.map((c) => (
              <Row
                key={contentId(c)}
                label={<bdi>{contentName(c)}</bdi>}
                hint={
                  c.missing ? (
                    <span className="text-warn">
                      {t("backups.contents.left", { why: t(`backups.contents.missing.${contentReason(c.missing)}`) })}
                    </span>
                  ) : (
                    t(`backups.contents.kind.${c.kind}`)
                  )
                }
                value={c.missing ? undefined : bytes(c.bytes)}
              />
            ))}
          </Rows>
        </div>
      ) : null}
    </Dlg>
  )
}

export function MoveDialog({ onKey, onClose }: { onKey: () => void; onClose: () => void }) {
  const steps: [string, ReactNode][] = [
    [t("backups.move.key"), t("backups.move.keyText")],
    [t("backups.move.get"), t("backups.move.getText")],
    [t("backups.move.put"), t("backups.move.putText")],
    [
      t("backups.move.restart"),
      <div key="restart" className="grid gap-2 pb-1">
        {t("backups.move.restartText")}
        <Command text={RESTART} />
      </div>,
    ],
    [t("backups.move.restore"), t("backups.move.restoreText")],
  ]
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.move.title")}
      footer={
        <>
          <Act onClick={onKey}>{t("backups.move.show")}</Act>
          <Act variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Act>
        </>
      }
    >
      <ol className="grid gap-5">
        {steps.map(([title, text], i) => (
          <li key={title} className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-x-2">
            <span aria-hidden className="text-base text-muted-foreground tabular-nums">
              {i + 1}
            </span>
            <div className="grid min-w-0 gap-0.5">
              <span className="text-base font-medium">{title}</span>
              <div className="text-sm text-muted-foreground">{text}</div>
            </div>
          </li>
        ))}
      </ol>
      <Note>{t("backups.move.phone")}</Note>
    </Dlg>
  )
}
