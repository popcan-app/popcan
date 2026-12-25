import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { type DeviceKind, type DeviceOrientation, frameRatio, screenWidth } from "./device-state"

export interface DeviceStageProps extends Omit<ComponentProps<"section">, "children"> {
  label: string
  kind?: DeviceKind
  orientation?: DeviceOrientation
  aspectRatio?: number
  outline?: "none" | "agent"
  look?: "stage" | "quiet"
  badge?: ReactNode
  overlay?: ReactNode
  controls?: ReactNode
  children?: ReactNode
}

function DeviceStage({
  label,
  kind = "phone",
  orientation,
  aspectRatio,
  outline = "none",
  look = "stage",
  badge,
  overlay,
  controls,
  className,
  children,
  ...props
}: DeviceStageProps) {
  const quiet = look === "quiet"
  const ratio = frameRatio({ kind, orientation, aspectRatio })
  return (
    <section
      data-slot="device-stage"
      data-kind={kind}
      aria-label={label}
      className={cn(
        "relative isolate flex size-full min-h-0 min-w-0 flex-col overflow-hidden",
        quiet ? "bg-transparent text-foreground" : "bg-stage text-stage-foreground",
        className,
      )}
      {...props}
    >
      {!quiet && (
        <div
          aria-hidden
          data-slot="device-stage-dots"
          className="absolute inset-0 -z-10 bg-[radial-gradient(color-mix(in_oklab,var(--color-stage-foreground)_8%,transparent)_1px,transparent_1.3px)] bg-size-[18px_18px] bg-center [mask-image:radial-gradient(closest-side,var(--color-stage)_40%,transparent)]"
        />
      )}
      <div
        data-slot="device-stage-viewport"
        className={cn(
          "relative min-h-0 min-w-0 flex-1 px-5 [container-type:size]",
          badge ? "pt-14" : "pt-7",
          controls ? "pb-21" : "pb-7",
        )}
      >
        {!quiet && (
          <div
            aria-hidden
            data-slot="device-stage-shadow"
            className={cn(
              "absolute inset-x-0 -z-10 mx-auto h-7 w-[min(16.25rem,70%)] rounded-full bg-bezel/80 blur-lg",
              controls ? "bottom-18" : "bottom-4",
            )}
          />
        )}
        <div className="grid size-full place-items-center">
          <div
            data-slot="device-frame"
            data-kind={kind}
            data-outline={outline}
            className={cn(
              "relative w-fit bg-bezel p-2.5 ring-1",
              quiet ? "ring-border" : "shadow-overlay ring-stage-foreground/10",
              kind === "phone" ? "rounded-4xl" : "rounded-3xl",
              outline === "agent" && "ring-2 ring-agent",
            )}
          >
            <div
              data-slot="device-screen"
              className={cn(
                "relative overflow-hidden bg-stage [&>img]:size-full [&>img]:object-contain [&>video]:size-full [&>video]:object-contain",
                kind === "phone"
                  ? "rounded-[calc(var(--radius-4xl)-0.625rem)]"
                  : "rounded-[calc(var(--radius-3xl)-0.625rem)]",
              )}
              style={{ aspectRatio: ratio, width: screenWidth(kind, ratio) }}
            >
              {children}
              {overlay}
            </div>
          </div>
        </div>
      </div>
      {badge && (
        <div data-slot="device-stage-badge" className="absolute inset-x-3 top-3.5 z-10 flex min-w-0 justify-center">
          {badge}
        </div>
      )}
      {controls && (
        <div data-slot="device-stage-controls" className="absolute inset-x-3 bottom-5 z-10 flex min-w-0 justify-center">
          {controls}
        </div>
      )}
    </section>
  )
}

export { DeviceStage }
