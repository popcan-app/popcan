import {
  Button,
  Dialog,
  DialogContent,
  IconTile,
  LoadError,
  NeedsYouAction,
  NeedsYouRow,
  NeedsYouStrip,
  TextButton,
} from "@popcan/ui"
import { ArchiveRestore, ChevronRight, HardDrive, KeyRound, LifeBuoy, Server, Smartphone } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import {
  backupsKeyReveal,
  backupsKeySaved,
  backupsOwnStatus,
  backupsPlacesList,
  deviceRestart,
  deviceStart,
  inboxList,
  type BackupKeyText,
  type Device,
  type SetupProgress,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery, type Query } from "../../lib/use-query"
import { helpShown, useHelp } from "../../shell/help"
import { useShellStatus } from "../../shell/status"
import { AskRow, useNeedRows, type RowProps, type Settle } from "./ask-row"
import { ShownKey } from "../backups/key"
import { readSuggested } from "../backups/restored"
import { STORAGE_PATH } from "../addresses"
import { newsPath } from "../help/model"
import { SetupRow } from "../setup/home-row"
import { awayText, awayTitle, machinesOn, type Away } from "../machines/model"
import { TAKE_OVER } from "../machines/paths"
import { useTaking } from "../machines/take-over"
import { useServerName } from "../phone/away"
import { needsOf, type HomeNeed, type NeedRows } from "../home-model"

const stripTitle = (count: number) => t("ui.needsYouStrip.title", { count })

function PhoneRow({ need, done, onDone, onChanged }: RowProps<"phone">) {
  const [busy, setBusy] = useState(false)
  const start = () => {
    setBusy(true)
    void attempt(() => (need.restart ? deviceRestart() : deviceStart()))
      .then((ok) => (ok ? onDone(need, t("apps.phone.starting")) : onChanged()))
      .finally(() => setBusy(false))
  }
  return (
    <NeedsYouRow
      title={t(need.gaveUp ? "apps.phone.gaveUp" : "home.phone.off")}
      detail={t(need.gaveUp ? "apps.phone.gaveUpText" : "home.phone.offText")}
      media={<IconTile icon={<Smartphone />} tone={need.gaveUp ? "danger" : "neutral"} />}
      done={done}
      actions={
        <NeedsYouAction loading={busy} onClick={start}>
          {t("apps.phone.start")}
        </NeedsYouAction>
      }
    />
  )
}

function AwayRow({ code, away }: { code: Away["code"]; away: Away | undefined }) {
  const now = useNow(60_000)
  const name = useServerName(away?.machine)
  return (
    <NeedsYouRow
      title={awayTitle({ code })}
      detail={away && awayText(away, name, now)}
      media={<IconTile icon={<Server />} tone={code === "line" ? "danger" : "warn"} />}
      actions={<NeedsYouAction onClick={() => navigate("/phone")}>{t("machines.phone.away.look")}</NeedsYouAction>}
    />
  )
}

function SpaceRow({ need }: { need: Extract<HomeNeed, { kind: "space" }> }) {
  return (
    <NeedsYouRow
      title={t("overview.server.diskFull", { percent: need.percent })}
      detail={t("home.needs.space.detail", { size: need.free })}
      media={<IconTile icon={<HardDrive />} tone="warn" />}
      actions={<NeedsYouAction onClick={() => navigate(STORAGE_PATH)}>{t("home.needs.space.action")}</NeedsYouAction>}
    />
  )
}

function KeyRow({ need, done, onDone }: RowProps<"key">) {
  const [shown, setShown] = useState<BackupKeyText>()
  const [open, setOpen] = useState(false)
  const kept = useRef(false)
  const show = () =>
    void attempt(async () => {
      setShown(await backupsKeyReveal())
      setOpen(true)
    })
  const saved = () =>
    void attempt(async () => {
      if (!shown) return
      await backupsKeySaved({ id: shown.id })
      kept.current = true
      setOpen(false)
    })
  return (
    <>
      <NeedsYouRow
        title={t(need.broken ? "home.needs.key.broken" : "home.needs.key.title")}
        detail={t(need.broken ? "home.needs.key.brokenDetail" : "home.needs.key.detail")}
        media={<IconTile icon={<KeyRound />} tone={need.broken ? "danger" : "warn"} />}
        done={done}
        actions={
          need.broken ? (
            <NeedsYouAction onClick={() => navigate("/backups")}>{t("home.needs.key.open")}</NeedsYouAction>
          ) : (
            <NeedsYouAction onClick={show}>{t("home.needs.key.show")}</NeedsYouAction>
          )
        }
      />
      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) setShown(undefined)
        }}
      >
        <DialogContent
          {...kitProps.dialogContent}
          title={t("backups.key.show.title")}
          showClose
          onCloseAutoFocus={(event) => {
            setShown(undefined)
            if (!kept.current) return
            kept.current = false
            event.preventDefault()
            onDone(need, t("home.needs.key.done"))
          }}
        >
          {shown && (
            <div className="grid min-w-0 gap-3">
              <ShownKey shown={shown} />
              <Button variant="primary" className="justify-self-end" onClick={saved}>
                {t("home.needs.key.saved")}
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

function PlacesRow() {
  return (
    <NeedsYouRow
      title={t("home.needs.places.title")}
      detail={t("home.needs.places.detail")}
      media={<IconTile icon={<ArchiveRestore />} tone="neutral" />}
      actions={<NeedsYouAction onClick={() => navigate("/backups")}>{t("home.needs.places.open")}</NeedsYouAction>}
    />
  )
}

function ServersRow() {
  return (
    <NeedsYouRow
      title={t("machines.take.ask.title")}
      detail={t("home.needs.servers.detail")}
      media={<IconTile icon={<Server />} tone="warn" />}
      actions={<NeedsYouAction onClick={() => navigate(TAKE_OVER)}>{t("home.needs.servers.open")}</NeedsYouAction>}
    />
  )
}

function HelpRow({ need }: { need: Extract<HomeNeed, { kind: "help" }> }) {
  return (
    <NeedsYouRow
      title={t("home.needs.help.title")}
      detail={t("shell.count.help", { count: need.count })}
      media={<IconTile icon={<LifeBuoy />} tone="primary" />}
      actions={<NeedsYouAction onClick={() => navigate(need.path)}>{t("home.needs.help.action")}</NeedsYouAction>}
    />
  )
}

/** The list as it is known now. While a part of it is not, it never says that nothing waits. */
export function NeedsList({
  list,
  loading,
  onRetry,
  opened,
  onOpen,
  onDone,
  onChanged,
  away,
}: {
  list: NeedRows
  loading: boolean
  /** Asks again for the parts that failed; absent when none did */
  onRetry?: () => void
  opened: ReadonlySet<string>
  onOpen: (id: string, open: boolean) => void
  onDone: Settle
  onChanged: () => void
  /** What is known of the phone's server while it does not answer */
  away?: Away
}) {
  const { rows, waiting, more } = list
  const known = !loading && !onRetry
  return (
    <div className="min-w-0">
      <NeedsYouStrip count={waiting} title={waiting > 0 || known ? stripTitle(waiting) : t("overview.needs.title")}>
        {rows.map(({ need, done }) => {
          const common = { done, onDone, onChanged }
          switch (need.kind) {
            case "ask":
              return (
                <AskRow
                  key={need.id}
                  need={need}
                  {...common}
                  place="home"
                  open={opened.has(need.id)}
                  onOpen={(open) => onOpen(need.id, open)}
                />
              )
            case "away":
              return <AwayRow key={need.id} code={need.code} away={away} />
            case "phone":
              return <PhoneRow key={need.id} need={need} {...common} />
            case "setup":
              return <SetupRow key={need.id} need={need} />
            case "help":
              return <HelpRow key={need.id} need={need} />
            case "space":
              return <SpaceRow key={need.id} need={need} />
            case "places":
              return <PlacesRow key={need.id} />
            case "servers":
              return <ServersRow key={need.id} />
            default:
              return <KeyRow key={need.id} need={need} {...common} />
          }
        })}
      </NeedsYouStrip>
      {onRetry ? (
        <LoadError {...kitProps.loadError} onRetry={onRetry} />
      ) : loading && rows.length === 0 ? (
        <p role="status" className="py-1 text-sm text-muted-foreground">
          {t("app.loading")}
        </p>
      ) : null}
      {known && rows.length === 0 && (
        <p className="ps-3.75 text-sm text-muted-foreground">{t("requests.home.empty")}</p>
      )}
      {rows.some((r) => r.need.kind === "ask") || more > 0 ? (
        <TextButton onClick={() => navigate("/inbox")} className="mt-1 text-xs">
          {more > 0 ? t("requests.home.more", { count: more }) : t("overview.needs.openInbox")}
          <ChevronRight aria-hidden className="rtl:-scale-x-100" />
        </TextButton>
      ) : null}
    </div>
  )
}

const missing = (q: Query<unknown>) => q.error !== undefined && q.data === undefined
const waits = (q: Query<unknown>) => q.error === undefined && q.data === undefined

export function NeedsYou({ device, setup }: { device: Query<Device>; setup: Query<SetupProgress> }) {
  const shell = useShellStatus()
  const inbox = useQuery("home-needs", () => inboxList({ filter: "needs", limit: 50 }), 15_000)
  const backups = useQuery("backups-own-status", () => backupsOwnStatus(), 60_000)
  const places = useQuery("backups-places", () => backupsPlacesList(), 60_000)
  const [looked] = useState(readSuggested)
  const taking = useTaking(machinesOn(useSettings()))
  const help = useHelp().data
  const needs = needsOf({
    setup: setup.data,
    inbox: inbox.data?.items,
    device: device.data,
    space: shell.data,
    backups: backups.data,
    suggested: places.data?.suggested,
    looked,
    taking: taking.data?.state === "asks",
    help: help && helpShown(help) ? { unread: help.unread, path: newsPath(help) } : undefined,
  })
  const { list, opened, onOpen, onDone } = useNeedRows(
    needs,
    inbox.data ? inbox.data.counts.needs - inbox.data.items.length : 0,
  )

  const sources = [inbox, device, backups, shell, setup]
  const failed = sources.filter(missing)
  const loading = sources.some(waits)
  const before = useRef<number>(undefined)
  const { waiting } = list
  useEffect(() => {
    if (loading) return
    if (before.current !== undefined && waiting > before.current) announce(stripTitle(waiting))
    before.current = waiting
  }, [loading, waiting])

  const reloads = [inbox.reload, device.reload, backups.reload, shell.reload, setup.reload]
  const onChanged = () => {
    for (const reload of reloads) reload()
  }
  return (
    <NeedsList
      list={list}
      loading={loading}
      onRetry={
        failed.length > 0
          ? () => {
              for (const q of failed) q.reload()
            }
          : undefined
      }
      opened={opened}
      onOpen={onOpen}
      onDone={(need, done) => {
        onDone(need, done)
        onChanged()
      }}
      onChanged={onChanged}
      away={device.data?.away}
    />
  )
}
