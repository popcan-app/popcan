import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { t } from "../../i18n"
import type { Access, Kind } from "./stash-model"

const wide =
  "data-[state=unchecked]:[&_[data-slot=radio-group-indicator]]:inset-ring-control px-0 not-disabled:hover:bg-transparent [&_.truncate]:whitespace-normal [&_.truncate]:overflow-visible max-md:min-h-13"

function allText(kind: Kind, passkey: boolean): string {
  if (kind === "card") return t("stash.access.allCard")
  if (kind !== "login") return t("stash.access.allText")
  return t(passkey ? "stash.access.allPasskey" : "stash.access.allLogin")
}

export function AccessChoice({
  value,
  onChange,
  kind,
  passkey = false,
}: {
  value: Access
  onChange: (next: Access) => void
  kind: Kind
  passkey?: boolean
}) {
  return (
    <RadioGroup
      variant="row"
      aria-label={t("stash.access.title")}
      value={value}
      onValueChange={(next) => onChange(next === "me" || next === "all" ? next : "ask")}
    >
      <RadioGroupItem className={wide} value="me" label={t("stash.access.me")} description={t("stash.access.meText")} />
      <RadioGroupItem
        className={wide}
        value="ask"
        label={t("stash.access.ask")}
        description={t(kind === "login" ? "stash.access.askLogin" : "stash.access.askText")}
      />
      <RadioGroupItem className={wide} value="all" label={t("stash.access.all")} description={allText(kind, passkey)} />
    </RadioGroup>
  )
}
