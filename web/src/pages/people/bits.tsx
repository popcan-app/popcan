import { Button, CopyField, Field, Input } from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import type { PersonInvitation } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useCopied } from "../../lib/clipboard"
import { shortDate } from "../../lib/format"
import type { Settings } from "../../lib/settings"
import { Dlg, PageRow, Row } from "../settings/quiet"
import { goodEmail, invitationLink, panelOrigin, takesPasskeys } from "./model"

/** Says that nobody can come in while Popcan has no address for passkeys. */
export function NoAddress({ s }: { s: Settings }) {
  if (!s.ready || takesPasskeys(panelOrigin(s))) return null
  return (
    <div role="note" className="grid min-w-0">
      <Row label={t("people.address.missing")} hint={t("people.address.missingHint")} />
      <PageRow page="address" label={t("people.address.open")} />
    </div>
  )
}

/** The link of an invitation, which the server tells only once. */
export function LinkDialog({ made, origin, onClose }: { made: PersonInvitation; origin: string; onClose: () => void }) {
  const { copied, onCopy } = useCopied()
  const { name } = made.person
  const link = invitationLink(origin, made.token)
  return (
    <Dlg
      sticky
      onClose={onClose}
      title={t("people.link.title", { name })}
      description={t("people.link.text", { name })}
      footer={
        <>
          <Button onClick={onClose}>{t("common.action.done")}</Button>
          <Button variant="neutral" disabled={!onCopy} onClick={() => onCopy?.(link)}>
            {t(copied === link ? "people.link.copied" : "people.link.copy")}
          </Button>
        </>
      }
    >
      <CopyField {...kitProps.copyField} wrap value={link} label={t("people.link.label", { name })} />
      <div className="grid min-w-0">
        <Row
          label={t("people.link.once", { date: shortDate(made.expires) })}
          hint={t("people.link.onceHint", { name })}
        />
        <Row label={t("people.link.shown")} hint={t("people.link.shownHint")} />
        <Row label={t("people.link.address")} hint={t("people.link.addressHint", { host: new URL(origin).host })} />
      </div>
    </Dlg>
  )
}

export interface NameAndEmail {
  name: string
  email: string
}

/** The two things Popcan keeps about somebody. */
export function PersonForm({
  id,
  start,
  children,
  onSubmit,
}: {
  id?: string
  start?: NameAndEmail
  children?: ReactNode
  onSubmit: (value: NameAndEmail) => void
}) {
  const own = useId()
  const [name, setName] = useState(start?.name ?? "")
  const [email, setEmail] = useState(start?.email ?? "")
  const [missed, setMissed] = useState(false)
  const value = { name: name.trim(), email: email.trim() }
  const bad = !goodEmail(value.email)
  return (
    <form
      id={id ?? own}
      noValidate
      className="grid min-w-0 gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (!value.name || bad) return setMissed(true)
        onSubmit(value)
      }}
    >
      <Field
        label={t("people.field.name")}
        description={t("people.field.nameHint")}
        error={missed && !value.name ? t("people.field.nameMissing") : undefined}
      >
        <Input
          name="person-name"
          dir="auto"
          autoComplete="off"
          maxLength={80}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </Field>
      <Field
        label={t("people.field.email")}
        description={t("people.field.emailHint")}
        error={missed && bad ? t("people.field.emailBad") : undefined}
      >
        <Input
          name="person-email"
          type="email"
          autoComplete="off"
          maxLength={254}
          value={email}
          onChange={(e) => setEmail(e.target.value)}
        />
      </Field>
      {children}
    </form>
  )
}
