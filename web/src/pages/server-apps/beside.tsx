import { useState } from "react"
import { serverAppsStepsSeen, type ServerAppDetail, type ServerAppGoesWith } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink } from "../../lib/router"
import { Act } from "../settings/quiet"
import { Icon, Section, tried } from "./bits"
import { offerPath } from "./paths"

const ON: ReadonlySet<ServerAppDetail["state"]> = new Set(["running", "starting", "failing"])

const list = "grid min-w-0 divide-y divide-border border-y border-border"

/** The pages of an app that has several, each in a tab of its own. */
export function Pages({ app }: { app: Pick<ServerAppDetail, "pages" | "state" | "address"> }) {
  if (app.pages.length === 0 || app.address === "" || !ON.has(app.state)) return null
  return (
    <Section title={t("serverapps.pages.title")}>
      <ul className={list}>
        {app.pages.map((p) => {
          const name = (
            <>
              <bdi className="text-md font-medium [overflow-wrap:anywhere]">{p.title}</bdi>
              {p.program && <bdi className="text-sm text-muted-foreground">{p.program}</bdi>}
            </>
          )
          const row = "flex min-h-14 min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 py-2.5"
          return (
            <li key={p.service}>
              {p.up ? (
                <a
                  href={p.path}
                  target="_blank"
                  rel="noopener"
                  className={`${row} rounded-sm outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring`}
                >
                  {name}
                  <span className="sr-only">, {t("serverapps.about.newTab")}</span>
                </a>
              ) : (
                <div className={row}>
                  {name}
                  <span className="ms-auto text-sm text-muted-foreground">
                    {t(app.state === "starting" ? "serverapps.app.part.starting" : "serverapps.pages.silent")}
                  </span>
                </div>
              )}
            </li>
          )
        })}
      </ul>
    </Section>
  )
}

/** Other apps this one is better with. */
export function GoesWith({ apps }: { apps: readonly ServerAppGoesWith[] }) {
  if (apps.length === 0) return null
  return (
    <Section title={t("serverapps.goes.title")}>
      <ul className={list}>
        {apps.map((a) => (
          <li key={a.pack} className="flex min-w-0 items-center gap-3 py-3">
            <Icon app={a} className="size-11" />
            <div className="grid min-w-0 flex-1 gap-0.5">
              <h3 dir="auto" className="text-base font-medium [overflow-wrap:anywhere]">
                {a.title}
              </h3>
              <p dir="auto" className="text-sm text-pretty text-muted-foreground">
                {a.text}
              </p>
            </div>
            {a.here ? (
              <span className="shrink-0 text-sm text-muted-foreground">{t("serverapps.goes.have")}</span>
            ) : (
              <Act asChild className="shrink-0">
                <a
                  href={offerPath(a.pack)}
                  onClick={followLink}
                  aria-label={t("serverapps.shop.lookAt", { title: a.title })}
                >
                  {t("serverapps.shop.look")}
                </a>
              </Act>
            )}
          </li>
        ))}
      </ul>
    </Section>
  )
}

const Steps = ({ steps }: { steps: readonly string[] }) => (
  <ol dir="auto" className="grid max-w-[62ch] list-decimal gap-2 ps-5 text-base text-pretty">
    {steps.map((s) => (
      <li key={s}>{s}</li>
    ))}
  </ol>
)

/** What its pack says to do first. */
export const FirstSteps = ({ steps }: { steps: readonly string[] }) =>
  steps.length > 0 && (
    <Section title={t("serverapps.first.title")}>
      <Steps steps={steps} />
    </Section>
  )

/** The first steps after the installation, large until they are closed once. `at` says where on the page they are asked for. */
export function StepsHere({
  detail,
  at,
  closed,
  onClose,
}: {
  detail: Pick<ServerAppDetail, "steps">
  at: "top" | "bottom"
  closed: boolean
  onClose: () => void
}) {
  if (detail.steps.length === 0 || closed !== (at === "bottom")) return null
  if (closed)
    return (
      <details className="min-w-0">
        <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
          {t("serverapps.first.title")}
        </summary>
        <div className="pt-3">
          <Steps steps={detail.steps} />
        </div>
      </details>
    )
  return (
    <Section title={t("serverapps.first.title")}>
      <Steps steps={detail.steps} />
      <Act className="justify-self-start" onClick={onClose}>
        {t("serverapps.first.close")}
      </Act>
    </Section>
  )
}

/** Closed once for every device of the owner. */
export function useStepsClosed({ id, stepsSeen }: Pick<ServerAppDetail, "id" | "stepsSeen">, reload: () => void) {
  const [pressed, setPressed] = useState(false)
  return {
    closed: stepsSeen || pressed,
    onClose: () => {
      setPressed(true)
      void tried(() =>
        serverAppsStepsSeen({ app: id }).then(reload, (e: unknown) => {
          setPressed(false)
          throw e
        }),
      )
    },
  }
}

export const Know = ({ know }: { know: readonly string[] }) =>
  know.length > 0 && (
    <Section title={t("serverapps.know.title")}>
      <ul dir="auto" className="grid max-w-[62ch] list-disc gap-2 ps-5 text-base text-pretty">
        {know.map((k) => (
          <li key={k}>{k}</li>
        ))}
      </ul>
    </Section>
  )
