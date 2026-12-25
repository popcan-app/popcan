import { Button, SettingsGroup, SettingsNote, SettingsRow, Tag } from "@popcan/ui"
import { Moon, Play } from "lucide-react"
import { useState } from "react"
import { upkeepRun, upkeepStatus, type ServiceJob } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { bytes, dateTime } from "../../lib/format"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { Choice, Toggle } from "./parts"
import {
  UPKEEP_DAYS,
  UPKEEP_HOURS,
  dayLabel,
  jobKey,
  resultKey,
  runError,
  startTimes,
  statusLabel,
  statusTone,
} from "./upkeep-model"

function jobName(job: string): string {
  const key = jobKey(job)
  return key ? t(key) : job
}

function JobRow({ e }: { e: ServiceJob }) {
  const r = resultKey(e)
  const count = e.count ?? 0
  return (
    <SettingsRow
      label={jobName(e.job)}
      description={r ? t(r.key, r.bytes ? { size: bytes(count) } : { count }) : undefined}
    >
      <Tag size="sm" tone={statusTone(e.status)}>
        {t(statusLabel[e.status])}
      </Tag>
    </SettingsRow>
  )
}

function Status() {
  const status = useQuery("settings-upkeep", () => upkeepStatus(), 15_000)
  const [asked, setAsked] = useState(false)
  const [refused, setRefused] = useState<MessageKey>()
  const st = status.data
  const running = st?.running ?? false
  const last = st?.last
  return (
    <SettingsGroup title={t("settings.upkeep.status.title")}>
      <SettingsRow
        icon={<Moon />}
        label={t("settings.upkeep.next.label")}
        description={
          running ? (
            st?.holding ? (
              t("settings.upkeep.holding")
            ) : st?.job ? (
              t("settings.upkeep.runningJob", { job: jobName(st.job) })
            ) : (
              t("settings.upkeep.running")
            )
          ) : st ? (
            <span className="tabular-nums">
              {t("settings.upkeep.next.value", { start: dateTime(st.nextStart), end: dateTime(st.nextEnd) })}
            </span>
          ) : undefined
        }
      />
      <SettingsRow
        label={t("settings.upkeep.run.label")}
        description={
          refused ? (
            <span role="alert" className="text-danger">
              {t(refused)}
            </span>
          ) : (
            t("settings.upkeep.run.description")
          )
        }
      >
        <Button
          size="sm"
          disabled={!st || running || asked}
          onClick={() => {
            setAsked(true)
            setRefused(undefined)
            upkeepRun({})
              .catch((e: unknown) => setRefused(runError(e instanceof ApiError ? e.status : undefined)))
              .finally(() => {
                setAsked(false)
                status.reload()
              })
          }}
        >
          <Play aria-hidden />
          {t("settings.upkeep.run.button")}
        </Button>
      </SettingsRow>
      <SettingsRow
        label={t("settings.upkeep.last.label")}
        description={
          last ? (
            <span className="tabular-nums">
              {dateTime(last.started)}
              {last.byOwner ? ` · ${t("settings.upkeep.last.byOwner")}` : ""}
            </span>
          ) : (
            t("settings.upkeep.last.empty")
          )
        }
      />
      {last?.entries.map((e) => (
        <JobRow key={e.job} e={e} />
      ))}
    </SettingsGroup>
  )
}

export function Upkeep({ s }: { s: Settings }) {
  const weekly = s.get("upkeep.every") === "weekly"
  return (
    <>
      <SettingsNote icon={<Moon />}>{t("settings.upkeep.note")}</SettingsNote>
      <SettingsGroup title={t("settings.upkeep.when.title")}>
        <SettingsRow label={t("settings.upkeep.every.label")}>
          <Choice
            s={s}
            k="upkeep.every"
            label={t("settings.upkeep.every.label")}
            options={[
              ["daily", t("settings.upkeep.every.daily")],
              ["weekly", t("settings.upkeep.every.weekly")],
            ]}
          />
        </SettingsRow>
        {weekly ? (
          <SettingsRow label={t("settings.upkeep.day.label")}>
            <Choice
              s={s}
              k="upkeep.day"
              label={t("settings.upkeep.day.label")}
              options={UPKEEP_DAYS.map((d) => [d, t(dayLabel[d])] as const)}
            />
          </SettingsRow>
        ) : null}
        <SettingsRow label={t("settings.upkeep.start.label")} description={t("settings.upkeep.start.description")}>
          <Choice
            s={s}
            k="upkeep.start"
            label={t("settings.upkeep.start.label")}
            options={startTimes(s.get("upkeep.start")).map((v) => [v, v] as const)}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.upkeep.hours.label")}>
          <Choice
            s={s}
            k="upkeep.hours"
            label={t("settings.upkeep.hours.label")}
            options={UPKEEP_HOURS.map((h) => [String(h), t("settings.upkeep.hours.value", { count: h })] as const)}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.upkeep.what.title")}>
        <SettingsRow
          label={t("settings.upkeep.phoneImage.label")}
          description={t("settings.upkeep.phoneImage.description")}
        >
          <Toggle s={s} k="upkeep.phoneImage" label={t("settings.upkeep.phoneImage.label")} />
        </SettingsRow>
      </SettingsGroup>
      <Status />
    </>
  )
}
