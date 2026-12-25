import { ArrowLeft } from "lucide-react"
import { useEffect, useRef, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"

export interface SplitFrameLabels {
  backLabel: string
}

export const splitFrameLabels: SplitFrameLabels = {
  backLabel: "Back",
}

const widths = { sm: "max-w-96", md: "max-w-128" } as const

export interface SplitFrameProps extends Omit<ComponentProps<"div">, "title">, Partial<SplitFrameLabels> {
  /** Changes with the question: the new one is built afresh, starts at its top and its heading takes the focus. */
  step: string
  title: ReactNode
  description?: ReactNode
  brand?: ReactNode
  onBack?: () => void
  progress?: ReactNode
  /** The end of the top line, such as a button for text size and contrast. */
  end?: ReactNode
  footer?: ReactNode
  stage?: ReactNode
  width?: keyof typeof widths
}

function SplitFrame({
  step,
  title,
  description,
  brand,
  onBack,
  progress,
  end,
  footer,
  stage,
  width = "md",
  backLabel = splitFrameLabels.backLabel,
  className,
  children,
  ...props
}: SplitFrameProps) {
  const scroll = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const last = useRef(step)
  useEffect(() => {
    if (last.current === step) return
    last.current = step
    scroll.current?.scrollTo?.(0, 0)
    if (!scroll.current?.contains(document.activeElement)) heading.current?.focus({ preventScroll: true })
  }, [step])
  const column = cn("mx-auto w-full min-w-0", widths[width])

  return (
    <div
      data-slot="split-frame"
      className={cn(
        "flex h-dvh min-h-0 w-full min-w-0 overflow-hidden bg-background text-foreground max-lg:flex-col-reverse",
        className,
      )}
      {...props}
    >
      <main
        data-slot="split-frame-question"
        className="flex min-h-0 min-w-0 flex-col max-lg:flex-1 lg:w-[max(34rem,44%)]"
      >
        {(brand || onBack || progress || end) && (
          <div data-slot="split-frame-top" className="px-14 pt-7 max-lg:px-5 max-lg:pt-3">
            <div className={cn(column, "flex min-h-10 items-center gap-3")}>
              {brand && <div className={cn("flex shrink-0", (onBack || progress) && "max-lg:hidden")}>{brand}</div>}
              {onBack && (
                <IconButton size="lg" variant="ghost" label={backLabel} onClick={onBack} className="max-lg:-ms-2">
                  <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
                </IconButton>
              )}
              {progress && <div className="min-w-0 flex-1">{progress}</div>}
              {end && <div className="ms-auto flex shrink-0 items-center">{end}</div>}
            </div>
          </div>
        )}
        <div
          ref={scroll}
          data-slot="split-frame-scroll"
          className="flex min-h-0 flex-1 flex-col overflow-y-auto px-14 py-8 [scrollbar-width:thin] max-lg:px-5 max-lg:pt-5"
        >
          <div key={step} className={cn(column, "my-auto grid gap-7 max-lg:mt-0 max-lg:gap-5")}>
            <header className="grid min-w-0 gap-2.5">
              <h1
                ref={heading}
                tabIndex={-1}
                dir="auto"
                className="text-3xl leading-tight font-medium tracking-tight text-balance outline-hidden [overflow-wrap:anywhere]"
              >
                {title}
              </h1>
              {description && (
                <div dir="auto" className="text-base text-pretty text-muted-foreground [overflow-wrap:anywhere]">
                  {description}
                </div>
              )}
            </header>
            {children}
          </div>
        </div>
        {footer && (
          <div data-slot="split-frame-footer" className="px-14 pt-2 pb-9 max-lg:px-5 max-lg:pb-5">
            <div className={cn(column, "flex flex-wrap items-center gap-2")}>{footer}</div>
          </div>
        )}
      </main>
      {stage && (
        <div
          data-slot="split-frame-stage"
          className="relative min-w-0 overflow-hidden max-lg:h-40 max-lg:shrink-0 max-lg:[@media(height<40rem)]:hidden lg:flex-1"
        >
          {stage}
        </div>
      )}
    </div>
  )
}

export { SplitFrame }
