import type { ServerAppSimilar } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink } from "../../lib/router"
import { listed } from "../machines/model"
import { Quiet } from "../settings/quiet"
import { Icon, Section, Unchecked } from "./bits"
import { offerPath, serverAppPath } from "./paths"

/** Other apps that do the same job. A press opens the app. */
export function SimilarApps({ apps }: { apps: readonly ServerAppSimilar[] }) {
  if (apps.length === 0) return null
  return (
    <Section title={t("serverapps.similar.title")}>
      <ul className="grid min-w-0 divide-y divide-border border-y border-border">
        {apps.map((a) => (
          <li key={a.pack}>
            <a
              href={a.here ? serverAppPath(a.pack) : offerPath(a.pack)}
              onClick={followLink}
              className="group flex min-w-0 items-center gap-3 rounded-sm py-3 outline-hidden focus-visible:outline-2 focus-visible:outline-ring"
            >
              <Icon app={a} className="size-11" />
              <span className="grid min-w-0 flex-1 gap-0.5">
                <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                  <bdi className="text-base font-medium [overflow-wrap:anywhere] group-hover:underline">{a.title}</bdi>
                  {!a.checked && <Unchecked />}
                </span>
                {a.text && (
                  <span dir="auto" className="text-sm text-pretty text-muted-foreground">
                    {a.text}
                  </span>
                )}
              </span>
              {a.here && <span className="shrink-0 text-sm text-muted-foreground">{t("serverapps.goes.have")}</span>}
            </a>
          </li>
        ))}
      </ul>
    </Section>
  )
}

/** Said before an installation, and stops nothing. */
export function HaveSimilar({ apps }: { apps: readonly ServerAppSimilar[] }) {
  const here = apps.filter((a) => a.here)
  if (here.length === 0) return null
  return <Quiet>{t("serverapps.similar.have", { count: here.length, names: listed(here.map((a) => a.title)) })}</Quiet>
}
