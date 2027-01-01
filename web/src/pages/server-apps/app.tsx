import { Field, Input, MoreMenu, WidgetCode, type MoreMenuItem } from "@popcan/ui"
import { useState } from "react"
import {
  serverAppsApply,
  serverAppsCheck,
  serverAppsCopies,
  serverAppsDraftRefuse,
  serverAppsList,
  serverAppsRestart,
  serverAppsSignin,
  serverAppsSigninPut,
  serverAppsStart,
  serverAppsStop,
  serverAppsVersions,
  serverShelfGet,
  type ServerAppDetail,
  type ServerAppOffered,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy } from "../../lib/act"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { moduleMatrix } from "../wallet-model"
import { listed } from "../machines/model"
import { shareIt, usePackOf } from "../packs/links"
import { packPath } from "../packs/paths"
import { Act, Ask, Dlg, DlgActions, Flip, Group, OpenRow, Quiet, Row } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { SetupCommand } from "../settings/system-updates"
import { Away, Checked, Notice, StateLine, tried } from "./bits"
import { WayBack } from "./back"
import { FirstSignIn, Password, Says } from "./card"
import { AppCopies } from "./copies"
import { AppData } from "./data"
import { AppKeys } from "./keys"
import { GoesWith, Know, Pages, StepsHere, useStepsClosed } from "./beside"
import { About, Head, Pictures } from "./facts"
import { Flow } from "./flow"
import { AppHistory } from "./history"
import { Include } from "./include"
import type { Uses } from "./include-model"
import { isPlain, updateNow } from "./install"
import { JobSteps } from "./job"
import { AppMessages } from "./messages"
import { MissingData } from "./missing"
import { KnownPassword } from "./known"
import { AppLog } from "./log"
import {
  advises,
  askedOf,
  askText,
  canOpen,
  doable,
  isDiskAway,
  isLost,
  lacksData,
  noAccounts,
  silentPages,
  opensAt,
  pageOf,
  readOverride,
  remedyOf,
  replaceable,
  tagOf,
  whyText,
  works,
  type Remedy,
} from "./model"
import { MoveApp } from "./move"
import { OfferPage } from "./offer"
import { OpenApp, openTab } from "./open"
import { SecureAct } from "./opens"
import { OwnAccount } from "./own-account"
import { AREA_PATH, includePath, SERVER_PATH, serverAppPath, type Part } from "./paths"
import { SeatAway } from "./seats"
import { useServerNames } from "./servers"
import { SettingsForm } from "./settings"
import { RemoveDialog } from "./remove"
import { SetupFound, SetupFurther, SetupNow, useSetup } from "./setup"
import { SharedOffer, SharedRow } from "./shared"
import { StorageLines } from "./storage-line"
import { SignInRow } from "./signin-row"
import { AppVersions } from "./versions"

const MINUTE = 60_000

const COMES_UP: ReadonlySet<string> = new Set(["install", "start", "restart"])

const UNDONE: ReadonlySet<string> = new Set([
  "install",
  "change",
  "start",
  "restore",
  "update",
  "downgrade",
  "move",
  "putaway",
])
type Undone = "install" | "change" | "start" | "restore" | "update" | "downgrade" | "move" | "putaway"

const isUndone = (kind: string): kind is Undone => UNDONE.has(kind)

const REMEDY: Readonly<Record<Remedy, MessageKey>> = {
  memory: "serverapps.action.limits",
  secure: "serverapps.action.secure",
  address: "serverapps.action.address",
  password: "serverapps.action.enterPassword",
  switch: "serverapps.action.offOn",
  look: "settings.address.apps.again",
  file: "serverapps.settings.toFile",
  page: "serverapps.job.again",
  start: "serverapps.action.startAgain",
  putaway: "serverapps.job.again",
  again: "serverapps.job.again",
}

const PASSWORDS = "app-passwords"

/** The passwords that are gone from the Stash, from somebody who still has them. */
function PasswordDialog({
  detail,
  onClose,
  reload,
}: {
  detail: ServerAppDetail
  onClose: () => void
  reload: () => void
}) {
  const asked = askedOf(detail.secrets)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const save = () => {
    onClose()
    void tried(() => serverAppsApply({ app: detail.id }, { plan: detail.plan, secrets }).finally(reload))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.gone.title")}
      description={t("serverapps.gone.text")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={PASSWORDS}
          label={t("common.action.save")}
          disabled={asked.some((s) => !secrets[s.name])}
        />
      }
    >
      <form
        id={PASSWORDS}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save()
        }}
      >
        {asked.map((s) => (
          <Field key={s.name} label={askText(s)}>
            <Input
              type="password"
              autoComplete="off"
              value={secrets[s.name] ?? ""}
              onChange={(e) => setSecrets({ ...secrets, [s.name]: e.target.value })}
            />
          </Field>
        ))}
      </form>
    </Dlg>
  )
}

function Trouble({
  detail,
  nameOf,
  reload,
}: {
  detail: ServerAppDetail
  nameOf: (machine: string) => string
  reload: () => void
}) {
  const { back: way } = detail
  // How an arrangement went is said by its own row.
  const job = detail.job?.kind === "arrange" ? undefined : detail.job
  const [asking, setAsking] = useState<"remove" | "password">()
  const now = useNow(MINUTE)
  const away = detail.code === "away"
  const running = detail.state === "running"
  const recovered = running && job?.status === "failed" && COMES_UP.has(job.kind)
  const failed = !away && !recovered && (job?.status === "failed" || job?.status === "back") ? job : undefined
  const told =
    away || detail.state === "failing" || detail.state === "stopped" || (running && detail.code === "part-ended")
  const code = failed?.code || (told ? detail.code : "")
  if (works(detail.job) || (!failed && !code) || code === "no-data" || (code === "lost" && !way)) return null
  const undone = failed?.status === "back"
  const back = failed && isUndone(failed.kind) ? failed.kind : "other"
  const remedy = remedyOf(code, detail, failed)
  const other = replaceable(code, detail, failed)
  const again = () =>
    void tried(() =>
      (detail.state === "stopped" ? serverAppsStart : serverAppsRestart)({ app: detail.id }).finally(reload),
    )
  const go: Record<Exclude<Remedy, "secure" | "address">, () => void> = {
    memory: () => navigate(serverAppPath(detail.id, "settings")),
    password: () => setAsking("password"),
    switch: () => navigate(AREA_PATH),
    look: reload,
    file: () => navigate(serverAppPath(detail.id, "file")),
    page: () => navigate(serverAppPath(detail.id, failed && pageOf(failed))),
    start: again,
    putaway: () => setAsking("remove"),
    again,
  }
  const silent = failed ? [] : silentPages(detail)
  const words =
    silent.length > 0
      ? t("serverapps.why.pages", { count: silent.length, names: listed(silent) })
      : whyText(code, failed?.missing, detail.server, failed?.kind)
  const why = code === "away" && !detail.machine ? <Away>{words}</Away> : words
  const title = undone
    ? t(`serverapps.job.back.${back}`)
    : failed
      ? t(`serverapps.job.failed.${failed.kind}`)
      : t("serverapps.state.failing")
  return (
    <Notice
      title={title}
      end={
        (remedy || other) && (
          <>
            {remedy &&
              (remedy === "secure" || remedy === "address" ? (
                <SecureAct label={REMEDY[remedy]} />
              ) : (
                <Act onClick={go[remedy]}>{t(REMEDY[remedy])}</Act>
              ))}
            {other && (
              <Act onClick={() => setAsking("remove")}>
                {t(detail.checked ? "serverapps.action.removeOther" : "serverapps.action.removeChecked")}
              </Act>
            )}
          </>
        )
      }
    >
      <p>
        {code === "lost" && way
          ? t("serverapps.why.lostBack", { name: nameOf(way.machine), when: saidWhen(way.since, now) })
          : why}
      </p>
      {code === "host" && <SetupCommand helper={!!detail.machine} />}
      {undone && <p>{t("serverapps.job.backHint")}</p>}
      {asking === "remove" && (
        <RemoveDialog detail={detail} then={SERVER_PATH} reload={reload} onClose={() => setAsking(undefined)} />
      )}
      {asking === "password" && <PasswordDialog detail={detail} reload={reload} onClose={() => setAsking(undefined)} />}
    </Notice>
  )
}

function OnPhone({ detail }: { detail: ServerAppDetail }) {
  if (!detail.qr) return null
  return (
    <Row label={t("serverapps.app.qr")} hint={t("serverapps.app.qrHint")}>
      <WidgetCode
        kind="qr"
        modules={moduleMatrix(detail.qr)}
        label={t("serverapps.app.qrOf", { title: detail.title || detail.id })}
        className="flex-none [&_svg]:size-40 [&_svg]:max-h-none"
      />
    </Row>
  )
}

/** Whether Popcan signs the owner in to an app each time without asking, and with which account. */
function SignsIn({
  app,
  unasked,
  reload,
}: {
  app: { id: string; title: string }
  /** Everybody is signed in by Popcan, so there is nothing to choose */
  unasked: boolean
  reload: () => void
}) {
  const q = useQuery(`server-app-signin:${app.id}`, () => serverAppsSignin({ app: app.id }))
  if (!q.data) return null
  const { always, known, login, makes, takes } = q.data
  return (
    <>
      {known && !unasked && (
        <Flip
          label={t("serverapps.signin.always")}
          hint={login && t("serverapps.signin.as", { login })}
          checked={always}
          onChange={(next) =>
            void tried(() => serverAppsSigninPut({ app: app.id }, { always: next }).finally(q.reload))
          }
        />
      )}
      {takes && (
        <OwnAccount
          app={app}
          login={makes ? "" : login}
          onSaved={() => {
            q.reload()
            reload()
          }}
        />
      )}
    </>
  )
}

/** Before the first opening of the first app at home: the address has to stay. */
function KeepAddress({ detail }: { detail: ServerAppDetail }) {
  const all = useQuery("server-apps", () => serverAppsList()).data
  if (!all || !advises(detail, all)) return null
  return (
    <section aria-label={t("serverapps.card.addressTitle")} className="grid max-w-[68ch] min-w-0 gap-1 text-sm">
      <h3 className="font-medium">{t("serverapps.card.addressTitle")}</h3>
      <p>{t("serverapps.card.addressWhy")}</p>
      <p>{t("serverapps.card.address")}</p>
    </section>
  )
}

function HowToOpen({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const { web, card } = detail
  const others = detail.secrets.filter((s) => s.name !== card?.secret)
  const passwords = detail.checked ? [] : others
  if (!web && !card && passwords.length === 0) return null
  return (
    <>
      <Group title={t("serverapps.app.page")}>
        {web && (
          <>
            <Row
              label={
                detail.address ? (
                  <bdi dir="ltr" className="[overflow-wrap:anywhere]">
                    {opensAt(detail)}
                  </bdi>
                ) : (
                  t("serverapps.app.noAddress")
                )
              }
            >
              {detail.address ? (
                <Act onClick={() => copy(opensAt(detail))}>{t("common.action.copy")}</Act>
              ) : (
                <SecureAct />
              )}
            </Row>
            <OnPhone detail={detail} />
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
            <SignsIn
              app={{ id: detail.id, title: detail.title || detail.id }}
              unasked={detail.oneSignIn?.state === "on"}
              reload={reload}
            />
            {web.open.length > 0 && <Row label={t("serverapps.app.open")} value={web.open.join(", ")} />}
          </>
        )}
        {card?.kind === "password" && <FirstSignIn app={detail.id} card={card} />}
        {card?.kind === "signup" && <Row label={t("serverapps.card.signupRow")} />}
        {passwords.map((s) => (
          <Password
            key={s.name}
            app={detail.id}
            name={s.name}
            given={s.given}
            label={t("serverapps.app.password", { name: s.name })}
          />
        ))}
      </Group>
      {detail.first && <KeepAddress detail={detail} />}
      {card?.kind === "file" && card.says && (
        <Says
          text={card.says}
          folded
          app={detail.id}
          ours={detail.checked && t("serverapps.card.title", { title: detail.title || detail.id })}
        />
      )}
    </>
  )
}

function whereText({ server, seat, seatName }: ServerAppDetail): string {
  if (seat && seatName)
    return server
      ? t("serverapps.place.onDisk", { name: server, disk: seatName })
      : t("serverapps.app.dataDisk", { disk: seatName })
  return server ? t("serverapps.place.on", { name: server }) : t("serverapps.app.dataHere")
}

function YourData({ detail }: { detail: ServerAppDetail }) {
  const now = useNow(MINUTE)
  const q = useQuery(`server-app-last-copy:${detail.id}`, () => serverAppsCopies({ app: detail.id }), MINUTE)
  const last = q.data && Math.max(0, ...q.data.copies.filter((c) => c.status === "done").map((c) => c.created))
  return (
    <Group title={t("serverapps.app.data")}>
      <StorageLines buckets={detail.buckets} />
      <Row label={t("serverapps.app.dataWhere")} value={whereText(detail)} />
      {detail.disk > 0 && <Row label={t("serverapps.app.disk")} value={bytes(detail.disk)} />}
      {detail.shared.length > 0 && <SharedRow detail={detail} />}
      {detail.plan !== "" && (
        <OpenRow
          label={t("serverapps.copies.row")}
          hint={t("serverapps.copies.rowHint")}
          value={
            last === undefined
              ? undefined
              : last > 0
                ? t("serverapps.copies.last", { when: saidWhen(last, now) })
                : t("serverapps.copies.none")
          }
          href={serverAppPath(detail.id, "copies")}
        />
      )}
    </Group>
  )
}

function Parts({ detail }: { detail: ServerAppDetail }) {
  if (detail.services.length === 0) return null
  return (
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
    </Group>
  )
}

/** What nobody has to know to use the app: its settings, its log and its file. */
const Inner = ({ app }: { app: string }) => (
  <>
    <OpenRow
      label={t("serverapps.app.settings")}
      hint={t("serverapps.app.settingsHint")}
      href={serverAppPath(app, "settings")}
    />
    <OpenRow label={t("serverapps.app.log")} hint={t("serverapps.app.logHint")} href={serverAppPath(app, "log")} />
    <OpenRow label={t("serverapps.app.file")} hint={t("serverapps.app.fileHint")} href={serverAppPath(app, "file")} />
    <OpenRow
      label={t("serverapps.history.title")}
      hint={t("serverapps.history.rowHint")}
      href={serverAppPath(app, "history")}
    />
    <OpenRow label={t("serverapps.data.title")} hint={t("serverapps.data.rowHint")} href={serverAppPath(app, "data")} />
  </>
)

function Details({ detail }: { detail: ServerAppDetail }) {
  const others = detail.secrets.filter((s) => s.name !== detail.card?.secret)
  return (
    <details className="min-w-0">
      <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
        {t("serverapps.app.details")}
      </summary>
      <div className="grid min-w-0 gap-6 pt-4">
        <Parts detail={detail} />
        <Group>
          {others.map((s) => (
            <Password
              key={s.name}
              app={detail.id}
              name={s.name}
              given={s.given}
              label={t("serverapps.app.password", { name: s.name })}
            />
          ))}
          <Inner app={detail.id} />
        </Group>
      </div>
    </details>
  )
}

/** Offers a newer version: at once when it asks for nothing new, else its page. */
function NewVersion({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const found = useQuery(`server-app-versions:${detail.id}`, () => serverAppsVersions({ app: detail.id })).data
  const main = found?.versions.find((v) => v.service === detail.web?.service)
  const now = main && tagOf(main.image)
  const version = main?.tag && main.tag !== now ? main.tag : undefined
  const plain = isPlain(found)
  const look = () => navigate(serverAppPath(detail.id, "versions"))
  const update = () => {
    setBusy(true)
    void tried(async () => {
      if (await updateNow(detail.id)) reload()
      else look()
    }).then(() => setBusy(false))
  }
  return (
    <Notice
      title={version ? t("serverapps.update.title", { version }) : t("serverapps.update.titlePlain")}
      end={
        <>
          {plain && (
            <Act variant="neutral" loading={busy} onClick={update}>
              {t("serverapps.version.do")}
            </Act>
          )}
          <Act onClick={look}>{t("serverapps.asks.look")}</Act>
        </>
      }
    >
      {found && t(plain ? "serverapps.update.text" : "serverapps.update.more")}
    </Notice>
  )
}

/** The pictures and facts of the shop, on the page of an app that came from it. */
function FromShop({ offer }: { offer: ServerAppOffered }) {
  const { memory, disk, download } = offer
  return (
    <>
      <Pictures title={offer.title} pictures={offer.pictures} />
      <About about={offer.about} checked needs={{ memory, disk, download }} />
    </>
  )
}

const none = () => Promise.resolve(undefined)

export function AppHome({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const now = useNow(MINUTE)
  const [removing, setRemoving] = useState(false)
  const can = doable(detail)
  const { several, nameOf } = useServerNames()
  const offer = useQuery(`server-app-shop:${detail.id}:${detail.checked ?? ""}`, () =>
    detail.checked ? serverShelfGet({ app: detail.id }) : none(),
  ).data
  const act = (run: (p: { app: string }) => Promise<unknown>) => () =>
    void tried(() => run({ app: detail.id }).finally(reload))
  const look = () => navigate(serverAppPath(detail.id, "change"))
  const busy = works(detail.job)
  const removed = detail.state === "removed"
  const draft = detail.state === "draft"
  const missed = detail.job?.status === "back" || detail.job?.status === "failed"
  const title = detail.title || detail.id
  const steps = useStepsClosed(detail, reload)
  const setup = useSetup(removed ? undefined : detail.id, `${detail.state}:${detail.job?.id}:${detail.job?.status}`)
  const s = setup.data
  const pack = usePackOf(removed || draft ? undefined : detail.id)
  const menu: MoreMenuItem[] = [
    ...(canOpen(detail) && detail.pages.length === 0
      ? [{ id: "tab", label: t("serverapps.menu.tab"), onSelect: () => openTab(detail.id) }]
      : []),
    ...(can.restart
      ? [{ id: "restart", label: t("serverapps.action.restart"), onSelect: act(serverAppsRestart) }]
      : []),
    ...(can.stop ? [{ id: "stop", label: t("serverapps.action.stop"), onSelect: act(serverAppsStop) }] : []),
    ...(!removed && !draft && !detail.checked
      ? [{ id: "share", label: t("packs.share.do"), onSelect: () => void shareIt(detail.id) }]
      : []),
    {
      id: "remove",
      label: removed ? t("serverapps.away.delete") : t("serverapps.menu.remove", { title }),
      tone: "danger",
      separated: true,
      onSelect: () => setRemoving(true),
    },
  ]
  return (
    <>
      <Head
        app={{ title, iconPath: detail.iconPath }}
        text={offer?.text}
        chip={
          <div className="grid justify-items-start gap-2 text-base text-muted-foreground">
            <StateLine app={detail}>
              {detail.server && <span>{t("serverapps.place.on", { name: detail.server })}</span>}
              {!busy && detail.since > 0 && !draft && (
                <span>{t("serverapps.app.since", { when: saidWhen(detail.since, now) })}</span>
              )}
            </StateLine>
            {detail.checked === "checked" && <Checked />}
            {detail.checked === "changed" && <span className="text-sm">{t("serverapps.offer.changed")}</span>}
          </div>
        }
      >
        {detail.pages.length === 0 && <OpenApp app={detail} size="lg" variant="neutral" />}
        {(can.again || draft) && !busy && (
          <Act size="lg" variant="neutral" onClick={look}>
            {t(draft && !missed ? "serverapps.asks.look" : "serverapps.job.again")}
          </Act>
        )}
        {can.start && (
          <Act size="lg" variant="neutral" onClick={act(serverAppsStart)}>
            {t("serverapps.action.start")}
          </Act>
        )}
        {removed && !busy && !lacksData(detail) && (
          <Act size="lg" variant="neutral" onClick={look}>
            {t("serverapps.review.again")}
          </Act>
        )}
        {!busy && <MoreMenu size="md" label={kitProps.pageHeader.moreLabel} className="max-md:size-11" items={menu} />}
      </Head>
      {!removed && !draft && (
        <>
          <Pages app={detail} />
          {detail.plan !== "" && <StepsHere detail={detail} at="top" {...steps} />}
        </>
      )}
      {(draft || removed) && !busy && (
        <Quiet>{t(draft ? "serverapps.app.draftText" : "serverapps.app.removedText")}</Quiet>
      )}
      {s && s.state !== "none" && s.state !== "done" && <SetupNow app={detail.id} s={s} reload={setup.reload} />}
      {works(detail.job) && (
        <JobSteps
          job={detail.job}
          title={title}
          from={nameOf(detail.job.from)}
          to={nameOf(detail.job.to)}
          here={!detail.machine}
          reload={reload}
        />
      )}
      {(lacksData(detail) || isLost(detail)) && !busy && <MissingData detail={detail} reload={reload} />}
      {isDiskAway(detail) && !removed && !draft ? (
        !busy && <SeatAway detail={detail} />
      ) : (
        <Trouble detail={detail} nameOf={nameOf} reload={reload} />
      )}
      {detail.card?.refused && detail.state === "running" && !busy && (
        <Notice
          title={t("serverapps.card.refused")}
          end={<Act onClick={act(serverAppsRestart)}>{t("serverapps.action.restart")}</Act>}
        >
          {t("serverapps.card.refusedText")}
        </Notice>
      )}
      {detail.known && !removed && !draft && <KnownPassword known={detail.known} />}
      {detail.newer && canOpen(detail) && !busy && <NewVersion detail={detail} reload={reload} />}
      {detail.back && !busy && !removed && (
        <WayBack detail={detail} back={detail.back} name={nameOf(detail.back.machine)} reload={reload} />
      )}
      {detail.asks && !draft && !removed && !busy && (
        <Notice title={t("serverapps.asks.change")} end={<Act onClick={look}>{t("serverapps.asks.look")}</Act>}>
          {t("serverapps.asks.changeHint")}
        </Notice>
      )}
      {s && draft && !busy && <SetupFurther app={detail.id} s={s} reload={setup.reload} />}
      {!removed && !draft && (
        <>
          <Include
            include={detail.include}
            title={t("serverapps.include.here")}
            onUse={
              busy || detail.plan === "" ? undefined : (id, use) => navigate(includePath(detail.id, { [id]: use }))
            }
          />
          <GoesWith apps={detail.goesWith} />
          {!busy && <SharedOffer detail={detail} />}
          <HowToOpen detail={detail} reload={reload} />
          <SignInRow detail={detail} reload={reload} />
          <AppMessages detail={detail} />
          {detail.web && !(detail.web.signIn === "app" && detail.web.outside) && (
            <AppKeys app={{ id: detail.id, title }} />
          )}
          <YourData detail={detail} />
          {s && <SetupFound app={{ title }} s={s} />}
          {s?.state === "done" && s.chat && <SetupNow app={detail.id} s={s} reload={setup.reload} />}
          {s && <SetupFurther app={detail.id} s={s} reload={setup.reload} />}
          {!detail.checked && <Parts detail={detail} />}
          {pack && (
            <Group>
              <OpenRow label={t("packs.offer.pack")} href={packPath(pack.source, detail.id)} />
            </Group>
          )}
          {(detail.plan !== "" || !detail.checked) && (
            <Group title={t("serverapps.app.care")}>
              {detail.plan !== "" && (
                <>
                  <OpenRow
                    label={t("serverapps.version.row")}
                    hint={t("serverapps.version.rowHint")}
                    value={detail.newer && t("serverapps.version.new")}
                    href={serverAppPath(detail.id, "versions")}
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
              {!detail.checked && <Inner app={detail.id} />}
            </Group>
          )}
          {detail.checked && <Details detail={detail} />}
        </>
      )}
      {offer && <FromShop offer={offer} />}
      {!draft && <Know know={detail.know} />}
      {!removed && !draft && <StepsHere detail={detail} at="bottom" {...steps} />}
      {removing && <RemoveDialog detail={detail} reload={reload} onClose={() => setRemoving(false)} />}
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
            <SettingsForm
              app={detail.id}
              parts={c.parts}
              web={c.web}
              files={detail.files}
              alone={noAccounts(detail)}
              onFiles={setFiles}
            />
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

const NONE: Uses = {}

/** Parts are switched on and off with a look at what that does. */
function IncludePart({ detail, uses = NONE }: { detail: ServerAppDetail; uses?: Uses }) {
  const known = Object.fromEntries(Object.entries(uses).filter(([id]) => detail.include.some((x) => x.id === id)))
  if (detail.include.length === 0 || detail.plan === "" || detail.state === "removed")
    return <Quiet>{t("serverapps.error.state")}</Quiet>
  return <Flow first={detail.files} detail={detail} at="review" uses={known} />
}

export function AppPart({
  detail,
  part,
  uses,
  reload,
}: {
  detail: ServerAppDetail
  part: Part
  uses?: Uses
  reload: () => void
}) {
  const [discarding, setDiscarding] = useState(false)
  const draft = detail.state === "draft"
  const waits = detail.state !== "removed" && detail.plan !== "" && detail.draft !== undefined
  if (part === "log") return <AppLog detail={detail} />
  if (part === "copies") return <AppCopies detail={detail} reload={reload} />
  if (part === "history") return <AppHistory detail={detail} reload={reload} />
  if (part === "data") return <AppData app={detail.id} />
  if (part === "versions") return <AppVersions detail={detail} reload={reload} />
  if (part === "move") return <MoveApp detail={detail} reload={reload} />
  if (
    part === "change" &&
    detail.checked === "checked" &&
    detail.plan === "" &&
    detail.state !== "removed" &&
    !detail.asks
  )
    return <OfferPage app={detail.id} checked detail={detail} />
  if (part === "include") return <IncludePart detail={detail} uses={uses} />
  if (part === "settings") return <SettingsPart detail={detail} />
  return (
    <>
      <Flow
        first={detail.files}
        detail={detail}
        at={part === "file" ? "file" : "review"}
        onDiscard={part === "change" && (draft || waits) ? () => setDiscarding(true) : undefined}
      />
      {discarding && draft && <RemoveDialog detail={detail} reload={reload} onClose={() => setDiscarding(false)} />}
      {discarding && !draft && <RefuseDialog detail={detail} reload={reload} onClose={() => setDiscarding(false)} />}
    </>
  )
}
