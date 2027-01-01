import { Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { peopleLoginDelete, peopleLoginPut, type Person, type ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine, useAct } from "../../lib/act"
import { Act, Ask, Dlg, DlgActions, Group, Row } from "../settings/quiet"
import { accountOf, type AccountState } from "./model"

function accountText(state: AccountState | undefined, name: string): string {
  switch (state) {
    case "itself":
      return t("people.login.itself")
    case "joined":
      return t("people.login.joined", { name })
    case "apart":
      return t("people.login.apart", { name })
    case "taken":
      return t("people.login.taken", { name })
    case "given":
      return t("people.login.given", { name })
    default:
      return t("people.login.none")
  }
}

function LoginDialog({
  person,
  app,
  onClose,
  onDone,
}: {
  person: Person
  app: ServerApp
  onClose: () => void
  onDone: () => void
}) {
  const form = useId()
  const [login, setLogin] = useState("")
  const [password, setPassword] = useState("")
  const { busy, error, act } = useAct(onDone)
  const ready = login.trim() !== "" && password !== ""
  return (
    <Dlg
      onClose={onClose}
      title={t("people.login.giveOf", { app: app.title })}
      description={t("people.login.given", { name: person.name })}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("common.action.save")}
          busy={busy !== undefined}
          disabled={!ready}
        />
      }
    >
      <form
        id={form}
        noValidate
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (ready)
            act("save", () =>
              peopleLoginPut({ id: person.id, app: app.id }, { login: login.trim(), password }).then(onClose),
            )
        }}
      >
        <Field label={t("people.login.name", { app: app.title })}>
          <Input
            name="app-login"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={254}
            value={login}
            onChange={(e) => setLogin(e.target.value)}
          />
        </Field>
        <Field label={t("people.login.password", { app: app.title })}>
          <Input
            name="app-password"
            type="password"
            autoComplete="new-password"
            maxLength={1024}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <ErrorLine text={error} />
      </form>
    </Dlg>
  )
}

/** The accounts a person has inside the apps, kept for them to see. */
export function Logins({ person, apps, reload }: { person: Person; apps: readonly ServerApp[]; reload: () => void }) {
  const [open, setOpen] = useState<{ do: "give" | "forget"; app: ServerApp }>()
  const close = () => setOpen(undefined)
  const { name } = person
  const shown = apps.filter((a) => person.apps.includes(a.id) || accountOf(person, a.id))
  if (shown.length === 0) return null
  const itself = shown.every((a) => ["itself", "joined"].includes(accountOf(person, a.id) ?? ""))
  return (
    <Group
      title={t("people.login.title")}
      description={t(itself ? "people.login.aboutItself" : "people.login.about", { name })}
    >
      {shown.map((app) => {
        const state = accountOf(person, app.id)
        if (state === "itself" || state === "taken")
          return (
            <Row key={app.id} label={<bdi>{app.title}</bdi>} hint={accountText(state, name)}>
              <Act
                aria-label={t("people.login.alreadyOf", { name, app: app.title })}
                onClick={() => setOpen({ do: "give", app })}
              >
                {t("people.login.already", { name })}
              </Act>
            </Row>
          )
        const given = state !== undefined
        return (
          <Row key={app.id} label={<bdi>{app.title}</bdi>} hint={accountText(state, name)}>
            <Act
              aria-label={t(given ? "people.login.changeOf" : "people.login.giveOf", { app: app.title })}
              onClick={() => setOpen({ do: "give", app })}
            >
              {t(given ? "people.login.change" : "people.login.give")}
            </Act>
            {given ? (
              <Act
                variant="danger-ghost"
                aria-label={t("people.login.forgetOf", { app: app.title })}
                onClick={() => setOpen({ do: "forget", app })}
              >
                {t("common.action.remove")}
              </Act>
            ) : null}
          </Row>
        )
      })}
      {open?.do === "give" && <LoginDialog person={person} app={open.app} onClose={close} onDone={reload} />}
      <Ask
        open={open?.do === "forget"}
        onClose={close}
        title={t("people.login.forget", { app: open?.app.title ?? "" })}
        description={t("people.login.forgetHint", { name, app: open?.app.title ?? "" })}
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={() =>
          open && void attempt(() => peopleLoginDelete({ id: person.id, app: open.app.id }).finally(reload))
        }
      />
    </Group>
  )
}
