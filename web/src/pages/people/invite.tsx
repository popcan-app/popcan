import { Checkbox } from "@popcan/ui"
import { useMemo, useState } from "react"
import { peopleInvite, type PersonInvitation } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import type { BodyProps } from "../settings/body"
import { useHead } from "../settings/head"
import { Act, Quiet } from "../settings/quiet"
import { noAccounts } from "../server-apps/model"
import { LinkDialog, NoAddress, PersonForm } from "./bits"
import { useHousehold } from "./data"
import { lettingIn, panelOrigin } from "./model"
import { personPath, toPeople } from "./paths"

export function Invite({ s }: BodyProps) {
  const q = useHousehold()
  const [picked, setPicked] = useState<readonly string[]>([])
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<PersonInvitation>()
  useHead(useMemo(() => ({ description: t("people.invite.about") }), []))
  return (
    <>
      <NoAddress s={s} />
      <Loaded q={q}>
        {({ apps }) => (
          <PersonForm
            onSubmit={({ name, email }) => {
              if (busy) return
              setBusy(true)
              void attempt(() =>
                peopleInvite({ name, ...(email ? { email } : {}), apps: [...picked] }).then(setMade),
              ).then(() => setBusy(false))
            }}
          >
            <fieldset className="grid min-w-0 gap-2">
              <legend className="mb-2 text-sm font-medium">{t("people.invite.apps")}</legend>
              {apps.length === 0 ? <Quiet>{t("people.apps.none")}</Quiet> : <Quiet>{t("people.apps.hint")}</Quiet>}
              {apps.map((a) => (
                <label key={a.id} className="flex min-h-9 min-w-0 items-center gap-2.5 text-sm max-md:min-h-11">
                  <Checkbox
                    checked={picked.includes(a.id)}
                    onCheckedChange={(on) =>
                      setPicked((all) => (on === true ? [...all, a.id] : all.filter((id) => id !== a.id)))
                    }
                  />
                  <span className="grid min-w-0 py-1">
                    <bdi className="[overflow-wrap:anywhere]">{a.title}</bdi>
                    {(noAccounts(a) || lettingIn(a)) && (
                      <span className="text-pretty text-muted-foreground">
                        {noAccounts(a) ? t("people.app.noAccountsRow") : lettingIn(a)}
                      </span>
                    )}
                  </span>
                </label>
              ))}
            </fieldset>
            <div className="flex flex-wrap gap-2">
              <Act variant="neutral" type="submit" loading={busy}>
                {t("people.invite.submit")}
              </Act>
              <Act variant="quiet" onClick={toPeople}>
                {t("common.action.cancel")}
              </Act>
            </div>
          </PersonForm>
        )}
      </Loaded>
      {made && (
        <LinkDialog
          made={made}
          origin={panelOrigin(s)}
          onClose={() => {
            setMade(undefined)
            navigate(personPath(made.person.id), true)
          }}
        />
      )}
    </>
  )
}
