import { Button, Callout, MoreMenu, StatusDot, type Status } from "@popcan/ui"
import { Power, RotateCw } from "lucide-react"
import { useState } from "react"
import { createPortal } from "react-dom"
import { deviceFault, deviceRestart, deviceStart, deviceStop } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { bytes, when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { useLineEnd } from "../../shell/item-head"
import {
  downloadText,
  faultText,
  hasFault,
  needsStart,
  phoneLine,
  phoneTrouble,
  troubleText,
  type PhoneTrouble,
} from "../apps-model"
import { Confirm, WorkNote, type PhoneProps } from "./parts"

const FAULT_MS = 30_000

const ASKS = {
  stop: { title: "apps.phone.stop.title", text: "apps.phone.stop.text", label: "apps.phone.stop.action" },
  restart: { title: "apps.phone.restart.title", text: "apps.phone.restart.text", label: "common.action.restart" },
} as const

type Ask = keyof typeof ASKS

const DOTS: Record<PhoneTrouble, Status> = {
  off: "off",
  stopped: "off",
  starting: "busy",
  failed: "error",
  missing: "error",
  silent: "warn",
}

/** Whether the phone is on, what is wrong with it, and the ways to change that. */
export function PhonePower({ device, overview, reload }: Pick<PhoneProps, "device" | "overview" | "reload">) {
  const now = useNow(60_000)
  const end = useLineEnd()
  const [asked, setAsked] = useState<Ask>()
  const { busy, error, act } = useAct(reload)
  const trouble = phoneTrouble(overview.phone)
  const { download } = device
  const comes = downloadText(download, device.desired === "stopped")
  const waits = comes !== undefined && device.desired === "running"
  const down = hasFault(trouble) && !waits
  const fault = useQuery(
    `device-fault:${trouble ?? ""}`,
    () => (down ? deviceFault() : Promise.resolve(undefined)),
    down ? FAULT_MS : 0,
  ).data
  const why = faultText(fault)
  const on = device.state === "running" || device.state === "starting"
  const working = busy !== undefined || device.work !== undefined
  const failed = trouble === "failed" || trouble === "missing"
  const run = (ask: Ask) => {
    setAsked(undefined)
    act(ask, () => (ask === "stop" ? deviceStop() : deviceRestart()))
  }
  return (
    <div className="grid min-w-0 gap-3">
      {end
        ? createPortal(
            on ? (
              <MoreMenu
                label={kitProps.pageHeader.moreLabel}
                size="md"
                items={[
                  {
                    id: "restart",
                    label: t("common.action.restart"),
                    icon: <RotateCw aria-hidden />,
                    disabled: working,
                    onSelect: () => setAsked("restart"),
                  },
                  {
                    id: "stop",
                    label: t("apps.phone.stop.action"),
                    icon: <Power aria-hidden />,
                    disabled: working,
                    onSelect: () => setAsked("stop"),
                  },
                ]}
              />
            ) : null,
            end,
          )
        : null}
      {trouble || !on ? (
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
          <p className="flex min-w-0 flex-1 basis-52 items-center gap-2 text-sm text-muted-foreground">
            <StatusDot status={trouble ? DOTS[waits ? "starting" : trouble] : "ok"} label={null} />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              {trouble === "off" && device.offSince
                ? t("apps.phone.offSince", { time: when(device.offSince, now) })
                : waits
                  ? comes.title
                  : phoneLine(overview.phone)}
            </span>
          </p>
          {!on && !waits && needsStart(trouble) ? (
            <Button
              variant="neutral"
              loading={busy === "start"}
              disabled={working}
              onClick={() => act("start", () => (device.state === "failed" ? deviceRestart() : deviceStart()))}
            >
              <Power aria-hidden />
              {t(failed ? "common.action.retry" : "apps.phone.turnOn")}
            </Button>
          ) : null}
        </div>
      ) : null}
      {comes ? (
        <Callout tone={comes.failed ? "warn" : "neutral"} title={comes.title}>
          {comes.text}
          {download && !comes.failed ? (
            <p className="mt-1 tabular-nums">
              {download.total
                ? t("setup.power.size", { done: bytes(download.bytes), total: bytes(download.total) })
                : t("setup.power.sizeUnknown", { done: bytes(download.bytes) })}
            </p>
          ) : null}
        </Callout>
      ) : null}
      {trouble && !device.work && !waits ? (
        <Callout
          tone={failed ? "danger" : "neutral"}
          role={trouble === "failed" ? "alert" : "status"}
          title={device.gaveUp ? t("apps.phone.gaveUp") : troubleText(trouble).title}
        >
          {device.gaveUp ? t("apps.phone.gaveUpText") : troubleText(trouble).text}
          {why ? <p className="mt-2 [overflow-wrap:anywhere]">{why}</p> : null}
          {why && fault && fault.lines.length > 0 ? (
            <details className="mt-1.5">
              <summary className="cursor-pointer">{t("apps.phone.fault.lines")}</summary>
              <pre dir="ltr" className="mt-1.5 max-h-60 overflow-auto font-mono text-xs whitespace-pre-wrap">
                {fault.lines.join("\n")}
              </pre>
            </details>
          ) : null}
        </Callout>
      ) : null}
      <WorkNote device={device} />
      <ErrorLine text={error} />
      {asked ? (
        <Confirm
          title={t(ASKS[asked].title)}
          text={t(ASKS[asked].text)}
          label={t(ASKS[asked].label)}
          danger={asked === "stop"}
          onConfirm={() => run(asked)}
          onClose={() => setAsked(undefined)}
        />
      ) : null}
    </div>
  )
}
