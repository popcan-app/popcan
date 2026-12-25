import { backupsOwnStatus, backupsPlanGet, type BackupKeyText, type BackupPlan } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { ShownKey } from "../backups/key"
import { PRESET } from "../backups/words"
import { Answer, Group, Note } from "./parts"

export type Level = BackupPlan["preset"]

const LEVELS = ["light", "full", "off"] as const

/** How often Popcan backs up, or the key that opens what it makes. */
export function BackupsStep({
  level,
  shown,
  onLevel,
}: {
  level: Level | undefined
  shown: BackupKeyText | undefined
  onLevel: (level: Level) => void
}) {
  const plan = useQuery("setup:plan", () => backupsPlanGet())
  const status = useQuery("setup:backups", () => backupsOwnStatus())
  if (shown) return <ShownKey shown={shown} />
  const chosen = level ?? plan.data?.preset
  const st = status.data
  const size = (id: (typeof LEVELS)[number]) => (id === "off" ? undefined : st?.[id])
  return (
    <>
      <Group label={t("setup.backups.label")} hide>
        {LEVELS.map((id) => (
          <Answer
            key={id}
            type="radio"
            name="backups"
            title={t(PRESET[id].name)}
            checked={chosen === id}
            onChange={() => onLevel(id)}
          >
            {[t(PRESET[id].text), size(id) && t("setup.backups.about", { size: bytes(size(id)!) })]
              .filter(Boolean)
              .join(" ")}
          </Answer>
        ))}
      </Group>
      <Note>
        {chosen !== "off" && st?.free ? `${t("setup.backups.free", { size: bytes(st.free) })} ` : ""}
        {t(chosen === "off" ? "setup.backups.offNote" : "setup.backups.note")}
      </Note>
    </>
  )
}
