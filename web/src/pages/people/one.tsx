import { useId, useMemo, useState } from "react"
import {
  peopleInviteAgain,
  peopleRemove,
  peopleSignOut,
  peopleUpdate,
  type Person,
  type PersonInvitation,
  type ServerApp,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine, useAct } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import type { BodyProps } from "../settings/body"
import { useHead } from "../settings/head"
import { Act, Ask, Dlg, DlgActions, Flip, Group, NoRows, OpenRow, Row } from "../settings/quiet"
import { noAccounts } from "../server-apps/model"
import { LinkDialog, NoAddress, PersonForm } from "./bits"
import { setApp, useHousehold } from "./data"
import { Logins } from "./logins"
import { lettingIn, panelOrigin, stateLine, stateOf } from "./model"
import { PEOPLE, toPeople } from "./paths"

function EditDialog({ person, onClose, onDone }: { person: Person; onClose: () => void; onDone: () => void }) {
  const form = useId()
  const { busy, error, act } = useAct(onDone)
  return (
    <Dlg
      onClose={onClose}
      title={t("people.one.edit")}
      footer={<DlgActions onCancel={onClose} form={form} label={t("common.action.save")} busy={busy !== undefined} />}
    >
      <PersonForm
        id={form}
        start={person}
        onSubmit={({ name, email }) =>
          act("save", () => peopleUpdate({ id: person.id }, { name, ...(email ? { email } : {}) }).then(onClose))
        }
      >
        <ErrorLine text={error} />
      </PersonForm>
    </Dlg>
  )
}

type Open = "edit" | "link" | "out" | "remove"

function One({
  person,
  apps,
  now,
  reload,
  onLink,
}: {
  person: Person
  apps: readonly ServerApp[]
  now: number
  reload: () => void
  onLink: (made: PersonInvitation) => void
}) {
  const [open, setOpen] = useState<Open>()
  const close = () => setOpen(undefined)
  const { id, name } = person
  const state = stateOf(person, now)
  const here = state === "here"
  const ask = (
    <Act variant={here ? "ghost" : "neutral"} onClick={() => setOpen("link")}>
      {t("people.relink.ask")}
    </Act>
  )
  return (
    <>
      {here ? null : (
        <Row
          label={t(`people.state.${state}`)}
          hint={
            state === "invited"
              ? t("people.state.invitedHint", { date: shortDate(person.invited) })
              : t("people.state.endedHint")
          }
        >
          {ask}
        </Row>
      )}
      <Group title={t("people.one.apps", { name })} description={t("people.one.appsHint")}>
        {apps.length === 0 ? <NoRows>{t("people.apps.none")}</NoRows> : null}
        {apps.map((a) => (
          <Flip
            key={a.id}
            label={<bdi>{a.title}</bdi>}
            hint={noAccounts(a) ? t("people.app.noAccountsRow") : lettingIn(a)}
            name={t("people.app.may", { name, app: a.title })}
            checked={person.apps.includes(a.id)}
            onChange={(on) => void attempt(() => setApp(id, a.id, on).finally(reload))}
          />
        ))}
      </Group>
      <Logins person={person} apps={apps} reload={reload} />
      <Group title={t("people.one.about", { name })}>
        <Row label={t("people.one.nameAndEmail")} hint={<bdi>{person.email || t("people.one.noEmail")}</bdi>}>
          <Act aria-label={t("people.one.edit")} onClick={() => setOpen("edit")}>
            {t("people.one.change")}
          </Act>
        </Row>
        {here ? (
          <>
            <Row
              label={t("people.one.passkeys", { count: person.passkeys })}
              hint={t("people.one.passkeysHint", { name })}
            >
              {ask}
            </Row>
            <Row label={t("people.one.signOut")} hint={t("people.one.signOutHint", { name })}>
              <Act aria-label={t("people.one.signOut")} onClick={() => setOpen("out")}>
                {t("people.one.signOutConfirm")}
              </Act>
            </Row>
          </>
        ) : null}
        <div className="pt-3">
          <Act variant="danger-ghost" onClick={() => setOpen("remove")}>
            {here ? t("people.one.remove", { name }) : t("people.one.withdraw")}
          </Act>
        </div>
      </Group>
      {open === "edit" && <EditDialog person={person} onClose={close} onDone={reload} />}
      <Ask
        open={open === "link"}
        onClose={close}
        title={t("people.relink.question", { name })}
        description={t("people.relink.hint", { name })}
        confirm={t("people.relink.ask")}
        tone="primary"
        onConfirm={() => void attempt(() => peopleInviteAgain({ id }).then(onLink).finally(reload))}
      />
      <Ask
        open={open === "out"}
        onClose={close}
        title={t("people.one.signOutQuestion", { name })}
        description={t("people.one.signOutHint", { name })}
        confirm={t("people.one.signOutConfirm")}
        tone="primary"
        onConfirm={() => void attempt(() => peopleSignOut({ id }).finally(reload))}
      />
      <Ask
        open={open === "remove"}
        onClose={close}
        title={t(here ? "people.one.removeQuestion" : "people.one.withdrawQuestion", { name })}
        description={t(here ? "people.one.removeHint" : "people.one.withdrawHint", { name })}
        confirm={t(here ? "common.action.remove" : "people.one.withdrawConfirm")}
        tone="danger"
        onConfirm={() =>
          void attempt(() =>
            peopleRemove({ id }).then(toPeople, (e: unknown) => {
              reload()
              throw e
            }),
          )
        }
      />
    </>
  )
}

/** One person: what they may open, their way in, and their removal. */
export function OnePerson({ s, now, item }: BodyProps) {
  const q = useHousehold()
  const [made, setMade] = useState<PersonInvitation>()
  const person = q.data?.people.find((p) => p.id === item)
  const title = person?.name
  const line = person && stateLine(person, now)
  useHead(useMemo(() => ({ title, description: line }), [title, line]))
  return (
    <>
      <NoAddress s={s} />
      <Loaded q={q}>
        {({ apps }) =>
          person ? (
            <One key={person.id} person={person} apps={apps} now={now} reload={q.reload} onLink={setMade} />
          ) : (
            <>
              <NoRows>{t("people.gone.text")}</NoRows>
              <OpenRow label={t("people.gone.back")} href={PEOPLE} />
            </>
          )
        }
      </Loaded>
      {made && <LinkDialog made={made} origin={panelOrigin(s)} onClose={() => setMade(undefined)} />}
    </>
  )
}
