import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import { serverAppsMove, serverAppsTargets, type ServerAppDetail, type ServerAppTarget } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { hard } from "../machines/model"
import { lasting, tooLong } from "../machines/move-model"
import { ADD_SERVER } from "../machines/paths"
import { Act, Group, Quiet, Row } from "../settings/quiet"
import { Lead, Notice, tried } from "./bits"
import { Read } from "./failed"
import { firstPlace, placeText, works } from "./model"
import { serverAppPath } from "./paths"

function Facts({ target, from }: { target: ServerAppTarget; from: string }) {
  const long = tooLong(target)
  const unknown = t("serverapps.move.unknown")
  return (
    <>
      <Group title={t("serverapps.move.facts")}>
        <Row label={t("serverapps.move.bytes")} value={target.bytes > 0 ? bytes(target.bytes) : unknown} />
        <Row label={t("serverapps.move.time")} value={target.seconds > 0 ? lasting(target.seconds) : unknown} />
        <Row
          label={t("serverapps.move.pause")}
          value={target.pause > 0 ? lasting(target.pause) : t("serverapps.move.pauseUnknown")}
        />
      </Group>
      {long && (
        <Notice title={t(`serverapps.move.${long}.title`)}>
          {t(`serverapps.move.${long}.text`, { time: lasting(long === "slow" ? target.seconds : target.pause) })}
        </Notice>
      )}
      {target.shared.length > 0 && (
        <Quiet>
          {target.shared.includes(".")
            ? t("serverapps.move.sharedAll", { name: from })
            : t("serverapps.move.shared", { folders: target.shared.join(", "), name: from })}
        </Quiet>
      )}
      <Quiet>
        {t("serverapps.move.keep", { name: from })} {t("serverapps.move.tries")}
      </Quiet>
    </>
  )
}

function Choose({
  detail,
  targets,
  reload,
}: {
  detail: ServerAppDetail
  targets: readonly ServerAppTarget[]
  reload: () => void
}) {
  const others = targets.filter((x) => !x.here)
  const [picked, setPicked] = useState<string>()
  const [busy, setBusy] = useState(false)
  const value = picked ?? firstPlace(others)
  const target = others.find((x) => x.machine === value && !hard(x.problems))
  const from = targets.find((x) => x.here)?.name ?? detail.server ?? t("machines.unnamed")
  const label = t("serverapps.move.label")
  const move = () => {
    setBusy(true)
    void tried(async () => {
      await serverAppsMove({ app: detail.id }, { machine: value })
      reload()
      navigate(serverAppPath(detail.id), true)
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Lead title={t("serverapps.move.title", { title: detail.title || detail.id })}>
        <p>
          {t(others.every((x) => hard(x.problems)) ? "serverapps.move.none" : "serverapps.move.text", { name: from })}
        </p>
      </Lead>
      {others.length > 0 && (
        <RadioGroup variant="card" aria-label={label} value={value} onValueChange={setPicked}>
          {others.map((x) => (
            <RadioGroupItem
              key={x.machine}
              value={x.machine}
              disabled={hard(x.problems) !== undefined}
              label={<bdi>{x.name}</bdi>}
              description={placeText(x)}
            />
          ))}
        </RadioGroup>
      )}
      {target && <Facts target={target} from={from} />}
      <div className="flex flex-wrap items-center gap-2">
        {target ? (
          <Act variant="neutral" loading={busy} disabled={works(detail.job)} onClick={move}>
            {t("serverapps.move.do")}
          </Act>
        ) : (
          <Act variant="neutral" onClick={() => navigate(ADD_SERVER)}>
            {t("machines.list.add")}
          </Act>
        )}
        <Act onClick={() => navigate(serverAppPath(detail.id))}>{t("common.action.cancel")}</Act>
      </div>
    </>
  )
}

export function MoveApp({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const q = useQuery(`server-app-targets:${detail.id}`, () => serverAppsTargets({ app: detail.id }))
  if (detail.state === "removed" || detail.plan === "") return <Quiet>{t("serverapps.error.state")}</Quiet>
  return <Read q={q}>{(targets) => <Choose detail={detail} targets={targets} reload={reload} />}</Read>
}
