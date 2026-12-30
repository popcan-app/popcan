import {
  AppIcon,
  Button,
  cn,
  Field,
  Input,
  Progress,
  StatusDot,
  Switch,
  type AppIconSize,
  type ButtonProps,
  type InputProps,
  type Status,
} from "@popcan/ui"
import { ArrowDown, ArrowRight, Check, ChevronDown, ChevronRight, LoaderCircle, X } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { serverAppsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { followLink, navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { PageShell, type Inside } from "../../shell/page-shell"
import { STORAGES } from "./paths"
import { refusal } from "./model"

/** Runs what a button asks for and says in plain words why it did not work. */
export const tried = (run: () => Promise<unknown>): Promise<boolean> =>
  attempt(() =>
    run().catch((e: unknown) => {
      const why = refusal(e)
      throw why === undefined ? e : new Error(why, { cause: e })
    }),
  )

export function Sheet({
  pageKey,
  title,
  unnamed,
  back,
  inside,
  wide,
  children,
}: {
  pageKey: string
  title?: string
  unnamed?: boolean
  back?: string
  inside?: Inside
  wide?: boolean
  children: ReactNode
}) {
  return (
    <PageShell
      section="storage"
      pageKey={pageKey}
      title={title}
      unnamed={unnamed}
      onBack={back === undefined ? undefined : () => navigate(back)}
      backLabel={t("common.action.back")}
      inside={inside}
    >
      <div className="size-full min-h-0 overflow-auto bg-surface [scrollbar-width:thin]">
        <div
          className={cn(
            "mx-auto grid w-full min-w-0 content-start gap-10 px-8 pt-10 pb-24 max-md:gap-8 max-md:px-4 max-md:pt-5 max-md:pb-14",
            wide ? "max-w-225" : "max-w-180",
          )}
        >
          {children}
        </div>
      </div>
    </PageShell>
  )
}

export function Top({
  title,
  status,
  media,
  children,
}: {
  title: ReactNode
  status?: Status
  media?: ReactNode
  children?: ReactNode
}) {
  return (
    <header className="grid min-w-0 gap-2.5">
      {media && <div className="mb-3">{media}</div>}
      <h2 className="text-3xl leading-[1.15] font-medium tracking-tight text-balance [overflow-wrap:anywhere] max-md:text-2xl">
        {status && <StatusDot status={status} label={null} className="me-3 size-2.5 -translate-y-1" />}
        <bdi>{title}</bdi>
      </h2>
      {children && (
        <div className="grid max-w-[60ch] gap-2 text-base text-pretty text-muted-foreground">{children}</div>
      )}
    </header>
  )
}

export const Acts = ({ children }: { children: ReactNode }) => (
  <div className="flex min-w-0 flex-wrap items-center gap-2 max-md:grid">{children}</div>
)

export function Btn({
  main,
  plain,
  small,
  to,
  className,
  onClick,
  ...props
}: ButtonProps & { main?: boolean; plain?: boolean; small?: boolean; to?: string }) {
  return (
    <Button
      variant={main ? "neutral" : "ghost"}
      size={small ? "md" : "lg"}
      className={cn(
        small ? "px-3" : main ? "px-6" : "px-4",
        !main && !plain && "bg-hover",
        "max-md:min-h-11",
        className,
      )}
      onClick={to === undefined ? onClick : () => navigate(to)}
      {...props}
    />
  )
}

/** A button that opens another site. */
export const Out = ({ href, children }: { href: string; children: ReactNode }) => (
  <Button asChild variant="ghost" size="lg" className="bg-hover px-4 max-md:min-h-11">
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  </Button>
)

export function Part({
  title,
  hint,
  end,
  children,
}: {
  title: string
  hint?: ReactNode
  end?: ReactNode
  children?: ReactNode
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-3">
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="grid min-w-0 flex-[1_1_14rem] gap-1">
          <h2 id={id} className="text-title font-medium">
            {title}
          </h2>
          {hint && <p className="max-w-[62ch] text-sm text-pretty text-muted-foreground">{hint}</p>}
        </div>
        {end}
      </div>
      {children}
    </section>
  )
}

export const Rows = ({ label, children }: { label?: string; children: ReactNode }) => (
  <ul aria-label={label} className="grid min-w-0 divide-y divide-border border-y border-border">
    {children}
  </ul>
)

export function Mark({ of }: { of: Status }) {
  return of === "busy" ? (
    <LoaderCircle aria-hidden className="size-3.5 shrink-0 motion-safe:animate-spin" />
  ) : (
    <StatusDot status={of} label={null} className="shrink-0 animate-none" />
  )
}

export function Row({
  title,
  text,
  media,
  state,
  mark,
  end,
  href,
  onOpen,
}: {
  title: ReactNode
  text?: ReactNode
  media?: ReactNode
  state?: ReactNode
  mark?: Status
  end?: ReactNode
  href?: string
  onOpen?: () => void
}) {
  const inner = (
    <>
      {media}
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span dir="auto" className="text-base font-medium [overflow-wrap:anywhere]">
          {title}
        </span>
        {text && <span className="text-sm text-pretty text-muted-foreground [overflow-wrap:anywhere]">{text}</span>}
      </span>
      {state && (
        <span className="flex max-w-[42%] shrink-0 items-center gap-2 text-end text-sm text-muted-foreground tabular-nums [overflow-wrap:anywhere]">
          {mark && <Mark of={mark} />}
          <span className="min-w-0">{state}</span>
        </span>
      )}
      {end}
      {(href !== undefined || onOpen) && (
        <ChevronRight
          aria-hidden
          className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none rtl:-scale-x-100"
        />
      )}
    </>
  )
  const box = "flex min-h-14 w-full min-w-0 items-center gap-4 py-3 text-start"
  const opens = `${box} group focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring`
  return (
    <li className="min-w-0">
      {href !== undefined ? (
        <a href={href} onClick={followLink} className={opens}>
          {inner}
        </a>
      ) : onOpen ? (
        <button type="button" onClick={onOpen} className={opens}>
          {inner}
        </button>
      ) : (
        <div className={box}>{inner}</div>
      )}
    </li>
  )
}

export const FlipRow = ({
  title,
  text,
  on,
  disabled,
  onChange,
}: {
  title: string
  text?: ReactNode
  on: boolean
  disabled?: boolean
  onChange: (on: boolean) => void
}) => (
  <Row
    title={title}
    text={text}
    end={
      <Switch
        aria-label={title}
        checked={on}
        disabled={disabled}
        onCheckedChange={onChange}
        className="max-md:before:-inset-3.5"
      />
    }
  />
)

const TONES = { warn: "border-warn", off: "border-control", danger: "border-danger" } as const

/** Something to know before the rest, with what can be done about it. */
export function Heads({
  tone = "warn",
  title,
  children,
  end,
}: {
  tone?: keyof typeof TONES
  title: string
  children?: ReactNode
  end?: ReactNode
}) {
  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-wrap items-center gap-x-6 gap-y-3 border-s-2 ps-4.5", TONES[tone])}
    >
      <div className="grid min-w-0 flex-[1_1_18rem] gap-1">
        <h2 className="text-title font-medium [overflow-wrap:anywhere]">{title}</h2>
        {children && (
          <div className="grid max-w-[62ch] gap-1.5 text-base text-pretty text-muted-foreground">{children}</div>
        )}
      </div>
      {end}
    </section>
  )
}

export const Say = ({ children, strong }: { children: ReactNode; strong?: boolean }) => (
  <p className={cn("max-w-[62ch] text-base text-pretty [overflow-wrap:anywhere]", !strong && "text-muted-foreground")}>
    {children}
  </p>
)

export const Note = ({ children }: { children: ReactNode }) => (
  <p className="max-w-[62ch] text-sm text-pretty text-muted-foreground">{children}</p>
)

export const Pairs = ({ rows }: { rows: readonly (readonly [string, ReactNode])[] }) => (
  <dl className="grid min-w-0 divide-y divide-border border-y border-border text-base">
    {rows.map(([name, value]) => (
      <div key={name} className="flex min-h-12 min-w-0 items-baseline justify-between gap-5 py-3">
        <dt className="min-w-0 text-muted-foreground [overflow-wrap:anywhere] max-md:max-w-[45%]">{name}</dt>
        <dd className="min-w-0 text-end tabular-nums [overflow-wrap:anywhere]">{value}</dd>
      </div>
    ))}
  </dl>
)

export const List = ({ items }: { items: readonly string[] }) => (
  <ul className="grid min-w-0 gap-2.5 text-base text-pretty">
    {items.map((x) => (
      <li key={x} className="flex items-start gap-3">
        <span aria-hidden className="mt-2.5 size-1.5 shrink-0 rounded-full bg-control" />
        <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
          {x}
        </span>
      </li>
    ))}
  </ul>
)

export function Fold({ title, children }: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <section aria-label={title} className="min-w-0 border-y border-border">
      <h2>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={() => setOpen(!open)}
          className="flex min-h-13 w-full items-center justify-between gap-3 text-start text-base font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          {title}
          <ChevronDown
            aria-hidden
            className={cn(
              "size-4 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-180",
            )}
          />
        </button>
      </h2>
      <div id={id} hidden={!open} className="pb-5">
        {children}
      </div>
    </section>
  )
}

/** The steps of something that takes a while, with the one it is at. */
export function Steps({
  label,
  items,
  at,
  failed,
}: {
  label: string
  items: readonly string[]
  at: number
  failed?: boolean
}) {
  return (
    <div className="grid min-w-0 gap-6">
      <Progress
        value={Math.round(((at + 0.4) / Math.max(items.length, 1)) * 100)}
        label={label}
        valueText={items[at]}
      />
      <ol className="grid min-w-0 gap-3.5">
        {items.map((one, i) => (
          <li
            key={one}
            aria-current={i === at ? "step" : undefined}
            className={cn(
              "flex min-w-0 items-center gap-3 text-base",
              i === at ? "font-medium" : "text-muted-foreground",
            )}
          >
            <span aria-hidden className="grid size-5 shrink-0 place-items-center">
              {i < at ? (
                <Check className="size-4 text-ok" />
              ) : i > at ? (
                <span className="size-1.5 rounded-full bg-control" />
              ) : failed ? (
                <X className="size-4 text-danger" />
              ) : (
                <LoaderCircle className="size-4 motion-safe:animate-spin" />
              )}
            </span>
            <span className="min-w-0 [overflow-wrap:anywhere]">
              {one}
              {i < at && <span className="sr-only">, {t("machines.progress.done")}</span>}
              {i === at && failed && <span className="sr-only">, {t("storage.test.sign.failed")}</span>}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}

export const Box = ({
  label,
  hint,
  error,
  mono,
  value,
  onValue,
  ...props
}: Omit<InputProps, "value" | "onChange"> & {
  label: string
  hint?: string
  error?: string
  mono?: boolean
  value: string
  onValue: (value: string) => void
}) => (
  <Field
    label={label}
    description={hint}
    error={error}
    className="[&_[data-slot=field-label]]:text-sm [&_[data-slot=field-label]]:text-foreground"
  >
    <Input
      value={value}
      autoComplete="off"
      autoCapitalize="none"
      spellCheck={false}
      dir={mono ? "ltr" : "auto"}
      onChange={(e) => onValue(e.target.value)}
      className={cn("min-h-10 max-md:min-h-11", mono && "font-mono")}
      {...props}
    />
  </Field>
)

/** Both sides of a move as two boxes, one of which the app works with. */
export function Sides({
  label,
  app,
  from,
  to,
  use,
  dead,
}: {
  label: string
  app: string
  from: readonly [string, string]
  to: readonly [string, string]
  use: "from" | "to"
  dead?: boolean
}) {
  const side = ([name, text]: readonly [string, string], on: boolean) => (
    <div
      className={cn(
        "grid min-w-0 flex-1 content-start gap-0.5 rounded-2xl px-4 py-3.5",
        on ? "bg-selected" : "inset-ring inset-ring-foreground/20",
      )}
    >
      <span dir="auto" className="text-base font-medium [overflow-wrap:anywhere]">
        {name}
      </span>
      <span className="text-sm text-muted-foreground tabular-nums">{text}</span>
      <span className={cn("mt-2 flex items-center gap-2 text-sm", !on && "text-muted-foreground")}>
        {on && <StatusDot status={dead ? "error" : "ok"} label={null} className="animate-none" />}
        {on
          ? t(dead ? "storage.going.waits" : "storage.going.inUse", { app })
          : t(use === "from" ? "storage.going.notYet" : "storage.going.noLonger")}
      </span>
    </div>
  )
  return (
    <div role="group" aria-label={label} className="flex min-w-0 items-stretch gap-3 max-md:flex-col max-md:gap-2">
      {side(from, use === "from")}
      <ArrowRight
        aria-hidden
        className="size-5 shrink-0 self-center text-muted-foreground max-md:hidden rtl:-scale-x-100"
      />
      <ArrowDown aria-hidden className="hidden size-5 shrink-0 self-center text-muted-foreground max-md:block" />
      {side(to, use === "to")}
    </div>
  )
}

/** The icons of the apps by their ids. */
export function useIcons(): (app: string | undefined) => string | undefined {
  const apps = useQuery("server-apps", () => serverAppsList()).data
  return (app) => apps?.find((a) => a.id === app)?.iconPath
}

export const Tile = ({
  name,
  src,
  faded,
  size = "md",
}: {
  name: string
  src?: string
  faded?: boolean
  size?: AppIconSize
}) => <AppIcon name={name} src={src} size={size} className={cn("shrink-0", faded && "opacity-50")} />

/** What stands in when a storage or a bucket is not there. */
export const Missing = ({ title, text }: { title: string; text: string }) => (
  <>
    <Top title={title}>
      <p>{text}</p>
    </Top>
    <Acts>
      <Btn main to={STORAGES}>
        {t("storage.at.back")}
      </Btn>
    </Acts>
  </>
)
