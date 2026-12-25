import { SettingsGroup, SettingsRow } from "@popcan/ui"
import { Layers } from "lucide-react"
import { systemParallel } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { PARALLEL_KEY, parallelOptions } from "./parallel-model"
import { Choice } from "./parts"

export function ParallelJobs({ s }: { s: Settings }) {
  const status = useQuery("settings-parallel", () => systemParallel(), 15_000)
  const st = status.data
  return (
    <SettingsGroup title={t("settings.general.parallel.title")}>
      <SettingsRow
        icon={<Layers />}
        label={t("settings.general.parallel.label")}
        description={
          <>
            {t("settings.general.parallel.description")}
            {st ? (
              <span className="block tabular-nums">
                {t("settings.general.parallel.now", { count: st.limit })}
                {st.backoff ? ` · ${t("settings.general.parallel.backoff")}` : null}
              </span>
            ) : null}
          </>
        }
      >
        <Choice
          s={s}
          k={PARALLEL_KEY}
          label={t("settings.general.parallel.label")}
          onChange={(v) => void attempt(() => s.put(PARALLEL_KEY, v).then(status.reload))}
          options={parallelOptions(st?.auto, {
            auto: (count) => t("settings.general.parallel.auto", { count }),
            pending: t("settings.general.parallel.autoPending"),
          })}
        />
      </SettingsRow>
    </SettingsGroup>
  )
}
