import { Button, Callout, StatusDot, type Status } from "@popcan/ui"
import { Power, RotateCw } from "lucide-react"
import { useState } from "react"
import { deviceFault, deviceRestart, deviceStart, deviceStop } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { faultText, hasFault, needsStart, phoneLine, phoneTrouble, troubleText, type PhoneTrouble } from "../apps-model"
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
  const [asked, setAsked] = useState<Ask>()
  const { busy, error, act } = useAct(reload)
  const trouble = phoneTrouble(overview.phone)
  const down = hasFault(trouble)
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
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <p className="flex min-w-0 flex-1 basis-52 items-center gap-2 text-sm text-muted-foreground">
          <StatusDot status={trouble ? DOTS[trouble] : "ok"} label={null} />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {trouble === "off" && device.offSince
              ? t("apps.phone.offSince", { time: when(device.offSince, now) })
              : phoneLine(overview.phone)}
          </span>
        </p>
        <span className="flex flex-wrap gap-1.5">
          {on ? (
            <>
              <Button
                variant="ghost"
                className="bg-hover"
                loading={busy === "restart"}
                disabled={working}
                onClick={() => setAsked("restart")}
              >
                <RotateCw aria-hidden />
                {t("common.action.restart")}
              </Button>
              <Button
                variant="ghost"
                className="bg-hover"
                loading={busy === "stop"}
                disabled={working}
                onClick={() => setAsked("stop")}
              >
                <Power aria-hidden />
                {t("apps.phone.stop.action")}
              </Button>
            </>
          ) : needsStart(trouble) ? (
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
        </span>
      </div>
      {trouble && !device.work ? (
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
