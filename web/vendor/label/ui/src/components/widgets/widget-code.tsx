import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { barcodePath, matrixPath, type ModuleMatrix } from "./code-matrix"

export interface WidgetCodeProps extends Omit<ComponentProps<"figure">, "children"> {
  kind: "qr" | "barcode"
  modules?: ModuleMatrix
  bars?: readonly number[]
  label: string
  caption?: string
}

const noModules: ModuleMatrix = []
const noBars: readonly number[] = []

const quiet = 2

function Caption({ text, className }: { text: string; className?: string }) {
  return (
    <figcaption
      data-slot="widget-code-caption"
      dir="ltr"
      className={cn("min-w-0 font-mono text-2xs leading-snug tracking-wider [overflow-wrap:anywhere]", className)}
    >
      {text}
    </figcaption>
  )
}

function WidgetCode({ kind, modules = noModules, bars = noBars, label, caption, className, ...rest }: WidgetCodeProps) {
  if (kind === "qr") {
    const shape = matrixPath(modules)
    const box = shape.size + quiet * 2
    return (
      <figure
        data-slot="widget-code"
        data-kind={kind}
        data-size={shape.size}
        className={cn(
          "m-0 grid min-h-0 min-w-0 flex-1 place-items-center content-center gap-1 rounded-2xl bg-paper p-1.5 text-paper-foreground inset-ring inset-ring-paper-foreground/6",
          className,
        )}
        {...rest}
      >
        <svg
          role="img"
          aria-label={label}
          viewBox={`${-quiet} ${-quiet} ${box} ${box}`}
          shapeRendering="crispEdges"
          className="block aspect-square h-full max-h-24 min-h-16 max-w-full"
        >
          <path d={shape.d} className="fill-paper-foreground" />
        </svg>
        {caption && <Caption text={caption} className="text-center" />}
      </figure>
    )
  }
  const shape = barcodePath(bars)
  return (
    <figure
      data-slot="widget-code"
      data-kind={kind}
      data-bars={shape.bars}
      className={cn(
        "m-0 grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2.5 rounded-lg bg-paper px-2.5 py-2 text-paper-foreground",
        className,
      )}
      {...rest}
    >
      <svg
        role="img"
        aria-label={label}
        viewBox={`0 0 ${Math.max(1, shape.width)} 1`}
        preserveAspectRatio="none"
        shapeRendering="crispEdges"
        className="block h-8.5 w-full min-w-0"
      >
        <path d={shape.d} className="fill-paper-foreground" />
      </svg>
      {caption && <Caption text={caption} className="max-w-22" />}
    </figure>
  )
}

export { WidgetCode }
