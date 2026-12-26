import { useState } from "react"
import { phoneMoveDiscard, type OtherPhone } from "../../api/phone-move"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { said } from "../machines/model"
import { Act, Ask, Group, Row } from "../settings/quiet"

const hintOf = (o: OtherPhone): string => t(`machines.phone.other.${o.known ? "left" : o.same ? "same" : "unknown"}`)

/** Phones that lie on servers where the one in use is not. None goes without the owner's word. */
export function OtherPhones({
  others,
  nameOf,
  reload,
}: {
  others: readonly OtherPhone[]
  nameOf: (machine: string) => string
  reload: () => void
}) {
  const [asked, setAsked] = useState<OtherPhone>()
  if (others.length === 0) return null
  const title = asked && t("machines.phone.other.ask", { name: nameOf(asked.machine) })
  return (
    <Group title={t("machines.phone.other.elsewhere")}>
      {others.map((o) => (
        <Row key={o.machine} label={t("machines.phone.other.name", { name: nameOf(o.machine) })} hint={hintOf(o)}>
          <Act
            variant="danger-ghost"
            aria-label={t("machines.phone.other.ask", { name: nameOf(o.machine) })}
            onClick={() => setAsked(o)}
          >
            {t("common.action.delete")}
          </Act>
        </Row>
      ))}
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={title ?? ""}
        description={t(asked?.known ? "machines.phone.other.askLeft" : "machines.phone.other.askText")}
        confirm={t("common.action.delete")}
        tone="danger"
        onConfirm={() => {
          if (asked) void attempt(() => said(() => phoneMoveDiscard(asked.machine)).finally(reload))
        }}
      />
    </Group>
  )
}
