import { useState } from "react"
import { statsErase, statsGet, statsSwitch, type StatsStatus } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { locale, t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { ago } from "../link-model"
import { Act, Ask, Flip, Group, PageRow, Row } from "./quiet"
import { saidWhen } from "./said"

function lastSent(s: StatsStatus, now: number): string {
  if (s.sentAt) return t("stats.state.last", { ago: ago(s.sentAt, now, locale) })
  if (s.on && s.firstAt * 1000 > now) return t("stats.state.quiet", { when: saidWhen(s.firstAt, now) })
  return t("stats.state.none")
}

function eraseHint(s: StatsStatus, now: number): string {
  if (s.off === "link") return t("stats.erase.link")
  if (s.erasing) return t("stats.erase.waiting")
  const done = s.erasedAt ? `${t("stats.erase.done", { ago: ago(s.erasedAt, now, locale) })}. ` : ""
  return done + t("stats.erase.hint")
}

function Rows({ s, now, reload }: { s: StatsStatus; now: number; reload: () => void }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const fixed = s.off === "server" || s.off === "link"
  const run = (go: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(() => go().then(reload)).then(() => setBusy(false))
  }
  return (
    <>
      <Flip
        label={t("stats.switch.label")}
        hint={
          fixed ? (
            t(`stats.state.${s.off === "link" ? "link" : "server"}`)
          ) : s.on ? (
            <>
              {t("stats.switch.hint")} {t("stats.switch.ifOff")}
            </>
          ) : (
            t("stats.switch.off")
          )
        }
        checked={s.on}
        disabled={fixed || busy}
        onChange={(on) => run(() => statsSwitch({ on }))}
      />
      <PageRow page="advanced/sent" hint={lastSent(s, now)} />
      <Row label={t("stats.erase.label")} hint={<span role="status">{eraseHint(s, now)}</span>}>
        <Act
          variant="danger-ghost"
          aria-label={t("stats.erase.label")}
          disabled={busy || s.erasing || s.off === "link"}
          onClick={() => setAsking(true)}
        >
          {t("stats.erase.confirm")}
        </Act>
      </Row>
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("stats.erase.question")}
        description={
          <>
            {t("stats.erase.explain")} {s.on && t("stats.erase.on")}
          </>
        }
        confirm={t("stats.erase.confirm")}
        onConfirm={() => {
          setAsking(false)
          run(() => statsErase())
        }}
      />
    </>
  )
}

/** Whether Popcan sends how it is used, what it sent, and the way to have that deleted. */
export function Statistics({ now }: { now: number }) {
  const q = useQuery("stats", () => statsGet(), 60_000)
  const broken = q.error instanceof ApiError && q.error.status === 503
  return (
    <Group title={t("settings.panel.link.receives.statistics.title")}>
      {broken ? (
        <Row label={t("stats.switch.label")} hint={t("stats.state.broken")} />
      ) : (
        <Loaded q={q}>{(s) => <Rows s={s} now={now} reload={q.reload} />}</Loaded>
      )}
    </Group>
  )
}
