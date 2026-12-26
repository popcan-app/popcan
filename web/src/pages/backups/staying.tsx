import { LoadError } from "@popcan/ui"
import { serverAppsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useSettings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { serverAppPath } from "../server-apps/paths"
import { useServerNames } from "../server-apps/servers"
import { ENABLED } from "../server-apps/switch"
import { Open, Rows, Section } from "./bits"

/** The apps on this server that the file for moving leaves behind, said before the first step. */
export function StayingApps({ things }: { things: readonly string[] }) {
  const on = useSettings().get(ENABLED) === "true"
  const { several } = useServerNames()
  const q = useQuery(`server-apps-here:${on}`, () => (on ? serverAppsList() : Promise.resolve([])))
  if (!q.data && q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  const apps = (q.data ?? []).filter((a) => a.machine === "" && a.state !== "draft" && !things.includes(`app:${a.id}`))
  if (apps.length === 0) return null
  return (
    <Section
      title={t("backups.move.apps.title", { count: apps.length })}
      hint={t(several ? "backups.move.apps.several" : "backups.move.apps.alone")}
    >
      <Rows>
        {apps.map((a) => (
          <Open
            key={a.id}
            label={<bdi>{a.title || a.id}</bdi>}
            href={serverAppPath(a.id, several && a.state !== "removed" ? "move" : undefined)}
          />
        ))}
      </Rows>
    </Section>
  )
}
