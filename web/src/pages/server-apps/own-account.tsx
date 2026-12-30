import { Field, Input } from "@popcan/ui"
import { useState } from "react"
import { serverAppsSigninPut } from "../../api/api.gen"
import { t } from "../../i18n"
import { Act, Dlg, Row } from "../settings/quiet"
import { tried } from "./bits"

export function OtherPassword({
  app,
  login,
  onSaved,
}: {
  app: { id: string; title: string }
  login: string
  onSaved: () => void
}) {
  const [name, setName] = useState(login)
  const [password, setPassword] = useState("")
  const [busy, setBusy] = useState(false)
  const save = () => {
    setBusy(true)
    void tried(() => serverAppsSigninPut({ app: app.id }, { login: name.trim(), password })).then((done) => {
      setBusy(false)
      if (done) onSaved()
    })
  }
  return (
    <form
      className="grid min-w-0 gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!busy && name.trim() && password) save()
      }}
    >
      <p className="text-sm text-pretty text-muted-foreground">
        {t("serverapps.open.otherText", { title: app.title })}
      </p>
      <Field label={t("serverapps.card.name")}>
        <Input autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t("serverapps.card.password")}>
        <Input
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
      </Field>
      <Act type="submit" variant="neutral" loading={busy} disabled={!name.trim() || !password}>
        {t("common.action.save")}
      </Act>
    </form>
  )
}

/** An account the owner made in the app themselves, for Popcan to keep. */
export function OwnAccount({
  app,
  login,
  onSaved,
}: {
  app: { id: string; title: string }
  login: string
  onSaved: () => void
}) {
  const [open, setOpen] = useState(false)
  const label = t("serverapps.account.title", { title: app.title })
  return (
    <>
      <Row label={label} hint={login ? t("serverapps.account.kept", { login }) : t("serverapps.account.hint")}>
        <Act onClick={() => setOpen(true)}>{t(login ? "serverapps.open.other" : "serverapps.account.give")}</Act>
      </Row>
      {open && (
        <Dlg title={label} onClose={() => setOpen(false)}>
          <OtherPassword
            app={app}
            login={login}
            onSaved={() => {
              setOpen(false)
              onSaved()
            }}
          />
        </Dlg>
      )}
    </>
  )
}
