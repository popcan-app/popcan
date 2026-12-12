import {
  Button,
  CameraInputCard,
  DeviceInspector,
  DeviceStage,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Empty,
  Field,
  IconButton,
  Input,
  InspectorBox,
  InspectorGroup,
  KeyValueRow,
  LauncherGrid,
  LoadError,
  Meter,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  StageBadge,
  StageControls,
  StageOverlay,
  StatusDot,
  SegmentedRow,
  SwitchRow,
  type CameraInputStatus,
  type DeviceControl,
  type LauncherApp,
} from "@popcan/ui"
import { Camera, Ellipsis, Monitor, Plus, Power, RotateCw, Smartphone, Trash2 } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type PointerEvent, type KeyboardEvent } from "react"
import {
  devicesAppsLaunch,
  devicesAppsList,
  devicesAppsStop,
  devicesCameraSet,
  devicesCreate,
  devicesDelete,
  devicesDisplaysCreate,
  devicesDisplaysList,
  devicesImageUpdate,
  devicesList,
  devicesNotificationsDismiss,
  devicesNotificationsList,
  devicesNotificationsOpen,
  devicesPackagesUninstall,
  devicesPrefsGet,
  devicesPrefsUpdate,
  devicesRestart,
  devicesSettings,
  devicesSnapshotsCreate,
  devicesSnapshotsDelete,
  devicesSnapshotsList,
  devicesSnapshotsRestore,
  devicesStart,
  devicesState,
  devicesStop,
  devicesStorage,
  extrasCatalog,
  serversDevices,
  serversDevicesCreate,
  slotsAction,
  slotsGet,
  type Device,
  type ServerDevices,
  type DeviceDisplay,
  type DevicePrefs,
  type DevicePrefsPatch,
} from "../api/api.gen"
import { t } from "../i18n"
import { createRequest, type ExtraName } from "../lib/extras"
import { ExtrasPicker, ExtrasSection } from "./device-extras"
import {
  gesture,
  KEY_BACK,
  KEY_HOME,
  KEY_POWER,
  KEY_RECENTS,
  keyInput,
  toDevice,
  useDeviceStream,
  type DeviceStream,
} from "../lib/device-stream"
import { startCameraFeed } from "../lib/camera-feed"
import { audioAvailable, startDeviceAudio } from "../lib/device-audio"
import {
  CAMERA_TYPES,
  cameraFileProblem,
  driverOf,
  forwardsKeys,
  storagePercent,
  streamFps,
  type Driver,
} from "../lib/devices-model"
import { formText } from "../lib/form"
import { bytes, dateTime } from "../lib/format"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { DeviceBrowser } from "./device-browser"
import { DeviceLogs } from "./device-logs"
import { WakeInput } from "./device-wake"
import { ScreenFrame } from "./screen-frame"
import { allDevices, isRemote, pickDevice } from "./nodes-model"
import { kitProps } from "../i18n/kit.gen"

const ROTATIONS = ["0", "1", "2", "3"] as const

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

function statusDot(d: Device) {
  const live = d.state === "running" && d.connected
  const label = d.state === "running" && !d.connected ? t("devices.status.connecting") : t(`devices.status.${d.state}`)
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <StatusDot status={live ? "ok" : d.state === "failed" || d.state === "missing" ? "error" : "off"} label={null} />
      {label}
    </span>
  )
}

function pickDisplay(displays: readonly DeviceDisplay[] | undefined, chosen: number | undefined): number {
  if (chosen !== undefined && displays?.some((d) => d.id === chosen)) return chosen
  return displays?.find((d) => d.popcan)?.id ?? 0
}

function Screen({ stream, label, keys }: { stream: DeviceStream; label: string; keys: boolean }) {
  const start = useRef<{ x: number; y: number; at: number } | null>(null)
  const point = (e: PointerEvent<HTMLDivElement>) => {
    if (!stream.size) return null
    const r = e.currentTarget.getBoundingClientRect()
    return toDevice(e.clientX, e.clientY, { left: r.left, top: r.top, width: r.width, height: r.height }, stream.size)
  }
  return (
    <div
      role="application"
      aria-label={label}
      tabIndex={0}
      className="relative flex size-full min-h-0 min-w-0 touch-none items-center justify-center bg-stage outline-none select-none focus-visible:ring-2 focus-visible:ring-ring"
      onPointerDown={(e) => {
        const p = point(e)
        if (!p) return
        e.currentTarget.setPointerCapture(e.pointerId)
        start.current = { ...p, at: e.timeStamp }
      }}
      onPointerUp={(e) => {
        const s = start.current
        start.current = null
        const p = point(e)
        if (s && p) stream.send(gesture(s, p, e.timeStamp - s.at))
      }}
      onKeyDown={(e: KeyboardEvent<HTMLDivElement>) => {
        if (!keys) return
        const input = keyInput(e.key, e.ctrlKey, e.metaKey)
        if (!input) return
        e.preventDefault()
        stream.send(input)
      }}
    >
      <ScreenFrame stream={stream} />
    </div>
  )
}

function NewDeviceDialog({
  open,
  servers,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  servers: readonly ServerDevices[]
  onOpenChange: (o: boolean) => void
  onCreated: (d: Device) => void
}) {
  const [kind, setKind] = useState<Device["kind"]>("phone")
  const [start, setStart] = useState(true)
  const [server, setServer] = useState("")
  const [error, setError] = useState<string>()
  const [extras, setExtras] = useState<ReadonlySet<ExtraName>>(new Set())
  const [accepted, setAccepted] = useState(false)
  const catalog = useQuery(`extras-catalog:${open}`, () => (open ? extrasCatalog() : Promise.resolve([])))
  const online = servers.filter((s) => s.state === "online")
  const target = online.some((s) => s.id === server) ? server : ""
  const extrasReq = target ? {} : createRequest(extras, catalog.data, accepted)
  const openChange = (o: boolean) => {
    if (!o) {
      setExtras(new Set())
      setAccepted(false)
    }
    onOpenChange(o)
  }
  return (
    <Dialog open={open} onOpenChange={openChange}>
      <DialogContent {...kitProps.dialogContent} title={t("devices.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const name = formText(e.currentTarget, "name").trim()
            ;(target
              ? serversDevicesCreate({ server: target, name, kind, start })
              : devicesCreate({ name, kind, start, ...extrasReq })
            )
              .then((d) => {
                openChange(false)
                onCreated(d)
              })
              .catch((err: unknown) => setError(errorText(err)))
          }}
        >
          <Field label={t("devices.new.name")}>
            <Input name="name" required maxLength={64} defaultValue="Pixel" />
          </Field>
          {online.length > 0 ? (
            <Field label={t("devices.new.server")}>
              <Select value={target || "self"} onValueChange={(v) => setServer(v === "self" ? "" : v)}>
                <SelectTrigger />
                <SelectContent>
                  <SelectItem value="self">{t("devices.new.thisServer")}</SelectItem>
                  {online.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      <bdi>{s.name}</bdi>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          ) : null}
          <Field label={t("devices.new.kind.label")}>
            <Select value={kind} onValueChange={(v) => setKind(v === "tablet" ? "tablet" : "phone")}>
              <SelectTrigger />
              <SelectContent>
                <SelectItem value="phone">{t("devices.new.kind.phone")}</SelectItem>
                <SelectItem value="tablet">{t("devices.new.kind.tablet")}</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <SwitchRow label={t("devices.new.start")} checked={start} onCheckedChange={setStart} />
          {target ? (
            <p className="text-muted-foreground">{t("devices.extras.new.joinedServer")}</p>
          ) : (
            <ExtrasPicker
              catalog={catalog.data}
              selected={extras}
              accepted={accepted}
              onSelected={setExtras}
              onAccepted={setAccepted}
            />
          )}
          {error ? <p className="text-danger">{error}</p> : null}
          <Button type="submit" variant="primary" disabled={extrasReq === undefined}>
            {t("devices.new.create")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function DeleteDialog({
  device,
  onOpenChange,
  onDeleted,
}: {
  device: Device | undefined
  onOpenChange: (o: boolean) => void
  onDeleted: () => void
}) {
  const [error, setError] = useState<string>()
  return (
    <Dialog open={device !== undefined} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("devices.delete.title", { name: device?.name ?? "" })}
        description={t("devices.delete.description")}
        footer={
          <Button
            variant="danger"
            onClick={() => {
              if (!device) return
              devicesDelete({ id: device.id })
                .then(() => {
                  onOpenChange(false)
                  onDeleted()
                })
                .catch((err: unknown) => setError(errorText(err)))
            }}
          >
            {t("devices.delete.confirm")}
          </Button>
        }
      >
        {error ? <p className="text-danger">{error}</p> : null}
      </DialogContent>
    </Dialog>
  )
}

async function readBase64(file: File): Promise<string> {
  const buf = new Uint8Array(await file.arrayBuffer())
  let out = ""
  for (let i = 0; i < buf.length; i += 0x8000) out += String.fromCharCode(...buf.subarray(i, i + 0x8000))
  return btoa(out)
}

function gb(n: number): string {
  return (n / 1e9).toFixed(1)
}

function isCamera(v: string): v is DevicePrefs["camera"] {
  return v === "back" || v === "front" || v === "both"
}

const GRANTS = ["default", "all", "off"] as const

function CameraInput({
  device,
  running,
  prefs,
  onPrefs,
}: {
  device: Device
  running: boolean
  prefs: DevicePrefs | undefined
  onPrefs: (p: DevicePrefsPatch) => void
}) {
  const [status, setStatus] = useState<CameraInputStatus>("idle")
  const [reason, setReason] = useState<string>()
  const [file, setFile] = useState<File>()
  const [pending, setPending] = useState(false)
  const picker = useRef<HTMLInputElement>(null)
  const feed = useRef<(() => void) | null>(null)
  useEffect(() => () => feed.current?.(), [])
  const mode = prefs?.cameraMode ?? "test-card"
  const camera = prefs?.camera ?? "back"
  const fail = (err: unknown) => {
    setStatus("error")
    setReason(errorText(err))
  }
  const stopFeed = () => {
    const stop = feed.current
    feed.current = null
    stop?.()
  }
  const start = () => {
    setReason(undefined)
    setPending(true)
    let run: Promise<unknown>
    if (mode === "live") {
      run = startCameraFeed(device.id, camera, (why) => {
        feed.current = null
        setStatus(why === "stopped" ? "idle" : why)
      }).then((stop) => {
        feed.current = stop
        setStatus("active")
      })
    } else if (mode === "file") {
      if (!file) {
        setPending(false)
        return
      }
      run = readBase64(file)
        .then((data) => devicesCameraSet({ id: device.id }, { camera, source: "image", data }))
        .then(() => setStatus("active"))
    } else {
      run = devicesCameraSet({ id: device.id }, { camera, source: mode === "none" ? "black" : "bars" }).then(() =>
        setStatus("active"),
      )
    }
    run.catch(fail).finally(() => setPending(false))
  }
  const stop = () => {
    stopFeed()
    setPending(true)
    devicesCameraSet({ id: device.id }, { camera, source: "bars" })
      .then(() => setStatus("idle"))
      .catch(fail)
      .finally(() => setPending(false))
  }
  return (
    <>
      <CameraInputCard
        {...kitProps.cameraInputCard}
        mode={mode}
        onModeChange={(m) => {
          stopFeed()
          setStatus("idle")
          onPrefs({ cameraMode: m })
        }}
        status={status}
        errorReason={reason}
        cameras={[
          { id: "back", label: t("devices.camera.back") },
          { id: "front", label: t("devices.camera.front") },
          { id: "both", label: t("devices.camera.both") },
        ]}
        camera={camera}
        onCameraChange={(c) => {
          if (!isCamera(c)) return
          stopFeed()
          setStatus("idle")
          onPrefs({ camera: c })
        }}
        fileName={file?.name}
        fileKind="image"
        onChooseFile={() => picker.current?.click()}
        onStart={start}
        onStop={stop}
        pending={pending}
        disabledReason={running ? undefined : t("devices.camera.asleepReason")}
      />
      <input
        ref={picker}
        type="file"
        accept={CAMERA_TYPES.join(",")}
        hidden
        onChange={(e) => {
          const f = e.currentTarget.files?.[0]
          e.currentTarget.value = ""
          if (!f) return
          if (cameraFileProblem(f)) {
            setStatus("error")
            setReason(t("devices.camera.badFile"))
            return
          }
          setFile(f)
          setStatus("idle")
          setReason(undefined)
        }}
      />
    </>
  )
}

function Inspector({
  device,
  server,
  running,
  display,
  displays,
  prefs,
  driver,
  onPrefs,
  onControl,
  onDisplayChange,
  onChanged,
}: {
  device: Device
  server: string | undefined
  running: boolean
  display: number
  displays: readonly DeviceDisplay[]
  prefs: DevicePrefs | undefined
  driver: Driver
  onPrefs: (p: DevicePrefsPatch) => void
  onControl: (c: DeviceControl) => void
  onDisplayChange: (id: number) => void
  onChanged: () => void
}) {
  const snapshots = useQuery(`device-snapshots:${device.id}`, () => devicesSnapshotsList({ id: device.id }))
  const apps = useQuery(`device-apps:${device.id}:${running}`, () =>
    running ? devicesAppsList({ id: device.id }) : Promise.resolve([]),
  )
  const notes = useQuery(
    `device-notes:${device.id}:${running}`,
    () => (running ? devicesNotificationsList({ id: device.id }) : Promise.resolve([])),
    running ? 10_000 : 0,
  )
  const state = useQuery(`device-state:${device.id}:${running}`, () =>
    running ? devicesState({ id: device.id }) : Promise.resolve(undefined),
  )
  const storage = useQuery(`device-storage:${device.id}:${running}`, () => devicesStorage({ id: device.id }))
  const [error, setError] = useState<string>()
  const [note, setNote] = useState<string>()
  const [updating, setUpdating] = useState(false)
  const act = (p: Promise<unknown>, after: () => void) => {
    p.then(after).catch((err: unknown) => setError(errorText(err)))
  }
  const sections = useMemo(
    () => [
      {
        id: "apps",
        apps: (apps.data ?? []).map((a): LauncherApp => ({
          id: a.package,
          name: a.label || a.package,
          system: a.system,
          src: `/api/v1/devices/${encodeURIComponent(device.id)}/apps/${encodeURIComponent(a.package)}/icon`,
        })),
      },
    ],
    [apps.data, device.id],
  )
  const location = (on: boolean) => {
    setError(undefined)
    if (!on) {
      act(devicesSettings({ id: device.id }, { reset: ["location"] }), state.reload)
      return
    }
    navigator.geolocation.getCurrentPosition(
      (p) =>
        act(
          devicesSettings(
            { id: device.id },
            { location: { latitude: p.coords.latitude, longitude: p.coords.longitude, accuracy: p.coords.accuracy } },
          ),
          state.reload,
        ),
      () => setError(t("devices.location.denied")),
    )
  }
  const updateImage = () => {
    setUpdating(true)
    setError(undefined)
    setNote(undefined)
    devicesImageUpdate({ id: device.id })
      .then((u) => {
        if (u.rolledBack) setNote(t("devices.image.rolledBack", { from: u.from }))
        else setNote(u.changed ? t("devices.image.updated", { from: u.from, to: u.to }) : t("devices.image.current"))
        onChanged()
      })
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setUpdating(false))
  }
  const r = device.resources
  const st = storage.data
  const percent = st ? storagePercent(st.dataBytes, st.dataTotal) : undefined
  const asleep = running ? undefined : t("devices.keyboard.asleepReason")
  const details = (
    <>
      <KeyValueRow label={t("devices.details.status")} value={statusDot(device)} />
      {server ? <KeyValueRow label={t("devices.details.server")} value={<bdi>{server}</bdi>} /> : null}
      <KeyValueRow label={t("devices.details.image")} value={device.image ?? "—"} mono />
      <KeyValueRow label={t("devices.details.id")} value={device.id} mono />
      <KeyValueRow
        label={t("devices.details.resources")}
        value={
          r.cpuMillis || r.memoryMiB
            ? t("devices.details.resourcesValue", {
                cpu: r.cpuMillis ? r.cpuMillis / 1000 : "∞",
                memory: r.memoryMiB ? `${r.memoryMiB} MiB` : "∞",
              })
            : t("devices.details.unlimited")
        }
      />
      <KeyValueRow label={t("devices.details.created")} value={dateTime(Date.parse(device.created) / 1000)} />
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
        <Button size="sm" variant="flat" onClick={updateImage} disabled={updating || device.state === "missing"}>
          {t("devices.image.update")}
        </Button>
        {note ? (
          <p className="min-w-0 text-muted-foreground" role="status">
            {note}
          </p>
        ) : null}
      </div>
    </>
  )
  return (
    <DeviceInspector
      {...kitProps.deviceInspector}
      mode={prefs?.mode ?? "on-demand"}
      onModeChange={(mode) => onPrefs({ mode })}
      details={details}
      idleTimeout={(prefs?.idleMinutes ?? 0) * 60}
      onIdleTimeoutChange={(seconds) => onPrefs({ idleMinutes: Math.round(seconds / 60) })}
      control={driver.driver}
      onControlChange={onControl}
      controlDisabledReason={running ? undefined : t("devices.control.asleepReason")}
      keyboardMode={prefs?.keyboardMode ?? "device"}
      onKeyboardModeChange={(keyboardMode) => onPrefs({ keyboardMode })}
      keyboardDisabledReason={asleep}
      disabled={!prefs}
    >
      <InspectorGroup title={t("devices.inputs.title")}>
        <InspectorBox>
          <SwitchRow
            label={t("devices.inputs.forwardNotifications")}
            checked={prefs?.forwardNotifications ?? false}
            disabled={!prefs}
            onCheckedChange={(forwardNotifications) => onPrefs({ forwardNotifications })}
          />
          <SegmentedRow
            label={t("devices.inputs.grantPermissions.label")}
            aria-label={t("devices.inputs.grantPermissions.label")}
            value={prefs?.grantPermissions ?? "default"}
            disabled={!prefs}
            options={GRANTS.map((g) => ({ value: g, label: t(`devices.inputs.grantPermissions.${g}`) }))}
            onValueChange={(v) => {
              const grantPermissions = GRANTS.find((g) => g === v)
              if (grantPermissions) onPrefs({ grantPermissions })
            }}
          />
          <SwitchRow
            label={t("devices.inputs.location")}
            checked={state.data?.location !== undefined}
            disabled={!running}
            onCheckedChange={location}
          />
        </InspectorBox>
      </InspectorGroup>
      <WakeInput prefs={prefs} onPrefs={onPrefs} />
      <InspectorGroup>
        <CameraInput device={device} running={running} prefs={prefs} onPrefs={onPrefs} />
      </InspectorGroup>
      <InspectorGroup title={t("devices.storage.title")}>
        <InspectorBox>
          {st && st.dataTotal && percent !== undefined ? (
            <div className="grid gap-1.5">
              <span className="min-w-0 tabular-nums">
                {t("devices.storage.usage", { used: gb(st.dataBytes), total: gb(st.dataTotal) })}
              </span>
              <Meter
                value={percent}
                label={t("devices.storage.meterLabel", { name: device.name })}
                valueText={t("devices.storage.usage", { used: gb(st.dataBytes), total: gb(st.dataTotal) })}
                thresholds={{ warn: 0.8, danger: 0.95 }}
              />
            </div>
          ) : (
            <p className="text-muted-foreground tabular-nums">
              {st && st.source !== "none"
                ? t("devices.storage.used", { size: bytes(st.dataBytes) })
                : t("devices.storage.unknown")}
            </p>
          )}
        </InspectorBox>
      </InspectorGroup>
      {running && displays.length > 1 ? (
        <InspectorGroup title={t("devices.display.label")}>
          <SegmentedControl
            aria-label={t("devices.display.label")}
            value={String(display)}
            onValueChange={(v) => onDisplayChange(Number(v))}
          >
            {displays.map((d) => (
              <SegmentedControlItem key={d.id} value={String(d.id)}>
                {d.id === 0 ? t("devices.display.main") : t("devices.display.popcan", { id: d.id })}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        </InspectorGroup>
      ) : null}
      {running ? (
        <InspectorGroup>
          <LauncherGrid
            {...kitProps.launcherGrid}
            label={t("devices.launcher.label", { name: device.name })}
            variant="panel"
            sections={sections}
            loading={apps.loading && !apps.data}
            onOpen={(a) => act(devicesAppsLaunch({ id: device.id, package: a.id }, { display }), () => undefined)}
            onStop={(a) => act(devicesAppsStop({ id: device.id, package: a.id }), () => undefined)}
            onUninstall={(a) => act(devicesPackagesUninstall({ id: device.id, package: a.id }), apps.reload)}
          />
        </InspectorGroup>
      ) : null}
      {running ? (
        <InspectorGroup title={t("devices.notifications.title")}>
          <InspectorBox>
            {(notes.data ?? []).length === 0 ? (
              <p className="text-muted-foreground">{t("devices.notifications.empty")}</p>
            ) : (
              (notes.data ?? []).map((n) => (
                <div key={n.key} className="flex min-w-0 items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="truncate font-medium" dir="auto">
                      {n.appLabel || n.package}
                    </p>
                    <p className="truncate text-muted-foreground" dir="auto">
                      {n.title || n.text}
                    </p>
                  </div>
                  <div className="flex shrink-0 gap-1">
                    {n.hasContentIntent ? (
                      <Button
                        size="sm"
                        variant="flat"
                        onClick={() => act(devicesNotificationsOpen({ id: device.id, key: n.key }), notes.reload)}
                      >
                        {t("devices.notifications.open")}
                      </Button>
                    ) : null}
                    {n.clearable ? (
                      <Button
                        size="sm"
                        variant="flat"
                        onClick={() => act(devicesNotificationsDismiss({ id: device.id, key: n.key }), notes.reload)}
                      >
                        {t("devices.notifications.dismiss")}
                      </Button>
                    ) : null}
                  </div>
                </div>
              ))
            )}
          </InspectorBox>
        </InspectorGroup>
      ) : null}
      {running ? (
        <InspectorGroup title={t("devices.browser.title")}>
          <InspectorBox>
            <DeviceBrowser device={device} display={display} />
          </InspectorBox>
        </InspectorGroup>
      ) : null}
      <ExtrasSection device={device} running={running} />
      <InspectorGroup title={t("devices.logs.title")}>
        <InspectorBox>
          <DeviceLogs device={device} running={running} />
        </InspectorBox>
      </InspectorGroup>
      <InspectorGroup title={t("devices.snapshot.title")}>
        <InspectorBox>
          {running ? <p className="text-muted-foreground">{t("devices.snapshot.needsStop")}</p> : null}
          {(snapshots.data ?? []).length === 0 ? (
            <p className="text-muted-foreground">{t("devices.snapshot.empty")}</p>
          ) : (
            (snapshots.data ?? []).map((s) => (
              <div key={s.id} className="flex min-w-0 items-center justify-between gap-2">
                <div className="min-w-0">
                  <p className="truncate" dir="auto">
                    {s.name}
                  </p>
                  <p className="text-muted-foreground tabular-nums">{dateTime(Date.parse(s.created) / 1000)}</p>
                </div>
                <div className="flex shrink-0 gap-1">
                  <Button
                    size="sm"
                    variant="flat"
                    disabled={running}
                    onClick={() =>
                      act(devicesSnapshotsRestore({ id: device.id, snapshot: s.id }), () => {
                        snapshots.reload()
                        onChanged()
                      })
                    }
                  >
                    {t("devices.snapshot.restore")}
                  </Button>
                  <Button
                    size="sm"
                    variant="flat"
                    onClick={() => act(devicesSnapshotsDelete({ id: device.id, snapshot: s.id }), snapshots.reload)}
                  >
                    {t("devices.snapshot.delete")}
                  </Button>
                </div>
              </div>
            ))
          )}
        </InspectorBox>
      </InspectorGroup>
      {error ? (
        <p role="alert" className="text-danger">
          {error}
        </p>
      ) : null}
    </DeviceInspector>
  )
}

export default function DevicesPage({ match }: RouteProps) {
  const list = useQuery("devices", () => devicesList(), 5_000)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<Device>()
  const [chosenDisplay, setChosenDisplay] = useState<number>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const others = useQuery("servers-devices", () => serversDevices(), 5_000)
  const devices = allDevices(list.data ?? [], others.data ?? [])
  const picked = pickDevice(devices, match.params["id"])
  const device = picked?.device
  const reload = () => {
    list.reload()
    others.reload()
  }
  const running = device?.state === "running"
  const live = device?.state === "running" && device.connected
  const displays = useQuery(`device-displays:${device?.id ?? ""}:${live}`, () =>
    device && live ? devicesDisplaysList({ id: device.id }) : Promise.resolve([]),
  )
  const display = pickDisplay(displays.data, chosenDisplay)
  const prefs = useQuery(
    `device-prefs:${device?.id ?? ""}`,
    () => (device ? devicesPrefsGet({ id: device.id }) : Promise.resolve(undefined)),
    30_000,
  )
  const slots = useQuery(
    `device-slots:${device?.id ?? ""}:${live}`,
    () => (device && live ? slotsGet({ id: device.id }) : Promise.resolve(undefined)),
    live ? 5_000 : 0,
  )
  const driver = driverOf(slots.data)
  const [soundFor, setSoundFor] = useState<string>()
  const soundStop = useRef<(() => void) | null>(null)
  useEffect(
    () => () => {
      soundStop.current?.()
      soundStop.current = null
    },
    [],
  )
  const setSound = (on: boolean) => {
    soundStop.current?.()
    soundStop.current = null
    if (!on || !device) {
      setSoundFor(undefined)
      return
    }
    const id = device.id
    setSoundFor(id)
    soundStop.current = startDeviceAudio(id, (why) => {
      soundStop.current = null
      setSoundFor((cur) => (cur === id ? undefined : cur))
      if (why === "error") setError(t("devices.sound.failed"))
      if (why === "unsupported") setError(t("devices.sound.unsupported"))
    })
  }
  const stream = useDeviceStream(
    device?.id,
    display,
    live,
    device?.features.includes("screen") ?? false,
    streamFps(prefs.data?.mode),
  )
  const setPrefs = (patch: DevicePrefsPatch) => {
    if (!device) return
    setError(undefined)
    devicesPrefsUpdate({ id: device.id }, patch)
      .then(prefs.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const setControl = (c: DeviceControl) => {
    if (!device) return
    setError(undefined)
    slotsAction({ id: device.id, display: 0, action: c === "you" ? "takeover" : "release" })
      .then(slots.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const act = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.then(reload)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  const rotate = () => {
    if (!device) return
    act(
      devicesState({ id: device.id }).then((st) => {
        const i = Math.max(
          0,
          ROTATIONS.findIndex((r) => r === st.rotation),
        )
        return devicesSettings({ id: device.id }, { rotation: ROTATIONS[(i + 1) % ROTATIONS.length] })
      }),
    )
  }
  const screenshot = () => {
    if (!device) return
    window.open(
      `/api/v1/devices/${encodeURIComponent(device.id)}/displays/${display}/screenshot`,
      "_blank",
      "noopener,noreferrer",
    )
  }
  const newDisplay = () => {
    if (!device) return
    act(
      devicesDisplaysCreate({ id: device.id }, {}).then((d) => {
        setChosenDisplay(d.id)
        displays.reload()
      }),
    )
  }
  const power = () => {
    if (!device) return
    act(running ? devicesStop({ id: device.id }) : devicesStart({ id: device.id }))
  }
  const snapshot = () => {
    if (!device) return
    act(
      devicesSnapshotsCreate(
        { id: device.id },
        { name: t("devices.snapshot.default", { date: new Date().toISOString().slice(0, 16).replace("T", " ") }) },
      ),
    )
  }

  if (list.error && !list.data) {
    return (
      <PageShell section="devices" title={t("shell.section.devices")}>
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      </PageShell>
    )
  }

  const newButton = (
    <IconButton label={t("devices.new.open")} onClick={() => setCreating(true)}>
      <Plus aria-hidden />
    </IconButton>
  )
  const dialogs = (
    <>
      <NewDeviceDialog
        open={creating}
        servers={others.data ?? []}
        onOpenChange={setCreating}
        onCreated={(d) => {
          reload()
          navigate(`/devices/${d.id}`)
        }}
      />
      <DeleteDialog
        device={deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        onDeleted={() => {
          reload()
          navigate("/devices", true)
        }}
      />
    </>
  )

  if (!device) {
    const away = isRemote(match.params["id"] ?? "")
    if (away) {
      return (
        <PageShell section="devices" title={t("shell.section.devices")} actions={newButton}>
          {others.loading || others.data?.some((s) => s.state === "connecting") ? null : (
            <Empty
              icon={<Smartphone />}
              title={t("devices.away.title")}
              description={t("devices.away.description")}
              action={<Button onClick={() => navigate("/devices")}>{t("devices.away.back")}</Button>}
            />
          )}
          {dialogs}
        </PageShell>
      )
    }
    return (
      <PageShell section="devices" title={t("shell.section.devices")} actions={newButton}>
        {list.loading ? null : (
          <Empty
            icon={<Smartphone />}
            title={t("devices.empty.title")}
            description={t("devices.empty.description")}
            action={
              <Button variant="primary" onClick={() => setCreating(true)}>
                {t("devices.new.open")}
              </Button>
            }
          />
        )}
        {dialogs}
      </PageShell>
    )
  }

  const tabs =
    devices.length > 1 ? (
      <SegmentedControl
        aria-label={t("devices.tabs.label")}
        value={device.id}
        onValueChange={(v) => {
          setChosenDisplay(undefined)
          setSound(false)
          navigate(`/devices/${v}`)
        }}
      >
        {devices.map(({ device: d, server }) => (
          <SegmentedControlItem key={d.id} value={d.id}>
            <bdi>{server ? t("devices.tabs.remote", { name: d.name, server }) : d.name}</bdi>
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ) : undefined

  const actions = (
    <>
      {newButton}
      <IconButton label={t("devices.actions.power")} onClick={power} disabled={busy || device.state === "missing"}>
        <Power aria-hidden />
      </IconButton>
      <IconButton label={t("devices.actions.snapshot")} onClick={snapshot} disabled={busy || running}>
        <Camera aria-hidden />
      </IconButton>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <IconButton label={t("common.action.more")}>
            <Ellipsis aria-hidden />
          </IconButton>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={!running} onSelect={rotate}>
            <RotateCw aria-hidden />
            {t("devices.menu.rotate")}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!running} onSelect={screenshot}>
            <Camera aria-hidden />
            {t("devices.menu.screenshot")}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!running} onSelect={newDisplay}>
            <Monitor aria-hidden />
            {t("devices.menu.newDisplay")}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={busy} onSelect={() => act(devicesRestart({ id: device.id }))}>
            <Power aria-hidden />
            {t("devices.menu.restart")}
          </DropdownMenuItem>
          <DropdownMenuItem tone="danger" onSelect={() => setDeleting(device)}>
            <Trash2 aria-hidden />
            {t("devices.menu.delete")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )

  let overlay
  if (device.state === "stopped") {
    overlay = (
      <StageOverlay {...kitProps.stageOverlay} state="asleep" description={t("devices.stage.stopped")} onWake={power} />
    )
  } else if (device.state === "starting") {
    overlay = <StageOverlay {...kitProps.stageOverlay} state="waking" />
  } else if (device.state === "failed" || device.state === "missing") {
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="failed"
        description={t(device.state === "failed" ? "devices.stage.failed" : "devices.stage.missing")}
        error={error}
        onRetry={device.state === "failed" ? () => act(devicesRestart({ id: device.id })) : undefined}
        retrying={busy}
      />
    )
  } else if (stream.status === "unsupported") {
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="failed"
        description={t("devices.stage.unsupported")}
        onRetry={newDisplay}
        retryLabel={t("devices.stage.createDisplay")}
        retrying={busy}
      />
    )
  } else if (stream.status !== "live") {
    overlay = (
      <StageOverlay {...kitProps.stageOverlay} state={stream.status === "closed" ? "reconnecting" : "connecting"} />
    )
  }

  const disabledReason = running ? undefined : t("devices.stage.stopped")
  const controls = (
    <StageControls
      {...kitProps.stageControls}
      onBack={() => stream.send({ type: "key", code: KEY_BACK })}
      onHome={() => stream.send({ type: "key", code: KEY_HOME })}
      onRecents={() => stream.send({ type: "key", code: KEY_RECENTS })}
      onPower={() => stream.send({ type: "key", code: KEY_POWER })}
      onRotate={rotate}
      onScreenshot={screenshot}
      sound={soundFor === device.id}
      onSoundChange={setSound}
      disabledReasons={{
        sound: !device.features.includes("audioOut")
          ? t("devices.sound.unsupported")
          : audioAvailable()
            ? undefined
            : t("devices.sound.browser"),
      }}
      keyboardMode={prefs.data?.keyboardMode ?? "device"}
      onKeyboardModeChange={(keyboardMode) => setPrefs({ keyboardMode })}
      disabledReason={disabledReason}
    />
  )

  return (
    <PageShell
      section="devices"
      title={<bdi>{device.name}</bdi>}
      subtitle={error ?? t(`devices.status.${device.state}`)}
      tabs={tabs}
      actions={actions}
      inspector={
        <Inspector
          key={device.id}
          device={device}
          server={picked?.server}
          running={running && device.connected}
          display={display}
          displays={displays.data ?? []}
          prefs={prefs.data}
          driver={driver}
          onPrefs={setPrefs}
          onControl={setControl}
          onDisplayChange={setChosenDisplay}
          onChanged={reload}
        />
      }
      inspectorLabel={t("devices.details.label")}
      status={t("devices.status.summary", {
        name: device.name,
        status: running && device.connected ? "online" : "asleep",
      })}
    >
      <DeviceStage
        key={`${device.id}:${display}`}
        label={t("devices.stage.label", { name: device.name })}
        kind={device.kind}
        aspectRatio={stream.size ? stream.size.width / stream.size.height : undefined}
        overlay={overlay}
        badge={
          live ? (
            <StageBadge
              {...kitProps.stageBadge}
              driver={driver.driver}
              agent={driver.agent}
              action={
                driver.driver === "agent" ? (
                  <Button size="sm" variant="flat" onClick={() => setControl("you")}>
                    {t("devices.stage.takeOver")}
                  </Button>
                ) : undefined
              }
            />
          ) : undefined
        }
        controls={controls}
      >
        {running ? (
          <Screen
            stream={stream}
            label={t("devices.stage.label", { name: device.name })}
            keys={forwardsKeys(prefs.data?.keyboardMode)}
          />
        ) : null}
      </DeviceStage>
      {dialogs}
    </PageShell>
  )
}
