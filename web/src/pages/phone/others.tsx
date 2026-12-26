import { useState } from "react"
import { phoneMoveDiscard, type MachinePhoneOther } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { said } from "../machines/model"
import { Act, Ask, Group, Row } from "../settings/quiet"

const hintOf = (o: MachinePhoneOther): string =>
  o.known && o.copies > 0
    ? t("machines.phone.other.leftCopies", { count: o.copies })
    : t(`machines.phone.other.${o.known ? "left" : o.same ? "same" : "unknown"}`)

/** Phones that lie on servers where the one in use is not. None goes without the owner's word. */
export function OtherPhones({
  others,
  nameOf,
  reload,
}: {
  others: readonly MachinePhoneOther[]
  nameOf: (machine: string) => string
  reload: () => void
}) {
  const [asked, setAsked] = useState<MachinePhoneOther>()
  if (others.length === 0) return null
  const copies = asked && asked.copies > 0 ? ` ${t("machines.phone.other.askCopies", { count: asked.copies })}` : ""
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
        description={t(asked?.known ? "machines.phone.other.askLeft" : "machines.phone.other.askText") + copies}
        confirm={t("common.action.delete")}
        tone="danger"
        onConfirm={() => {
          if (asked) void attempt(() => said(() => phoneMoveDiscard({ machine: asked.machine })).finally(reload))
        }}
      />
    </Group>
  )
}
