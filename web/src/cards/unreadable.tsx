import { t } from "../i18n"

export function Unreadable() {
  return <p className="p-3 text-sm text-muted-foreground">{t("cards.unreadable")}</p>
}
