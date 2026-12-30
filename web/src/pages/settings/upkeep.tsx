import { StatusLabel, type Status } from "@popcan/ui"
import { useMemo, useState } from "react"
import { upkeepRun, upkeepStatus, type ServiceJob, type ServiceTime, type ServiceTry } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { attempt, ErrorLine } from "../../lib/act"
import { bytes, clock } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { settingsPath } from "./map"
import { Act, Group, OpenRow, Row, SettingFlip, SettingPick } from "./quiet"
import { saidWhen } from "./said"
import {
  UPKEEP_DAYS,
  UPKEEP_HOURS,
  dayLabel,
  failedFirst,
  jobKey,
  noSpace,
  notDone,
  resultKey,
  runError,
  startTimes,
  statusLabel,
} from "./upkeep-model"

const DOT: Record<ServiceJob["status"], Status> = {
  done: "ok",
  nothing: "off",
  skipped: "off",
  failed: "error",
  late: "warn",
}

function jobName(job: string): string {
  const key = jobKey(job)
  return key ? t(key) : job
}

function JobRow({
  entry: { job, last },
  now,
  busy,
  onRun,
}: {
  entry: ServiceTry
  now: number
  busy: boolean
  onRun: () => void
}) {
  const name = jobName(job)
  if (!last) return <Row label={name} hint={t("settings.upkeep.never")} />
  const r = resultKey(last)
  const count = last.count ?? 0
  const bad = notDone(last)
  const word = (
    <StatusLabel status={bad && DOT[last.status] === "off" ? "warn" : DOT[last.status]}>
      {t(statusLabel[last.status])}
    </StatusLabel>
  )
  const said = r && t(r.key, r.bytes ? { size: bytes(count) } : { count })
  return (
    <Row
      label={name}
      hint={bad ? t("settings.upkeep.triedAt", { text: said ?? "", when: saidWhen(last.started, now) }) : said}
      value={bad ? word : undefined}
    >
      {!bad ? (
        word
      ) : noSpace(last) ? (
        <Act onClick={() => navigate(settingsPath("system/storage"))}>{t("settings.upkeep.freeSpace")}</Act>
      ) : (
        <Act aria-label={t("settings.upkeep.againOf", { name })} disabled={busy} onClick={onRun}>
          {t("common.action.retry")}
        </Act>
      )}
    </Row>
  )
}

function summary(st: ServiceTime, now: number): string {
  if (st.running) {
    if (st.holding) return t("settings.upkeep.holding")
    return st.job ? t("settings.upkeep.runningJob", { job: jobName(st.job) }) : t("settings.upkeep.running")
  }
  const next = t("settings.upkeep.nextAt", { when: nextWhen(st.nextStart, now) })
  if (!st.last) return `${t("settings.upkeep.last.empty")}. ${next}`
  const span = t(st.last.byOwner ? "settings.upkeep.spanByOwner" : "settings.upkeep.span", {
    start: saidWhen(st.last.started, now),
    end: clock(st.last.ended ?? st.last.started),
  })
  const how = st.failed > 0 ? t("settings.upkeep.notDone", { count: st.failed }) : t("settings.upkeep.allFine")
  return `${how} ${span} ${next}`
}

const nextWhen = (at: number, now: number) => {
  const day = 86_400_000
  const isTomorrow = new Date(now + day).toDateString() === new Date(at * 1000).toDateString()
  return isTomorrow ? t("settings.time.tomorrow", { time: clock(at) }) : saidWhen(at, now)
}

function Jobs({ now }: { now: number }) {
  const status = useQuery("settings-upkeep", () => upkeepStatus(), 15_000)
  const [asked, setAsked] = useState(false)
  const [refused, setRefused] = useState<string>()
  const busy = !status.data || status.data.running || asked
  const run = (job?: string) => {
    setAsked(true)
    setRefused(undefined)
    void attempt(async () => {
      try {
        await upkeepRun({ job })
      } catch (e) {
        if (needsReauth(e)) throw e
        setRefused(t(runError(e instanceof ApiError ? e.status : undefined)))
      }
    }).finally(() => {
      setAsked(false)
      status.reload()
    })
  }
  return (
    <Group
      title={t("settings.upkeep.last.label")}
      description={<span role="status">{status.data && summary(status.data, now)}</span>}
      action={
        <Act disabled={busy} onClick={() => run()}>
          {t(status.data?.running ? "settings.upkeep.button.running" : "settings.upkeep.run.button")}
        </Act>
      }
    >
      <ErrorLine text={refused} />
      <Loaded q={status}>
        {(st) =>
          failedFirst(st.jobs).map((e) => (
            <JobRow key={e.job} entry={e} now={now} busy={busy} onRun={() => run(e.job)} />
          ))
        }
      </Loaded>
    </Group>
  )
}

export function Upkeep({ s, now }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.upkeep.note") }), []))
  return (
    <>
      <Jobs now={now} />
      <Group title={t("settings.upkeep.when.title")}>
        <SettingPick
          s={s}
          k="upkeep.every"
          label={t("settings.upkeep.every.label")}
          options={[
            ["daily", t("settings.upkeep.every.daily")],
            ["weekly", t("settings.upkeep.every.weekly")],
          ]}
        />
        {s.get("upkeep.every") === "weekly" && (
          <SettingPick
            s={s}
            k="upkeep.day"
            label={t("settings.upkeep.day.label")}
            options={UPKEEP_DAYS.map((d) => [d, t(dayLabel[d])] as const)}
          />
        )}
        <SettingPick
          s={s}
          k="upkeep.start"
          label={t("settings.upkeep.start.label")}
          hint={t("settings.upkeep.start.description")}
          options={startTimes(s.get("upkeep.start")).map((v) => [v, v] as const)}
        />
        <SettingPick
          s={s}
          k="upkeep.hours"
          label={t("settings.upkeep.hours.label")}
          options={UPKEEP_HOURS.map((h) => [String(h), t("settings.upkeep.hours.value", { count: h })] as const)}
        />
      </Group>
      <Group title={t("settings.upkeep.what.title")}>
        <SettingFlip
          s={s}
          k="upkeep.phoneImage"
          label={t("settings.upkeep.phoneImage.label")}
          hint={t("settings.upkeep.phoneImage.description")}
        />
        <SettingFlip
          s={s}
          k="upkeep.machines"
          label={t("settings.upkeep.machines.label")}
          hint={t("settings.upkeep.machines.description")}
        />
        <OpenRow label={t("settings.upkeep.appsRow")} hint={t("settings.upkeep.appsHint")} href="/apps/updates" />
      </Group>
    </>
  )
}
