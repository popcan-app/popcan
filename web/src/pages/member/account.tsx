import { Field, Input, StatusLabel } from "@popcan/ui"
import { useEffect, useId, useRef, useState } from "react"
import {
  meGet,
  mePasskeysBegin,
  mePasskeysDelete,
  mePasskeysFinish,
  mePasskeysList,
  mePasskeysRename,
  meSessionsEnd,
  meSessionsList,
  type Me,
  type MyPasskey,
} from "../../api/api.gen"
import { MEMBER, signInWithPasskey } from "../../auth/passkey"
import { Problem } from "../../auth/frame"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { createPasskey, dismissed, passkeysAvailable } from "../../lib/webauthn"
import { needsReauth } from "../../shell/reauth"
import { Act, Ask, Dlg, DlgActions, Group, Row } from "../settings/quiet"
import { browserName, saidWhen } from "../settings/said"
import { refused, type Say } from "./bits"

const MAX_NAME = 80

/** Adds a passkey. When the sign-in is a while old, one the person has is asked for first. */
function AddPasskey({
  me,
  onClose,
  onAdded,
  onSwitched,
}: {
  me: Me
  onClose: () => void
  onAdded: () => void
  onSwitched: () => void
}) {
  const form = useId()
  const [name, setName] = useState(() => browserName(navigator.userAgent).slice(0, MAX_NAME))
  const [old, setOld] = useState(false)
  const [busy, setBusy] = useState(false)
  const [say, setSay] = useState<Say>()
  const closed = useRef(new AbortController())
  useEffect(() => {
    const now = new AbortController()
    closed.current = now
    return () => now.abort()
  }, [])
  const run = (what: () => Promise<void>, failed: (e: unknown) => void) => {
    const { signal } = closed.current
    setBusy(true)
    setSay(undefined)
    what()
      .catch((e: unknown) => signal.aborted || failed(e))
      .finally(() => signal.aborted || setBusy(false))
  }
  const make = () =>
    run(
      async () => {
        const { signal } = closed.current
        const b = await mePasskeysBegin({ name: name.trim() })
        const response = await createPasskey(b.options)
        signal.throwIfAborted()
        await mePasskeysFinish({ ceremony: b.ceremony, response })
        onAdded()
        onClose()
      },
      (e) => {
        if (needsReauth(e)) setOld(true)
        else setSay(dismissed(e) ? { say: t("member.add.stopped"), calm: true } : { say: t("member.error.generic") })
      },
    )
  const confirm = () =>
    run(
      async () => {
        await signInWithPasskey(closed.current.signal, MEMBER)
        if ((await meGet()).person !== me.person) return onSwitched()
        setOld(false)
        setSay({ say: t("member.add.again"), calm: true })
      },
      (e) => setSay(refused(e)),
    )
  return (
    <Dlg
      onClose={onClose}
      title={t(old ? "member.add.confirm" : "settings.security.passkeys.add")}
      description={t(old ? "member.add.confirmText" : "settings.security.passkeys.addHint")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t(old ? "auth.signIn.usePasskey" : "settings.action.goOn")}
          busy={busy}
          disabled={!old && !name.trim()}
        />
      }
    >
      <form
        id={form}
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!busy) (old ? confirm : make)()
        }}
      >
        {old ? null : (
          <Field label={t("settings.security.passkeys.name")}>
            <Input
              name="passkey-name"
              dir="auto"
              value={name}
              maxLength={MAX_NAME}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
        )}
        <Problem calm={say?.calm}>{say?.say}</Problem>
      </form>
    </Dlg>
  )
}

function RenamePasskey({ passkey, onClose, onDone }: { passkey: MyPasskey; onClose: () => void; onDone: () => void }) {
  const form = useId()
  const [name, setName] = useState(passkey.name)
  const { busy, error, act } = useAct(onDone)
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.security.passkeys.rename")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("common.action.save")}
          busy={busy !== undefined}
          disabled={!name.trim()}
        />
      }
    >
      <form
        id={form}
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) act("name", () => mePasskeysRename({ id: passkey.id }, { name: name.trim() }).then(onClose))
        }}
      >
        <Field label={t("settings.security.passkeys.name")}>
          <Input dir="auto" value={name} maxLength={MAX_NAME} onChange={(e) => setName(e.target.value)} />
        </Field>
        <ErrorLine text={error} />
      </form>
    </Dlg>
  )
}

function Passkeys({
  me,
  now,
  onChanged,
  onSwitched,
}: {
  me: Me
  now: number
  onChanged: () => void
  onSwitched: () => void
}) {
  const q = useQuery("my-passkeys", () => mePasskeysList())
  const [open, setOpen] = useState<{ do: "add" } | { do: "rename" | "remove"; passkey: MyPasskey }>()
  const close = () => setOpen(undefined)
  const { reload } = q
  const { busy, error, act } = useAct(() => {
    reload()
    onChanged()
  })
  const can = passkeysAvailable()
  const removed = open?.do === "remove" ? open.passkey : undefined
  return (
    <Group
      title={t("member.account.passkeys")}
      description={t(can ? "member.account.keysAbout" : "member.account.keysHere")}
      action={can && <Act onClick={() => setOpen({ do: "add" })}>{t("settings.security.passkeys.add")}</Act>}
    >
      <Loaded q={q}>
        {(list) =>
          list.map((p) => (
            <Row
              key={p.id}
              label={<bdi>{p.name}</bdi>}
              hint={
                p.lastUsed
                  ? t("settings.security.passkeys.used", {
                      added: shortDate(p.created),
                      used: saidWhen(p.lastUsed, now),
                    })
                  : t("settings.security.passkeys.unused", { added: shortDate(p.created) })
              }
            >
              <Act
                variant="quiet"
                aria-label={t("settings.security.passkeys.renameOf", { name: p.name })}
                onClick={() => setOpen({ do: "rename", passkey: p })}
              >
                {t("common.action.rename")}
              </Act>
              {list.length > 1 ? (
                <Act
                  variant="danger-ghost"
                  loading={busy === p.id}
                  aria-label={t("settings.action.removeOf", { name: p.name })}
                  onClick={() => setOpen({ do: "remove", passkey: p })}
                >
                  {t("common.action.remove")}
                </Act>
              ) : null}
            </Row>
          ))
        }
      </Loaded>
      <ErrorLine text={error} />
      {open?.do === "add" && <AddPasskey me={me} onClose={close} onAdded={reload} onSwitched={onSwitched} />}
      {open?.do === "rename" && <RenamePasskey passkey={open.passkey} onClose={close} onDone={reload} />}
      <Ask
        open={removed !== undefined}
        onClose={close}
        title={t("settings.security.passkeys.removeQuestion", { name: removed?.name ?? "" })}
        description={t("member.account.removeHint")}
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={() => removed && act(removed.id, () => mePasskeysDelete({ id: removed.id }))}
      />
    </Group>
  )
}

export function MemberAccount({ me, onOut, onSwitched }: { me: Me; onOut: () => void; onSwitched: () => void }) {
  const now = useNow(60_000)
  const q = useQuery("my-sessions", () => meSessionsList())
  const [asked, setAsked] = useState(false)
  const { error, act } = useAct(q.reload)
  return (
    <div className="mx-auto grid w-full max-w-160 content-start gap-9 px-4 pt-6 pb-16 md:px-8 md:pt-10">
      <div className="grid gap-1.5">
        <h2 dir="auto" className="text-3xl font-medium tracking-tight [overflow-wrap:anywhere]">
          {me.name}
        </h2>
        {me.email ? <bdi className="text-base text-muted-foreground">{me.email}</bdi> : null}
        <p className="text-base text-pretty text-muted-foreground">{t("member.account.about", { host: me.host })}</p>
      </div>
      <Passkeys me={me} now={now} onChanged={q.reload} onSwitched={onSwitched} />
      <Group
        title={t("member.account.browsers")}
        action={
          (q.data?.length ?? 0) > 1 && (
            <Act variant="danger-ghost" onClick={() => setAsked(true)}>
              {t("member.account.outOthers")}
            </Act>
          )
        }
      >
        <Loaded q={q}>
          {(list) =>
            list.map((ss) => (
              <Row
                key={`${ss.created}:${ss.lastUsed}:${ss.here}:${ss.userAgent}`}
                label={<bdi>{browserName(ss.userAgent)}</bdi>}
                hint={t("member.account.since", { time: saidWhen(ss.created, now) })}
              >
                {ss.here ? <StatusLabel status="ok">{t("member.account.here")}</StatusLabel> : null}
              </Row>
            ))
          }
        </Loaded>
        <ErrorLine text={error} />
        <div className="pt-3">
          <Act onClick={onOut}>{t("member.account.out")}</Act>
        </div>
      </Group>
      <Group title={t("member.account.sees", { host: me.host })}>
        <p className="text-sm text-pretty text-muted-foreground">{t("member.account.seesHint", { host: me.host })}</p>
      </Group>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("member.account.outOthersQuestion")}
        description={t("member.account.outOthersHint")}
        confirm={t("member.account.outOthers")}
        tone="primary"
        onConfirm={() => act("others", () => meSessionsEnd())}
      />
    </div>
  )
}
