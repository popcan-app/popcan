import { useEffect, useRef, useState } from "react"
import { meGet, meKeysCreate, meKeysEnd, meKeysList, type Me, type MyApp, type NewDeviceKey } from "../../api/api.gen"
import { Problem } from "../../auth/frame"
import { MEMBER, signInWithPasskey } from "../../auth/passkey"
import { t } from "../../i18n"
import { ErrorLine, errorText, useAct } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import { KeyList, NameDialog, ReadyDialog } from "../device-keys/parts"
import { Dlg, DlgActions } from "../settings/quiet"
import { refused, type Say } from "./bits"

/** Asks for the passkey once more, since a key stays when this browser is signed out. */
function Confirm({ me, onClose, onDone }: { me: Me; onClose: () => void; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const [say, setSay] = useState<Say>()
  const closed = useRef(new AbortController())
  useEffect(() => {
    const now = new AbortController()
    closed.current = now
    return () => now.abort()
  }, [])
  const go = () => {
    const { signal } = closed.current
    setBusy(true)
    setSay(undefined)
    signInWithPasskey(signal, MEMBER)
      .then(() => meGet())
      .then((now) => (now.person === me.person ? signal.aborted || onDone() : window.location.reload()))
      .catch((e: unknown) => signal.aborted || setSay(refused(e)))
      .finally(() => signal.aborted || setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("devicekeys.confirm")}
      description={t("devicekeys.confirmText")}
      footer={<DlgActions onCancel={onClose} label={t("devicekeys.confirmUse")} busy={busy} onDo={go} />}
    >
      <Problem calm={say?.calm}>{say?.say}</Problem>
    </Dlg>
  )
}

/** This person's own devices that open an app with a key. */
export function Devices({ app, me, onClose }: { app: MyApp; me: Me; onClose: () => void }) {
  const q = useQuery(`my-keys:${app.id}`, () => meKeysList({ app: app.id }))
  const [at, setAt] = useState<"list" | "name" | "confirm">("list")
  const [wanted, setWanted] = useState("")
  const [made, setMade] = useState<NewDeviceKey>()
  const [failed, setFailed] = useState<string>()
  const [busy, setBusy] = useState(false)
  const end = useAct(q.reload)
  const make = (name: string) => {
    setWanted(name)
    setBusy(true)
    setFailed(undefined)
    meKeysCreate({ app: app.id }, { name })
      .then(
        (k) => {
          setMade(k)
          setAt("list")
          q.reload()
        },
        (e: unknown) => {
          setAt(needsReauth(e) ? "confirm" : "name")
          if (!needsReauth(e)) setFailed(errorText(e))
        },
      )
      .finally(() => setBusy(false))
  }
  const toList = () => setAt("list")
  if (made && q.data) return <ReadyDialog made={made} data={q.data} onClose={() => setMade(undefined)} />
  if (at === "confirm") return <Confirm me={me} onClose={toList} onDone={() => make(wanted)} />
  if (at === "name")
    return (
      <NameDialog
        app={app.title}
        phones={q.data?.phones ?? ""}
        busy={busy}
        error={failed}
        onClose={toList}
        onName={make}
      />
    )
  return (
    <Dlg onClose={onClose} title={t("member.app.devicesOf", { app: app.title })} description={t("devicekeys.text")}>
      <Loaded q={q}>
        {(data) => (
          <KeyList
            untitled
            data={data}
            onConnect={() => setAt("name")}
            onEnd={(k) => end.act(k.id, () => meKeysEnd({ app: app.id, id: k.id }))}
          />
        )}
      </Loaded>
      <ErrorLine text={end.error} />
    </Dlg>
  )
}
