import { useState } from "react"
import { machinesCheck, type MachineCheck, type MachineServerDetail } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import type { BodyProps } from "../settings/body"
import { doctorName } from "../settings/doctor"
import { Act, Group, Quiet, Row } from "../settings/quiet"
import { Headline, Mark, useServer, useServerHead } from "./bits"
import { checksHead, hard, problemText, said, slowLine, speedText } from "./model"

const MARK = { ok: "ok", warn: "warn", fail: "error" } as const

const checkName = (c: MachineCheck) => (c.id === "line" ? t("machines.checks.line.label") : doctorName(c.id))

function Phone({ m }: { m: MachineServerDetail }) {
  const no = hard(m.problems)
  const state = no ? "no" : m.problems.length > 0 ? "careful" : "yes"
  return (
    <Row
      label={t("machines.checks.phone.label")}
      hint={m.problems.length > 0 ? m.problems.map(problemText).join(". ") : t("machines.checks.phone.yes")}
    >
      <Mark status={no ? "error" : m.problems.length > 0 ? "warn" : "ok"}>{t(`machines.checks.state.${state}`)}</Mark>
    </Row>
  )
}

export function Checks({ item = "", now }: BodyProps) {
  const { q, instead } = useServer(item)
  const [busy, setBusy] = useState(false)
  const m = q.data
  useServerHead(m?.name, m?.id)
  if (instead || !m) return instead
  const away = m.state === "away"
  const blocked = !away && m.way === "panel"
  const look = () => {
    setBusy(true)
    void attempt(() => said(() => machinesCheck({ machine: m.id }))).then(() => {
      setBusy(false)
      q.reload()
    })
  }
  return (
    <>
      <Headline {...checksHead(m, now)}>
        <Act variant="neutral" loading={busy} onClick={look}>
          {t("machines.checks.again")}
        </Act>
      </Headline>
      <Group title={t("machines.checks.title")}>
        <Row label={t("machines.checks.answers.label")}>
          <Mark status={away ? "error" : "ok"}>
            {t(away ? "machines.checks.answers.no" : "machines.checks.answers.yes")}
          </Mark>
        </Row>
        {!m.main && (
          <Row label={t("machines.way.label")} hint={t(`machines.way.${away ? "none" : m.way}`)}>
            <Mark status={away ? "error" : blocked ? "warn" : "ok"}>
              {t(away ? "machines.way.none" : blocked ? "machines.way.state.slower" : "machines.way.state.good")}
            </Mark>
          </Row>
        )}
        {m.speed > 0 && (
          <Row
            label={t("machines.checks.speed.label")}
            hint={slowLine(m.speed) ? t("machines.checks.speed.slow") : undefined}
            value={speedText(m.speed)}
          />
        )}
        <Phone m={m} />
      </Group>
      {blocked && (
        <Group title={t("machines.checks.do.title")}>
          <ol className="grid list-decimal gap-2.5 py-3 ps-5 text-sm">
            <li>{t("machines.checks.do.open")}</li>
            <li>{t("machines.checks.do.allow")}</li>
            <li>{t("machines.checks.do.again")}</li>
          </ol>
        </Group>
      )}
      {m.checks.length > 0 ? (
        <Group title={t("machines.checks.details")}>
          {m.checks.map((c) => (
            <Row key={c.id} label={checkName(c)} hint={c.detail && <bdi>{c.detail}</bdi>}>
              <Mark status={MARK[c.status]}>{t(`settings.panel.doctor.status.${c.status}`)}</Mark>
            </Row>
          ))}
        </Group>
      ) : (
        <Quiet>{t("machines.checks.none")}</Quiet>
      )}
    </>
  )
}
