import { Meter } from "@popcan/ui"
import { useState } from "react"
import {
  storagesAdd,
  storagesChange,
  storagesMove,
  storagesRemove,
  storagesTry,
  storagesTryStop,
  type StorageCard,
  type StorageChange,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { diskPath } from "../settings/disks-model"
import { Ask, Dlg, DlgActions } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import {
  Acts,
  Box,
  Btn,
  FlipRow,
  Heads,
  List,
  Missing,
  Note,
  Out,
  Part,
  Row,
  Rows,
  Say,
  Sheet,
  Steps,
  Top,
  tried,
  useIcons,
} from "./bits"
import { appOf, canOf, isAway, listed, makingFailed, isShifting, nextOf, stateOf, warningText } from "./model"
import { BucketRow, useAll, type All } from "./page"
import { storagePath, STORAGES } from "./paths"
import { Shifting, ShiftDialog } from "./shift"
import { Failed, Passed, Results, stepsOf, Test } from "./test"

const MINUTE = 60_000

function Making({ s, reload }: { s: StorageCard; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  const { name, making } = s
  const failed = makingFailed(s)
  const stop = async () => {
    if (making) await storagesTryStop({ id: making.id })
  }
  const run = (work: () => Promise<unknown>) => {
    setBusy(true)
    void tried(() => work().finally(reload)).then(() => setBusy(false))
  }
  const again = () =>
    run(async () => {
      await stop().catch(() => undefined)
      const disk = s.disk ?? ""
      const next = s.follows
        ? await storagesMove({ storage: s.follows.storage }, { disk })
        : await storagesAdd({ try: "", name, usual: s.usual, ...(disk && { disk }) })
      navigate(storagePath(next.id), true)
    })
  const code = making?.code
  const why =
    code === "download"
      ? "storage.own.why.download"
      : code === "no-start"
        ? "storage.own.why.noStart"
        : code === "disk"
          ? "storage.own.why.disk"
          : code === "disk-away"
            ? "storage.own.why.diskAway"
            : code === "stopped"
              ? "storage.own.why.stopped"
              : "storage.own.why.other"
  const label = t("storage.own.making", { name })
  return (
    <>
      <Top title={failed ? t("storage.own.failed", { name }) : label} status={failed ? "error" : undefined}>
        <p role="status">{failed ? `${t(why)} ${t("storage.own.failedText")}` : t("storage.own.makingText")}</p>
      </Top>
      {making && (
        <Steps
          label={label}
          items={stepsOf(making, true)}
          at={Math.max(0, making.steps.indexOf(making.step))}
          failed={failed}
        />
      )}
      <Acts>
        {failed && (
          <Btn main loading={busy} onClick={again}>
            {t("common.action.retry")}
          </Btn>
        )}
        <Btn plain disabled={busy} onClick={() => run(() => stop().then(() => navigate(STORAGES, true)))}>
          {t("common.action.cancel")}
        </Btn>
      </Acts>
    </>
  )
}

function NameDialog({ s, onSave, onClose }: { s: StorageCard; onSave: (name: string) => void; onClose: () => void }) {
  const [name, setName] = useState(s.name)
  return (
    <Dlg
      onClose={onClose}
      title={t("storage.at.nameTitle")}
      footer={
        <DlgActions onCancel={onClose} form="storage-name" label={t("common.action.save")} disabled={!name.trim()} />
      }
    >
      <form
        id="storage-name"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) onSave(name.trim())
        }}
      >
        <Box
          label={t("storage.add.name")}
          hint={t("storage.add.nameHint")}
          name="name"
          maxLength={60}
          value={name}
          onValue={setName}
        />
      </form>
    </Dlg>
  )
}

function KeyDialog({ s, onClose }: { s: StorageCard; onClose: () => void }) {
  const [key, setKey] = useState("")
  const [secret, setSecret] = useState("")
  const [busy, setBusy] = useState(false)
  const test = () => {
    setBusy(true)
    void tried(async () => {
      const { id } = await storagesTry({ id: s.id, kind: s.kind, key: key.trim(), secret: secret.trim() })
      onClose()
      navigate(storagePath(s.id, id, true))
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("storage.at.keyTitle", { name: s.name })}
      description={t("storage.at.keyText")}
      footer={
        <DlgActions
          onCancel={onClose}
          form="storage-key"
          busy={busy}
          label={t("storage.at.keyTest")}
          disabled={!key.trim() || !secret.trim()}
        />
      }
    >
      <form
        id="storage-key"
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (key.trim() && secret.trim()) test()
        }}
      >
        <Box label={t("storage.out.key")} name="key" mono maxLength={200} value={key} onValue={setKey} />
        <Box
          label={t("storage.out.secret")}
          hint={t("storage.at.keySecretHint")}
          name="secret"
          type="password"
          maxLength={400}
          value={secret}
          onValue={setSecret}
          autoComplete="new-password"
        />
      </form>
    </Dlg>
  )
}

function Removal({ s, all, onClose }: { s: StorageCard; all: All; onClose: () => void }) {
  const inside = all.buckets.filter((b) => b.storage === s.id)
  const old = all.page.old.filter((o) => o.storage === s.id)
  if (inside.length + old.length > 0)
    return (
      <Dlg
        onClose={onClose}
        title={t("storage.at.inUse", { name: s.name })}
        footer={
          <Btn main onClick={onClose}>
            {t("common.action.close")}
          </Btn>
        }
      >
        <Say>{t("storage.at.inUseText")}</Say>
        <List
          items={[
            ...inside.map((b) =>
              b.gone
                ? t("storage.at.inUseGone", { bucket: b.name })
                : t("storage.at.inUseApp", { bucket: b.name, app: appOf(b) }),
            ),
            ...old.map((o) => t("storage.at.inUseOld", { bucket: o.bucket })),
          ]}
        />
      </Dlg>
    )
  return (
    <Ask
      open
      onClose={onClose}
      title={t("storage.at.removeTitle", { name: s.name })}
      description={t(s.kind === "own" ? "storage.at.removeOwn" : "storage.at.removeOutside")}
      confirm={t("common.action.remove")}
      tone="danger"
      onConfirm={() => void tried(() => storagesRemove({ storage: s.id }).then(() => navigate(STORAGES, true)))}
    />
  )
}

function useRetest(s: StorageCard) {
  const [busy, setBusy] = useState(false)
  const run = () => {
    setBusy(true)
    void tried(async () => navigate(storagePath(s.id, (await storagesTry({ id: s.id, kind: s.kind })).id))).then(() =>
      setBusy(false),
    )
  }
  return { busy, run }
}

function Trouble({ s, now }: { s: StorageCard; now: number }) {
  const apps = s.affected.map((a) => a.title || a.app)
  if (isAway(s)) {
    if (apps.length === 0) return null
    return (
      <Heads tone="danger" title={t("storage.at.cannotReach", { apps: listed(apps), count: apps.length })}>
        <p>
          {t(
            s.state === "disk-away"
              ? "storage.at.cannotReachDisk"
              : s.kind === "own"
                ? "storage.at.cannotReachHere"
                : "storage.at.cannotReachText",
          )}
        </p>
      </Heads>
    )
  }
  if (s.state === "no-writes" || s.state === "nearly-full")
    return (
      <Heads tone={s.state === "no-writes" ? "danger" : "warn"} title={stateOf(s, now).text}>
        <p>
          {t(s.state === "no-writes" ? "storage.head.noWritesText" : "storage.head.fullText", { free: bytes(s.free) })}
        </p>
      </Heads>
    )
  if (!s.warning) return null
  const { title, text } = warningText(s.warning, s.name, s.kind)
  return (
    <Heads title={title}>
      <p>{text}</p>
    </Heads>
  )
}

function At({ s, all, reload }: { s: StorageCard; all: All; reload: () => void }) {
  const now = useNow(MINUTE)
  const iconOf = useIcons()
  const [asked, setAsked] = useState<"name" | "key" | "disk" | "remove">()
  const retest = useRetest(s)
  const close = () => setAsked(undefined)
  const own = s.kind === "own"
  const diskAway = s.state === "disk-away"
  const next = nextOf(s, all.page.storages)
  // It is moved and removed by itself now.
  const shifts = next !== undefined || isShifting(s)
  const disks = own && !s.server ? (all.page.disks ?? []) : []
  const away = isAway(s)
  const { name } = s
  const when = saidWhen(s.since, now)
  const inside = all.buckets.filter((b) => b.storage === s.id)
  const old = all.page.old.some((o) => o.storage === s.id)
  const usual = all.page.storages.find((x) => x.usual && x.id !== s.id)
  const prices = all.page.providers.find((p) => p.id === s.provider)?.prices
  const can = canOf(s.can)
  const tested = s.can.tried > 0 ? t("storage.at.tested", { when: saidWhen(s.can.tried, now) }) : ""
  const change = (to: StorageChange) => void tried(() => storagesChange({ storage: s.id }, to).finally(reload))
  const size = { size: bytes(s.used), count: inside.length }
  const about = own
    ? [
        s.server
          ? t("storage.at.onServer", { name: s.server })
          : s.disk && s.diskName
            ? t("storage.at.diskHere", { disk: s.diskName })
            : t(disks.length > 0 ? "storage.at.mainDisk" : "storage.at.here"),
        s.usual && t("storage.at.usual"),
      ]
    : [t("storage.at.provider", size), s.usual && t("storage.at.usual"), tested]
  return (
    <>
      <Top
        title={
          s.state === "away"
            ? t("storage.at.away", { name })
            : s.state === "refused"
              ? t("storage.at.refused", { name })
              : diskAway
                ? t("storage.at.diskAway", { name })
                : name
        }
        status={away ? "error" : s.state === "no-writes" ? "error" : s.state === "nearly-full" ? "warn" : "ok"}
      >
        <p>
          {diskAway
            ? t("storage.at.diskAwayText", { name })
            : away
              ? t(s.state === "away" ? "storage.at.awayText" : "storage.at.refusedText", { when })
              : about.filter(Boolean).join(" ")}
        </p>
      </Top>
      {own && !away && s.total > 0 && (
        <div className="grid min-w-0 gap-2">
          <div className="flex min-w-0 items-baseline justify-between gap-4 text-sm">
            <span className="font-medium">{t("storage.at.meter", size)}</span>
            <span className="text-muted-foreground tabular-nums">
              {t("storage.card.free", { size: bytes(s.free) })}
            </span>
          </div>
          <Meter
            value={s.used}
            max={s.total}
            label={t("storage.at.meter", size)}
            tone={s.state === "no-writes" ? "danger" : s.state === "nearly-full" ? "warn" : undefined}
          />
        </div>
      )}
      <Trouble s={s} now={now} />
      <Shifting s={s} next={next} buckets={all.buckets} now={now} />
      {diskAway && s.disk && (
        <Acts>
          <Btn main to={diskPath(s.disk)}>
            {t("storage.at.showDisk")}
          </Btn>
        </Acts>
      )}
      {(!own || away) && !diskAway && (
        <Acts>
          <Btn main={away} loading={retest.busy} onClick={retest.run}>
            {t(away ? "storage.at.tryNow" : "storage.test.again")}
          </Btn>
          {!own && <Btn onClick={() => setAsked("key")}>{t("storage.test.changeKey")}</Btn>}
          {!own && !away && prices && <Out href={prices}>{t("storage.at.prices")}</Out>}
        </Acts>
      )}
      <Part title={t("storage.at.buckets")}>
        {inside.length > 0 ? (
          <Rows label={t("storage.at.buckets")}>
            {inside.map((b) => (
              <BucketRow key={b.name} b={b} icon={iconOf(b.app)} short />
            ))}
          </Rows>
        ) : (
          <Say>{t("storage.at.noBuckets")}</Say>
        )}
      </Part>
      {!own && !away && can.length > 0 && (
        <Part title={t("storage.at.can")}>
          <Results items={can} />
        </Part>
      )}
      <Rows label={t("storage.at.settings")}>
        <Row
          title={t("storage.add.name")}
          text={<bdi>{name}</bdi>}
          end={
            <Btn small aria-label={t("storage.at.nameTitle")} onClick={() => setAsked("name")}>
              {t("storage.at.change")}
            </Btn>
          }
        />
        {!away && !next && (
          <FlipRow
            title={t("storage.add.usual")}
            text={
              s.usual
                ? t("storage.at.usualText")
                : usual
                  ? t("storage.at.usualOther", { name: usual.name })
                  : t("storage.at.usualNone")
            }
            on={s.usual}
            onChange={(on) => change({ usual: on })}
          />
        )}
        {own && s.warning !== "no-backup" && (
          <Row
            title={t("storage.at.backup")}
            text={t(s.warning === "same-disk" ? "storage.at.backupDisk" : "storage.at.backupOn")}
          />
        )}
        {disks.length > 1 && !away && !shifts && (
          <Row
            title={t("storage.at.diskRow")}
            state={<bdi>{s.disk ? s.diskName : t("disks.main.name")}</bdi>}
            onOpen={() => setAsked("disk")}
          />
        )}
        {own && !away && (
          <Row title={t("storage.at.testRow")} text={tested || t("storage.at.neverTested")} onOpen={retest.run} />
        )}
        {!shifts && (
          <Row
            title={t("storage.at.remove")}
            text={
              inside.length > 0
                ? t("storage.at.removeFull", { count: inside.length })
                : t(old ? "storage.at.removeOld" : "storage.at.removeFree")
            }
            onOpen={() => setAsked("remove")}
          />
        )}
      </Rows>
      {own && <Note>{t("storage.at.note")}</Note>}
      {asked === "name" && (
        <NameDialog
          s={s}
          onClose={close}
          onSave={(to) => {
            close()
            change({ name: to })
          }}
        />
      )}
      {asked === "disk" && <ShiftDialog s={s} disks={disks} onClose={close} />}
      {asked === "key" && <KeyDialog s={s} onClose={close} />}
      {asked === "remove" && <Removal s={s} all={all} onClose={close} />}
    </>
  )
}

/** A test of a storage that is there. A new key is used only after it passed. */
function Tested({ s, test, fresh, reload }: { s: StorageCard; test: string; fresh: boolean; reload: () => void }) {
  const [asks, setAsks] = useState(false)
  const [busy, setBusy] = useState(false)
  const retest = useRetest(s)
  const back = storagePath(s.id)
  const use = () => {
    setBusy(true)
    void tried(() =>
      storagesChange({ storage: s.id }, { try: test }).then(() => {
        reload()
        navigate(back, true)
      }),
    ).then(() => setBusy(false))
  }
  return (
    <>
      <Test key={test} id={test} name={s.name} back={back}>
        {(it) =>
          it.status === "done" ? (
            <>
              <Passed test={it} name={s.name} />
              <Acts>
                {fresh && (
                  <Btn main loading={busy} onClick={use}>
                    {t("storage.test.useKey")}
                  </Btn>
                )}
                <Btn
                  main={!fresh}
                  plain={fresh}
                  onClick={() => {
                    reload()
                    navigate(back, true)
                  }}
                >
                  {t(fresh ? "common.action.cancel" : "storage.test.back")}
                </Btn>
              </Acts>
            </>
          ) : (
            <Failed test={it} name={s.name} note={t("storage.test.unchanged")}>
              {s.kind === "outside" && it.code !== "clock" && it.code !== "unreachable" && (
                <Btn main onClick={() => setAsks(true)}>
                  {t("storage.test.changeKey")}
                </Btn>
              )}
              {!fresh && (
                <Btn loading={retest.busy} onClick={retest.run}>
                  {t("storage.test.again")}
                </Btn>
              )}
              <Btn plain onClick={() => navigate(back, true)}>
                {t("storage.test.back")}
              </Btn>
            </Failed>
          )
        }
      </Test>
      {asks && <KeyDialog s={s} onClose={() => setAsks(false)} />}
    </>
  )
}

export function AtPage({ id, test, fresh }: { id: string; test: string | undefined; fresh: boolean }) {
  const q = useAll()
  const s = q.data?.page.storages.find((x) => x.id === id)
  return (
    <Sheet
      pageKey={`storage-at:${id}:${test ? "test" : ""}`}
      title={s?.name ?? t("shell.section.storage")}
      unnamed={!s && !q.data}
      back={test ? storagePath(id) : STORAGES}
    >
      <Loaded q={q}>
        {(all) =>
          !s ? (
            <Missing title={t("storage.at.gone")} text={t("storage.at.goneText")} />
          ) : test ? (
            <Tested s={s} test={test} fresh={fresh} reload={q.reload} />
          ) : s.state === "making" ? (
            <Making s={s} reload={q.reload} />
          ) : (
            <At s={s} all={all} reload={q.reload} />
          )
        }
      </Loaded>
    </Sheet>
  )
}
