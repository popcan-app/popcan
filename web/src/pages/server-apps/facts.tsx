import { KeyValueGrid, ScreenshotStrip, type KeyValueGridItem } from "@popcan/ui"
import { Check, Minus } from "lucide-react"
import { useState, type ReactNode } from "react"
import type { ServerAppAbout, ServerAppMadeBy, ServerAppPicture, ServerAppReach } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { isWeb } from "../../lib/open-app"
import { Icon, Out, Section } from "./bits"

/** The name of an app, large, with its icon, what stands beside it and what can be done. */
export function Head({
  app,
  chip,
  text,
  children,
}: {
  app: { title: string; iconPath?: string }
  chip: ReactNode
  text?: string
  children?: ReactNode
}) {
  return (
    <header className="grid min-w-0 gap-6">
      <div className="flex min-w-0 items-center gap-6 max-md:flex-wrap max-md:gap-4">
        <Icon app={app} size="2xl" className="size-24 max-md:size-18" />
        <div className="grid min-w-0 flex-1 justify-items-start gap-2">
          <h2
            dir="auto"
            className="text-4xl leading-[1.08] font-medium tracking-tight [overflow-wrap:anywhere] max-md:text-2xl"
          >
            {app.title}
          </h2>
          {chip}
        </div>
        {children && (
          <div className="flex shrink-0 flex-wrap items-center gap-2 max-md:w-full max-md:[&>[data-slot=button]:first-child]:flex-1">
            {children}
          </div>
        )}
      </div>
      {text && (
        <p dir="auto" className="max-w-[48ch] text-xl leading-snug text-pretty text-muted-foreground max-md:text-md">
          {text}
        </p>
      )}
    </header>
  )
}

/** The pictures of an app, each in a room of its size until it is there. One that does not come is left out. */
export function Pictures({ title, pictures }: { title: string; pictures: readonly ServerAppPicture[] }) {
  const [missing, setMissing] = useState<readonly string[]>([])
  const shots = pictures
    .filter((p) => !missing.includes(p.path))
    .map((p) => ({ id: p.path, src: p.path, alt: title, width: p.width, height: p.height }))
  if (shots.length === 0) return null
  return (
    <ScreenshotStrip
      {...kitProps.screenshotStrip}
      shots={shots}
      onErrorCapture={(e) => {
        const path = e.target instanceof HTMLImageElement ? e.target.getAttribute("src") : null
        if (path) setMissing((m) => [...m, path])
      }}
    />
  )
}

function reachName({ kind, subject }: ServerAppReach): string {
  if (kind === "shared" && subject === ".") return t("serverapps.reach.sharedAll")
  return t(`serverapps.reach.${kind}`, { name: subject })
}

function Line({ yes, name, children }: { yes: boolean; name: string; children: ReactNode }) {
  const Mark = yes ? Check : Minus
  return (
    <li className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-x-3">
      <Mark aria-hidden className={yes ? "mt-0.5 size-4.5" : "mt-0.5 size-4.5 text-muted-foreground"} />
      <span className="grid min-w-0 gap-0.5 text-base">
        <span className={yes ? "font-medium" : undefined}>
          <span className="sr-only">{t(yes ? "serverapps.about.yes" : "serverapps.about.no")} </span>
          {name}
        </span>
        <span className="text-pretty text-muted-foreground">{children}</span>
      </span>
    </li>
  )
}

function Reach({ reach }: { reach: readonly ServerAppReach[] }) {
  const linked = reach.some((r) => r.kind === "app")
  return (
    <ul className="grid min-w-0 gap-4">
      {reach.map((r) => (
        <Line key={`${r.kind}:${r.subject}`} yes name={reachName(r)}>
          {r.kind === "shared" && `${t(r.write ? "serverapps.reach.write" : "serverapps.reach.read")} `}
          {r.text}
        </Line>
      ))}
      <Line yes={false} name={t(linked ? "serverapps.about.neverLinked" : "serverapps.about.never")}>
        {t("serverapps.about.neverText")}
      </Line>
    </ul>
  )
}

const siteOf = (url: string) => url.replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, "")

const link = (label: string, url: string): KeyValueGridItem[] =>
  isWeb(url) ? [{ label, value: <Out href={url}>{siteOf(url)}</Out> }] : []

const DAY = /^\d{4}-\d{2}-\d{2}$/

function licence(name: string, { licenceAt, licenceRead }: ServerAppAbout): KeyValueGridItem[] {
  if (!name) return []
  const read = DAY.test(licenceRead) && (
    <span className="text-muted-foreground">
      {t("serverapps.about.licenceRead", { date: shortDate(Date.parse(`${licenceRead}T12:00:00`) / 1000) })}
    </span>
  )
  return [
    {
      label: t("serverapps.about.licence"),
      value: (
        <span className="inline-flex flex-wrap gap-x-2">
          {isWeb(licenceAt) ? <Out href={licenceAt}>{name}</Out> : name}
          {read}
        </span>
      ),
    },
  ]
}

const row = (label: string, value: string): KeyValueGridItem[] => (value ? [{ label, value }] : [])

const madeBy = ({ maker, site, code }: ServerAppMadeBy): KeyValueGridItem[] => [
  ...row(t("serverapps.about.by"), maker),
  ...link(t("serverapps.about.site"), site),
  ...link(t("serverapps.about.code"), code),
]

const program = ({ name, maker, licence: of, site, code }: ServerAppMadeBy): KeyValueGridItem => ({
  label: name,
  value: (
    <span className="flex min-w-0 flex-wrap gap-x-4 gap-y-1">
      <bdi>{[maker, of].filter(Boolean).join(", ")}</bdi>
      {isWeb(site) && (
        <Out href={site} label={t("serverapps.about.siteOf", { name })}>
          {t("serverapps.about.site")}
        </Out>
      )}
      {isWeb(code) && (
        <Out href={code} label={t("serverapps.about.codeOf", { name })}>
          {t("serverapps.about.code")}
        </Out>
      )}
    </span>
  ),
})

const about = (need: number, free = 0) =>
  need > 0
    ? free > 1
      ? t("serverapps.about.sizeFree", { need: bytes(need), free: bytes(free) })
      : t("serverapps.about.size", { need: bytes(need) })
    : ""

/** What an app does, may reach and needs, and who makes it. What nobody knows is left out. */
export function About({
  about: it,
  checked,
  needs,
  beside,
  children,
}: {
  about: ServerAppAbout
  checked: boolean
  needs: { memory: number; disk?: number; download?: number; free?: number }
  /** What stands before who makes it */
  beside?: ReactNode
  /** More about what it needs */
  children?: ReactNode
}) {
  const wants = [
    ...row(t("serverapps.about.memory"), about(needs.memory, needs.free)),
    ...row(t("serverapps.about.disk"), about(needs.disk ?? 0)),
    ...row(t("serverapps.offer.download"), needs.download ? bytes(needs.download) : ""),
  ]
  const [one, ...others] = it.madeBy
  const maker = [
    ...(one && others.length === 0 ? madeBy(one) : it.madeBy.map(program)),
    ...link(t("serverapps.about.docs"), it.docs),
    ...link(t("serverapps.about.support"), it.support),
    ...(one && others.length === 0 ? licence(one.licence, it) : []),
    ...row(
      t("serverapps.about.version"),
      it.version && checked ? t("serverapps.about.versionChecked", { version: it.version }) : it.version,
    ),
    ...row(t("serverapps.about.packager"), others.length === 0 && it.packager === one?.maker ? "" : it.packager),
  ]
  return (
    <>
      {(it.does.length > 0 || it.phones) && (
        <Section title={t("serverapps.about.does")}>
          <div dir="auto" className="grid max-w-[62ch] gap-3 text-md leading-relaxed text-pretty">
            {it.does.map((line) => (
              <p key={line}>{line}</p>
            ))}
            {it.phones && <p className="text-muted-foreground">{it.phones}</p>}
          </div>
        </Section>
      )}
      <div className="grid min-w-0 grid-cols-2 gap-x-12 gap-y-10 max-md:grid-cols-1">
        {it.reach.length > 0 && (
          <Section title={t("serverapps.about.reach")}>
            <Reach reach={it.reach} />
          </Section>
        )}
        {(wants.length > 0 || children) && (
          <Section title={t("serverapps.about.needs")}>
            {wants.length > 0 && <KeyValueGrid layout="rows" items={wants} className="gap-y-3 text-base" />}
            {children}
          </Section>
        )}
      </div>
      {beside}
      {maker.length > 0 && (
        <Section title={t("serverapps.about.maker")}>
          <KeyValueGrid layout="rows" items={maker} className="gap-y-3 text-base" />
        </Section>
      )}
    </>
  )
}
