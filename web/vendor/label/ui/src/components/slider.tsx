import { Slider as SliderPrimitive } from "radix-ui"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export interface SliderBounds {
  min: number
  max: number
  step: number
}

export function sliderBounds(min: number, max: number, step: number): SliderBounds {
  const low = Number.isFinite(min) ? min : 0
  const high = Number.isFinite(max) && max > low ? max : low
  const size = Number.isFinite(step) && step > 0 ? step : 1
  return { min: low, max: high, step: size }
}

function decimalsOf(n: number): number {
  const [mantissa = "", exponent] = String(n).split("e-")
  const fraction = mantissa.split(".")[1]?.length ?? 0
  return Math.min(12, fraction + (exponent ? Number(exponent) : 0))
}

export function normalizeSliderValue(values: readonly number[], bounds: SliderBounds, maxThumbs = 2): number[] {
  const { min, max, step } = bounds
  const decimals = Math.max(decimalsOf(step), decimalsOf(min))
  return values
    .slice(0, Math.max(1, maxThumbs))
    .map((value) => {
      if (!Number.isFinite(value)) return min
      const snapped = Number((min + Math.round((value - min) / step) * step).toFixed(decimals))
      return Math.min(max, Math.max(min, snapped))
    })
    .toSorted((a, b) => a - b)
}

type RootProps = ComponentProps<typeof SliderPrimitive.Root>

export interface SliderProps extends Omit<
  RootProps,
  "value" | "defaultValue" | "onValueChange" | "onValueCommit" | "children"
> {
  value?: number[]
  defaultValue?: number[]
  onValueChange?: (value: number[]) => void
  onValueCommit?: (value: number[]) => void
  label?: string
  thumbLabels?: readonly string[]
  valueText?: (value: number, index: number) => string
  valueLabel?: (value: number[]) => ReactNode
  "aria-describedby"?: string
  "aria-invalid"?: boolean
}

interface ThumbProps {
  index: number
  value: number
  labelId: string | undefined
  hiddenId: string
  id?: string
  name: string | undefined
  ownName: string | undefined
  describedBy: string | undefined
  invalid: boolean
  valueText: SliderProps["valueText"]
}

function thumbName(label: string | undefined, ownName: string | undefined): string | undefined {
  if (label && ownName) return `${label} ${ownName}`
  return ownName || label || undefined
}

function Thumb({ index, value, labelId, hiddenId, id, name, ownName, describedBy, invalid, valueText }: ThumbProps) {
  const labelledBy = labelId ? (ownName ? `${labelId} ${hiddenId}` : labelId) : undefined
  return (
    <>
      <SliderPrimitive.Thumb
        data-slot="slider-thumb"
        id={id}
        aria-label={labelledBy ? undefined : name}
        aria-labelledby={labelledBy}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        aria-valuetext={valueText?.(value, index)}
        className={cn(
          "relative block size-4 rounded-full bg-surface shadow-indicator inset-ring inset-ring-input outline-hidden before:absolute before:-inset-1",
          "focus-visible:ring-3 focus-visible:ring-ring/40 focus-visible:inset-ring-ring",
          invalid && "inset-ring-danger",
        )}
      />
      {labelledBy && ownName && (
        <span hidden id={hiddenId}>
          {ownName}
        </span>
      )}
    </>
  )
}

function Slider({
  className,
  value,
  defaultValue,
  onValueChange,
  min = 0,
  max = 100,
  step = 1,
  label,
  thumbLabels,
  valueText,
  valueLabel,
  disabled,
  id,
  "aria-describedby": describedBy,
  "aria-invalid": invalid,
  ...props
}: SliderProps) {
  const base = useId()
  const field = useFieldControl({ id, disabled, "aria-describedby": describedBy, "aria-invalid": invalid })
  const bounds = sliderBounds(min, max, step)
  const [raw, setValue] = useControllable(value, defaultValue ?? [bounds.min], onValueChange)
  const current = normalizeSliderValue(raw.length > 0 ? raw : [bounds.min], bounds)
  const isInvalid = field["aria-invalid"] === true || field["aria-invalid"] === "true"

  return (
    <div
      data-slot="slider"
      data-disabled={field.disabled || undefined}
      className={cn("flex min-w-0 items-center gap-3", className)}
    >
      <SliderPrimitive.Root
        data-slot="slider-root"
        value={current}
        onValueChange={setValue}
        min={bounds.min}
        max={bounds.max}
        step={bounds.step}
        disabled={field.disabled}
        className={cn(
          "relative flex min-h-6 w-full min-w-0 flex-1 touch-none items-center select-none data-disabled:opacity-45",
          "data-[orientation=vertical]:min-h-32 data-[orientation=vertical]:w-6 data-[orientation=vertical]:flex-col",
        )}
        {...props}
      >
        <SliderPrimitive.Track
          data-slot="slider-track"
          className={cn(
            "relative grow overflow-hidden rounded-full bg-muted data-[orientation=horizontal]:h-1 data-[orientation=horizontal]:w-full data-[orientation=vertical]:h-full data-[orientation=vertical]:w-1",
            isInvalid && "inset-ring inset-ring-danger",
          )}
        >
          <SliderPrimitive.Range
            data-slot="slider-range"
            className={cn(
              "absolute rounded-full data-[orientation=horizontal]:h-full data-[orientation=vertical]:w-full",
              isInvalid ? "bg-danger" : "bg-primary",
            )}
          />
        </SliderPrimitive.Track>
        <Thumb
          index={0}
          value={current[0] ?? bounds.min}
          labelId={field.labelId}
          hiddenId={`${base}-thumb-0`}
          id={field.id}
          name={thumbName(label, thumbLabels?.[0])}
          ownName={thumbLabels?.[0]}
          describedBy={field["aria-describedby"]}
          invalid={isInvalid}
          valueText={valueText}
        />
        {current.length > 1 && (
          <Thumb
            index={1}
            value={current[1] ?? bounds.max}
            labelId={field.labelId}
            hiddenId={`${base}-thumb-1`}
            name={thumbName(label, thumbLabels?.[1])}
            ownName={thumbLabels?.[1]}
            describedBy={field["aria-describedby"]}
            invalid={isInvalid}
            valueText={valueText}
          />
        )}
      </SliderPrimitive.Root>
      {valueLabel && (
        <output
          data-slot="slider-value"
          aria-hidden
          className="min-w-0 shrink-0 text-end text-xs text-muted-foreground tabular-nums"
        >
          {valueLabel(current)}
        </output>
      )}
    </div>
  )
}

export { Slider }
