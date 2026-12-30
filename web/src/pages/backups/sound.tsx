import { Switch } from "@popcan/ui"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Row } from "./bits"

/** Whether recordings of calls go into the backups too. */
export const SoundRow = ({ on, size, onChange }: { on: boolean; size?: number; onChange: (on: boolean) => void }) => (
  <Row
    label={t("backups.sound.title")}
    hint={size ? t("backups.sound.hint", { size: bytes(size) }) : t("backups.sound.none")}
  >
    <Switch
      className="max-md:before:-inset-3.5"
      aria-label={t("backups.sound.title")}
      checked={on}
      onCheckedChange={onChange}
    />
  </Row>
)
