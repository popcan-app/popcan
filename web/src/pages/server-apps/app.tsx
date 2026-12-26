import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import {
  serverAppsCheck,
  serverAppsDraftRefuse,
  serverAppsRemove,
  serverAppsRestart,
  serverAppsSecretShow,
  serverAppsStart,
  serverAppsStop,
  type ServerAppDetail,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { copy } from "../../lib/act"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Act, Ask, Dlg, DlgActions, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Lead, Notice, StateLine, tried } from "./bits"
import { WayBack } from "./back"
import { AppCopies } from "./copies"
import { Flow } from "./flow"
import { JobSteps } from "./job"
import { AppLog } from "./log"
import { canOpen, doable, pageOf, readOverride, whyText, works } from "./model"
import { MoveApp } from "./move"
import { SERVER_PATH, serverAppPath, type Part } from "./paths"
import { useServerNames } from "./servers"
import { SettingsForm } from "./settings"
import { AppVersions } from "./versions"

const MINUTE = 60_000

export function RemoveDialog({ detail, onClose }: { detail: ServerAppDetail; onClose: () => void }) {
  const gone = detail.state === "removed"
  const [data, setData] = useState(gone)
  const title = detail.title || detail.id
  const remove = () => {
    onClose()
    void tried(() =>
      serverAppsRemove({ app: detail.id, ...(data && { data }) }).then(() => navigate(SERVER_PATH, true)),
    )
  }
  if (gone || detail.state === "draft")
    return (
      <Ask
        open
        onClose={onClose}
        title={gone ? t("serverapps.remove.dataOnlyTitle", { title }) : t("serverapps.remove.draft")}
        description={t(gone ? "serverapps.remove.dataHint" : "serverapps.remove.draftText")}
        confirm={t(gone ? "serverapps.remove.dataOnly" : "serverapps.remove.confirm")}
        onConfirm={remove}
      />
    )
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.remove.title", { title })}
      description={t("serverapps.remove.text")}
      footer={
        <DlgActions
          danger
          onCancel={onClose}
          onDo={remove}
          label={t(data ? "serverapps.remove.confirmData" : "serverapps.remove.confirm")}
        />
      }
    >
      <RadioGroup
        variant="row"
        aria-label={t("serverapps.remove.choice")}
        value={data ? "data" : "keep"}
        onValueChange={(v) => setData(v === "data")}
      >
        <RadioGroupItem
          value="keep"
          label={t("serverapps.remove.keep")}
          description={t("serverapps.remove.keepHint")}
        />
        <RadioGroupItem
          value="data"
          label={t("serverapps.remove.data")}
          description={t("serverapps.remove.dataHint")}
        />
      </RadioGroup>
    </Dlg>
  )
}

function Password({ app, name, given }: { app: string; name: string; given: boolean }) {
  const [value, setValue] = useState<string>()
  return (
    <Row
      label={t("serverapps.app.password", { name })}
      value={
        !given ? (
          t("serverapps.app.passwordMissing")
        ) : value === undefined ? undefined : (
          <code dir="ltr" className="select-all">
            {value}
          </code>
        )
      }
    >
      {given &&
        (value === undefined ? (
          <Act onClick={() => void tried(() => serverAppsSecretShow({ app, name }).then((r) => setValue(r.value)))}>
            {t("serverapps.app.show")}
          </Act>
        ) : (
          <Act onClick={() => copy(value)}>{t("common.action.copy")}</Act>
        ))}
    </Row>
  )
}

const COMES_UP: ReadonlySet<string> = new Set(["install", "start", "restart"])

const UNDONE: ReadonlySet<string> = new Set(["install", "change", "start", "restore", "update", "downgrade", "move"])
type Undone = "install" | "change" | "start" | "restore" | "update" | "downgrade" | "move"

const isUndone = (kind: string): kind is Undone => UNDONE.has(kind)

function Trouble({ detail, nameOf }: { detail: ServerAppDetail; nameOf: (machine: string) => string }) {
  const { job, back: way } = detail
  const now = useNow(MINUTE)
  const away = detail.code === "away"
  const recovered = detail.state === "running" && job?.status === "failed" && COMES_UP.has(job.kind)
  const failed = !away && !recovered && (job?.status === "failed" || job?.status === "back") ? job : undefined
  const code = failed?.code || (away || detail.state === "failing" || detail.state === "stopped" ? detail.code : "")
  if (works(job) || (!failed && !code)) return null
  const memory = code === "memory" || code === "memory-limit"
  const undone = failed?.status === "back"
  const back = failed && isUndone(failed.kind) ? failed.kind : "other"
  const again = failed && detail.state !== "removed" ? pageOf(failed) : undefined
  const title = undone
    ? t(`serverapps.job.back.${back}`)
    : failed
      ? t(`serverapps.job.failed.${failed.kind}`)
      : t("serverapps.state.failing")
  return (
    <Notice
      title={title}
      end={
        <>
          {again && <Act onClick={() => navigate(serverAppPath(detail.id, again))}>{t("serverapps.job.again")}</Act>}
          {memory && detail.state !== "removed" && (
            <Act onClick={() => navigate(serverAppPath(detail.id, "settings"))}>{t("serverapps.action.limits")}</Act>
          )}
          {detail.plan !== "" && (
            <Act onClick={() => navigate(serverAppPath(detail.id, "log"))}>{t("serverapps.action.log")}</Act>
          )}
        </>
      }
    >
      <p>
        {code === "lost" && way
          ? t("serverapps.why.lostBack", { name: nameOf(way.machine), when: saidWhen(way.since, now) })
          : whyText(code, failed?.missing, detail.server)}
      </p>
      {undone && <p>{t("serverapps.job.backHint")}</p>}
    </Notice>
  )
}

function HowToOpen({ detail }: { detail: ServerAppDetail }) {
  const { web } = detail
  if (!web && !detail.login && detail.secrets.length === 0) return null
  return (
    <Group title={t("serverapps.app.page")}>
      {web && (
        <>
          <Row
            label={
              detail.address ? (
                <bdi dir="ltr" className="[overflow-wrap:anywhere]">
                  {detail.address}
                </bdi>
              ) : (
                t("serverapps.app.noAddress")
              )
            }
          >
            {detail.address && <Act onClick={() => copy(detail.address)}>{t("common.action.copy")}</Act>}
          </Row>
          <Row
            label={t("serverapps.app.signIn")}
            value={t(
              web.signIn !== "app"
                ? "serverapps.app.signInPopcan"
                : web.outside
                  ? "serverapps.app.signInAppOnly"
                  : "serverapps.app.signInApp",
            )}
          />
          {web.open.length > 0 && <Row label={t("serverapps.app.open")} value={web.open.join(", ")} />}
        </>
      )}
      {detail.login && (
        <Row label={t("serverapps.app.first")} value={t("serverapps.app.firstName", { name: detail.login })} />
      )}
      {detail.secrets.map((s) => (
        <Password key={s.name} app={detail.id} name={s.name} given={s.given} />
      ))}
    </Group>
  )
}

export function AppHome({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const now = useNow(MINUTE)
  const [removing, setRemoving] = useState(false)
  const can = doable(detail)
  const { several, nameOf } = useServerNames()
  const act = (run: (p: { app: string }) => Promise<unknown>) => () =>
    void tried(() => run({ app: detail.id }).finally(reload))
  const look = () => navigate(serverAppPath(detail.id, "change"))
  const busy = works(detail.job)
  const removed = detail.state === "removed"
  const draft = detail.state === "draft"
  return (
    <>
      <Lead
        title={detail.title || detail.id}
        end={
          <>
            {canOpen(detail) && (
              <Act variant="neutral" asChild>
                <a href={detail.address} target="_blank" rel="noreferrer">
                  {t("serverapps.action.open")}
                </a>
              </Act>
            )}
            {(can.again || draft) && !busy && (
              <Act variant="neutral" onClick={look}>
                {t(draft ? "serverapps.asks.look" : "serverapps.action.again")}
              </Act>
            )}
            {can.start && (
              <Act variant="neutral" onClick={act(serverAppsStart)}>
                {t("serverapps.action.start")}
              </Act>
            )}
            {can.restart && <Act onClick={act(serverAppsRestart)}>{t("serverapps.action.restart")}</Act>}
            {can.stop && <Act onClick={act(serverAppsStop)}>{t("serverapps.action.stop")}</Act>}
            {removed && !busy && (
              <Act variant="neutral" onClick={look}>
                {t("serverapps.review.again")}
              </Act>
            )}
            {!busy && (
              <Act variant="danger-ghost" className="ms-2" onClick={() => setRemoving(true)}>
                {t(removed ? "serverapps.remove.dataOnly" : "serverapps.remove.confirm")}
              </Act>
            )}
          </>
        }
      >
        <p>
          <StateLine app={detail}>
            {detail.server && <span>{t("serverapps.place.on", { name: detail.server })}</span>}
            {!busy && detail.since > 0 && !draft && (
              <span>{t("serverapps.app.since", { when: saidWhen(detail.since, now) })}</span>
            )}
          </StateLine>
        </p>
        {draft && <p>{t("serverapps.app.draftText")}</p>}
        {removed && <p>{t("serverapps.app.removedText")}</p>}
      </Lead>
      {works(detail.job) && (
        <JobSteps
          job={detail.job}
          title={detail.title || detail.id}
          from={nameOf(detail.job.from)}
          to={nameOf(detail.job.to)}
          reload={reload}
        />
      )}
      <Trouble detail={detail} nameOf={nameOf} />
      {detail.back && !busy && !removed && (
        <WayBack detail={detail} back={detail.back} name={nameOf(detail.back.machine)} reload={reload} />
      )}
      {detail.asks && !draft && !removed && !busy && (
        <Notice title={t("serverapps.asks.change")} end={<Act onClick={look}>{t("serverapps.asks.look")}</Act>}>
          {t("serverapps.asks.changeHint")}
        </Notice>
      )}
      {!removed && !draft && (
        <>
          <HowToOpen detail={detail} />
          {detail.services.length > 0 && (
            <Group title={t("serverapps.app.parts")}>
              {detail.services.map((s) => (
                <Row
                  key={s.name}
                  label={s.name}
                  hint={
                    s.outOfMemory
                      ? t(s.state === "healthy" ? "serverapps.app.partStarved" : "serverapps.app.partKilled")
                      : s.memory > 0 && t("serverapps.app.partMemory", { memory: bytes(s.memory) })
                  }
                  value={t(`serverapps.app.part.${s.state}`)}
                />
              ))}
              {detail.disk > 0 && <Row label={t("serverapps.app.disk")} value={bytes(detail.disk)} />}
            </Group>
          )}
          <Group title={t("serverapps.app.care")}>
            {detail.plan !== "" && (
              <>
                <OpenRow
                  label={t("serverapps.version.row")}
                  hint={t("serverapps.version.rowHint")}
                  value={detail.newer && t("serverapps.version.new")}
                  href={serverAppPath(detail.id, "versions")}
                />
                <OpenRow
                  label={t("serverapps.copies.row")}
                  hint={t("serverapps.copies.rowHint")}
                  href={serverAppPath(detail.id, "copies")}
                />
                {several && (
                  <OpenRow
                    label={t("serverapps.move.row")}
                    hint={t("serverapps.move.rowHint")}
                    value={<bdi>{nameOf(detail.machine)}</bdi>}
                    href={serverAppPath(detail.id, "move")}
                  />
                )}
              </>
            )}
            <OpenRow
              label={t("serverapps.app.settings")}
              hint={t("serverapps.app.settingsHint")}
              href={serverAppPath(detail.id, "settings")}
            />
            <OpenRow
              label={t("serverapps.app.log")}
              hint={t("serverapps.app.logHint")}
              href={serverAppPath(detail.id, "log")}
            />
            <OpenRow
              label={t("serverapps.app.file")}
              hint={t("serverapps.app.fileHint")}
              href={serverAppPath(detail.id, "file")}
            />
          </Group>
        </>
      )}
      {removing && <RemoveDialog detail={detail} onClose={() => setRemoving(false)} />}
    </>
  )
}

function SettingsPart({ detail }: { detail: ServerAppDetail }) {
  const [files, setFiles] = useState<ServerAppDetail["files"]>()
  const q = useQuery(`server-app-check:${detail.id}`, () => serverAppsCheck({ ...detail.files, app: detail.id }))
  if (files) return <Flow first={files} detail={detail} at="review" />
  const toFile = <Act onClick={() => navigate(serverAppPath(detail.id, "file"))}>{t("serverapps.settings.toFile")}</Act>
  if (!readOverride(detail.files.override)) return <Notice title={t("serverapps.settings.byHand")} end={toFile} />
  return (
    <Loaded q={q}>
      {(c) =>
        c.parts.length === 0 ? (
          <Notice title={t("serverapps.review.titleBlocked", { title: detail.title || detail.id })} end={toFile} />
        ) : (
          <>
            <Quiet>{t("serverapps.review.restarts")}</Quiet>
            <SettingsForm app={detail.id} parts={c.parts} web={c.web} files={detail.files} onFiles={setFiles} />
          </>
        )
      }
    </Loaded>
  )
}

function RefuseDialog({
  detail,
  onClose,
  reload,
}: {
  detail: ServerAppDetail
  onClose: () => void
  reload: () => void
}) {
  const refuse = () => {
    onClose()
    void tried(() =>
      serverAppsDraftRefuse({ app: detail.id }).then(() => {
        reload()
        navigate(serverAppPath(detail.id), true)
      }),
    )
  }
  return (
    <Ask
      open
      onClose={onClose}
      title={t("serverapps.refuse.title", { title: detail.title || detail.id })}
      description={t("serverapps.refuse.text")}
      confirm={t("serverapps.review.refuse")}
      onConfirm={refuse}
    />
  )
}

export function AppPart({ detail, part, reload }: { detail: ServerAppDetail; part: Part; reload: () => void }) {
  const [discarding, setDiscarding] = useState(false)
  const draft = detail.state === "draft"
  const waits = detail.state !== "removed" && detail.plan !== "" && detail.draft !== undefined
  if (part === "log") return <AppLog detail={detail} />
  if (part === "copies") return <AppCopies detail={detail} reload={reload} />
  if (part === "versions") return <AppVersions detail={detail} reload={reload} />
  if (part === "move") return <MoveApp detail={detail} reload={reload} />
  if (part === "settings") return <SettingsPart detail={detail} />
  return (
    <>
      <Flow
        first={detail.files}
        detail={detail}
        at={part === "file" ? "file" : "review"}
        onDiscard={part === "change" && (draft || waits) ? () => setDiscarding(true) : undefined}
      />
      {discarding && draft && <RemoveDialog detail={detail} onClose={() => setDiscarding(false)} />}
      {discarding && !draft && <RefuseDialog detail={detail} reload={reload} onClose={() => setDiscarding(false)} />}
    </>
  )
}
