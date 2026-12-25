import { Button, DeviceStage, LoadError, StageBadge } from "@popcan/ui"
import { useSyncExternalStore } from "react"
import { deviceGet, slotsAction, slotsGet, type Device } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, useAct } from "../lib/act"
import { useDeviceStream } from "../lib/device-stream"
import { canGiveBack, driverOf, WATCH_FPS } from "../lib/devices-model"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { phonePath } from "./phone-view"
import { ScreenFrame } from "./screen-frame"

const WIDE = "(min-width: 64rem)"

function onWidth(listener: () => void) {
  const query = window.matchMedia(WIDE)
  query.addEventListener("change", listener)
  return () => query.removeEventListener("change", listener)
}

/** Whether Develop shows all its parts at once, as the kit's frame decides. */
export function useWide(): boolean {
  return useSyncExternalStore(
    onWidth,
    () => window.matchMedia(WIDE).matches,
    () => true,
  )
}

function Preview({ device, display }: { device: Device; display: number }) {
  const live = device.state === "running" && device.connected
  const stream = useDeviceStream(display, live, device.features.includes("screen"), WATCH_FPS, "agent")
  const slots = useQuery(
    `skills-slots:${live}`,
    () => (live ? slotsGet() : Promise.resolve(undefined)),
    live ? 5000 : 0,
  )
  const { busy, error, act } = useAct(slots.reload)
  const driver = driverOf(slots.data, display)
  const yours = driver.driver === "you"
  const back = canGiveBack(slots.data, display)
  const state = !live
    ? device.state === "running"
      ? t("devices.status.connecting")
      : t(`devices.status.${device.state}`)
    : stream.status === "unsupported"
      ? t("devices.stage.unsupported")
      : t("devices.status.connecting")
  const open = () => navigate(phonePath("main", display))
  const label = t("agentp.screen.open", { name: t("shell.section.phone") })
  return (
    <div className="flex h-full min-h-96 min-w-0 flex-col">
      <div className="min-h-0 min-w-0 flex-1">
        <DeviceStage
          look="quiet"
          label={t("agentp.screen.title")}
          kind={device.kind}
          aspectRatio={stream.size ? stream.size.width / stream.size.height : undefined}
          outline={live && !yours ? "agent" : "none"}
          badge={
            live && slots.data ? (
              <StageBadge
                {...kitProps.stageBadge}
                driver={driver.driver}
                agent={driver.agent}
                action={
                  yours && !back ? undefined : (
                    <Button
                      size="sm"
                      variant="flat"
                      disabled={busy !== undefined}
                      onClick={() =>
                        act("slot", () => slotsAction({ display, action: yours ? "release" : "takeover" }))
                      }
                    >
                      {t(yours ? "apps.phone.screen.giveBack" : "devices.stage.takeOver")}
                    </Button>
                  )
                }
              />
            ) : undefined
          }
        >
          <button
            type="button"
            aria-label={label}
            onClick={open}
            className="flex size-full min-w-0 cursor-pointer items-center justify-center rounded-[inherit] outline-hidden focus-visible:inset-ring-2 focus-visible:inset-ring-ring"
          >
            {live && stream.status === "live" ? (
              <ScreenFrame stream={stream} />
            ) : (
              <span role="status" className="px-3 text-center text-xs text-stage-foreground">
                {state}
              </span>
            )}
          </button>
        </DeviceStage>
      </div>
      <div className="grid min-w-0 shrink-0 gap-1.5 border-t border-border p-3">
        <ErrorLine text={error} />
        <p className="text-xs text-muted-foreground">{t("agentp.screen.hint")}</p>
        <Button size="sm" className="justify-self-start" onClick={open}>
          {label}
        </Button>
      </div>
    </div>
  )
}

/** The screen the skill works on, to look at while its code is open. */
export function SkillPhone({ display }: { display: number }) {
  const device = useQuery("skills-device", () => deviceGet(), 10_000)
  if (device.data) return <Preview key={display} device={device.data} display={display} />
  if (device.error) return <LoadError {...kitProps.loadError} onRetry={device.reload} />
  return (
    <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
      {t("app.loading")}
    </p>
  )
}
