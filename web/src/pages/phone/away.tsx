import { Callout } from "@popcan/ui"
import { machinesUses, type Device } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { phoneLine } from "../apps-model"
import { Headline, Mark, useServers } from "../machines/bits"
import { awayText, awayTitle, comesBack, type Away } from "../machines/model"
import { lostPath, serverPath, SERVERS } from "../machines/paths"
import { Act, Group, Quiet, Row } from "../settings/quiet"
import type { PhoneProps } from "./parts"

const LOOK_MS = 30_000

export const awayPath = (a: Pick<Away, "machine">): string => (a.machine ? serverPath(a.machine) : SERVERS)

export function useServerName(machine: string | undefined): string | undefined {
  const list = useServers(machine !== undefined).data
  return list?.find((m) => m.id === machine)?.name
}

function useSaid(away: Away) {
  const name = useServerName(away.machine)
  return { title: awayTitle(away), text: awayText(away, name, useNow(LOOK_MS)) }
}

const updateGoesOn = ({ away, work, download }: Device): boolean =>
  comesBack(away) && (work?.kind === "update" || download?.update === true)

/** In place of the screens: what is known of the phone while its server does not answer. */
export function PhoneAway({ away, device, overview }: { away: Away } & Pick<PhoneProps, "device" | "overview">) {
  const { machine } = away
  const said = useSaid(away)
  const uses = useQuery(
    `machine-uses:${machine ?? ""}`,
    () => (machine ? machinesUses({ machine }) : Promise.resolve([])),
    machine ? LOOK_MS : 0,
  ).data
  const tasks = uses?.filter((u) => u.kind === "task") ?? []
  const wait = t("machines.phone.away.wait")
  return (
    <>
      <Headline {...said} status={away.code === "line" ? "error" : "warn"}>
        <Act variant="neutral" onClick={() => navigate(awayPath(away))}>
          {t("machines.phone.away.look")}
        </Act>
        {machine && away.code === "line" && (
          <Act onClick={() => navigate(lostPath(machine))}>{t("machines.phone.away.lost")}</Act>
        )}
      </Headline>
      {updateGoesOn(device) && <Quiet>{t("machines.phone.away.update")}</Quiet>}
      <Group title={t("machines.phone.away.last.title")}>
        <Row label={phoneLine(overview.phone)} hint={t("machines.phone.away.last.text")} />
      </Group>
      <Group title={t("machines.phone.away.meanwhile")}>
        <Row label={t("machines.phone.away.calls.label")} hint={t("machines.phone.away.calls.text")}>
          <Mark status="ok">{t("machines.phone.away.calls.state")}</Mark>
        </Row>
        <Row label={t("machines.phone.away.notes.label")} hint={t("machines.phone.away.notes.text")}>
          <Mark status="off">{wait}</Mark>
        </Row>
        {tasks.length > 0 && (
          <Row
            label={t("machines.phone.away.tasks.label", { count: tasks.length })}
            hint={tasks.map((u) => u.title || u.id).join(", ")}
          >
            <Mark status="off">{wait}</Mark>
          </Row>
        )}
      </Group>
    </>
  )
}

/** Above the other pages of the phone, which show what was known last. */
export function AwayBar({ device }: { device: Device & { away: Away } }) {
  const { away } = device
  const said = useSaid(away)
  return (
    <div className="px-5 pt-5 max-md:px-4">
      <Callout
        tone={away.code === "line" ? "danger" : "warn"}
        role="status"
        title={said.title}
        actions={<Act onClick={() => navigate(awayPath(away))}>{t("machines.phone.away.look")}</Act>}
      >
        {said.text}
        {updateGoesOn(device) && <p className="mt-1">{t("machines.phone.away.update")}</p>}
      </Callout>
    </div>
  )
}
