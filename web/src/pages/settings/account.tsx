import { Button, Checkbox, Field, Input, PasswordForm, StatusLabel } from "@popcan/ui"
import { useId, useState } from "react"
import {
  passkeyAddBegin,
  passkeyAddFinish,
  passkeyDelete,
  passkeyRename,
  passkeysList,
  passwordChange,
  recoveryCodes,
  recoveryCodesNew,
  sessionRevoke,
  sessionsList,
  sessionsRevokeOthers,
  sessionState,
  tokensList,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { shortDate } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { createPasskey, passkeysAvailable, unlessDismissed } from "../../lib/webauthn"
import type { BodyProps } from "./body"
import { settingsPath } from "./map"
import { splitTokens } from "./model"
import { Act, Ask, Dlg, DlgActions, Group, OpenRow, PageRow, Row, SettingPick, dayOptions } from "./quiet"
import { browserName, saidWhen } from "./said"

const MAX_NAME = 80

function NameDialog({
  title,
  description,
  start,
  label,
  onClose,
  onName,
}: {
  title: string
  description?: string
  start: string
  label: string
  onClose: () => void
  onName: (name: string) => void
}) {
  const form = useId()
  const [name, setName] = useState(start)
  return (
    <Dlg
      onClose={onClose}
      title={title}
      description={description}
      footer={<DlgActions onCancel={onClose} form={form} label={label} disabled={!name.trim()} />}
    >
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          if (!name.trim()) return
          onClose()
          onName(name.trim())
        }}
      >
        <Field label={t("settings.security.passkeys.name")}>
          <Input dir="auto" value={name} maxLength={MAX_NAME} onChange={(e) => setName(e.target.value)} />
        </Field>
      </form>
    </Dlg>
  )
}

function Passkeys({ now, password }: { now: number; password: boolean | undefined }) {
  const q = useQuery("settings-passkeys", () => passkeysList())
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState<{ do: "add" } | { do: "rename" | "remove"; id: string; name: string }>()
  const close = () => setOpen(undefined)
  const here = passkeysAvailable()
  const secure = window.isSecureContext
  const none = q.data?.length === 0
  const only = q.data?.length === 1
  const add = (name: string) => {
    setBusy(true)
    void attempt(() =>
      unlessDismissed(async () => {
        const begin = await passkeyAddBegin({ name })
        const response = await createPasskey(begin.options)
        await passkeyAddFinish({ ceremony: begin.ceremony, response })
        q.reload()
      }),
    ).then(() => setBusy(false))
  }
  return (
    <Group
      title={t("settings.security.passkeys.title")}
      description={t(
        secure
          ? here
            ? "settings.security.passkeys.about"
            : "settings.security.passkeys.unsupported"
          : "settings.security.passkeys.insecure",
      )}
      action={
        here && (
          <Act variant={none ? "neutral" : "ghost"} loading={busy} onClick={() => setOpen({ do: "add" })}>
            {t("settings.security.passkeys.add")}
          </Act>
        )
      }
    >
      <Loaded q={q}>
        {(list) =>
          list.map((p) => (
            <Row
              key={p.id}
              label={<bdi>{p.name}</bdi>}
              hint={
                <>
                  {p.lastUsed
                    ? t("settings.security.passkeys.used", {
                        added: shortDate(p.created),
                        used: saidWhen(p.lastUsed, now),
                      })
                    : t("settings.security.passkeys.unused", { added: shortDate(p.created) })}
                  {only && password === false && (
                    <span className="block">{t("settings.security.passkeys.passwordFirst")}</span>
                  )}
                </>
              }
            >
              <Act
                variant="quiet"
                aria-label={t("settings.security.passkeys.renameOf", { name: p.name })}
                onClick={() => setOpen({ do: "rename", id: p.id, name: p.name })}
              >
                {t("common.action.rename")}
              </Act>
              <Act
                variant="danger-ghost"
                disabled={only && password === false}
                aria-label={t("settings.action.removeOf", { name: p.name })}
                onClick={() => setOpen({ do: "remove", id: p.id, name: p.name })}
              >
                {t("common.action.remove")}
              </Act>
            </Row>
          ))
        }
      </Loaded>
      {!secure && (
        <PageRow
          page="address"
          label={t("settings.security.passkeys.address")}
          hint={t("settings.map.address.about")}
        />
      )}
      {none && secure && (
        <Row
          label={t("settings.security.passkeys.none")}
          hint={password ? t("settings.security.passkeys.noneHint") : undefined}
        />
      )}
      {open?.do === "add" && (
        <NameDialog
          title={t("settings.security.passkeys.add")}
          description={t("settings.security.passkeys.addHint")}
          start={browserName(navigator.userAgent).slice(0, MAX_NAME)}
          label={t("settings.action.goOn")}
          onClose={close}
          onName={add}
        />
      )}
      {open?.do === "rename" && (
        <NameDialog
          title={t("settings.security.passkeys.rename")}
          start={open.name}
          label={t("common.action.save")}
          onClose={close}
          onName={(name) => void attempt(() => passkeyRename({ id: open.id }, { name }).then(q.reload))}
        />
      )}
      <Ask
        open={open?.do === "remove"}
        onClose={close}
        title={open?.do === "remove" ? t("settings.security.passkeys.removeQuestion", { name: open.name }) : ""}
        description={t(only ? "settings.security.passkeys.removeLast" : "settings.security.passkeys.removeHint")}
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={() => open?.do === "remove" && void attempt(() => passkeyDelete({ id: open.id }).then(q.reload))}
      />
    </Group>
  )
}

function PasswordDialog({ has, onClose, onDone }: { has: boolean; onClose: () => void; onDone: () => void }) {
  const form = useId()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const title = t(has ? "settings.panel.security.password.change" : "settings.panel.security.password.set")
  return (
    <Dlg
      onClose={onClose}
      title={title}
      description={t("settings.panel.security.password.others")}
      footer={<DlgActions onCancel={onClose} form={form} label={title} busy={busy} />}
    >
      <PasswordForm
        {...kitProps.passwordForm}
        id={form}
        className="[&>div:last-child]:hidden"
        requireCurrent={has}
        minLength={10}
        maxLength={1024}
        pending={busy}
        errors={error ? (has ? { current: error } : { form: error }) : undefined}
        onSubmit={(v) => {
          setBusy(true)
          setError(undefined)
          passwordChange(v)
            .then(() => {
              onDone()
              onClose()
            })
            .catch((e: unknown) =>
              setError(
                e instanceof ApiError && e.status < 500
                  ? e.status === 429
                    ? e.message
                    : t("settings.panel.security.password.wrong")
                  : t("app.error"),
              ),
            )
            .finally(() => setBusy(false))
        }}
      />
    </Dlg>
  )
}

function CodesDialog({ codes, onClose }: { codes: string[]; onClose: () => void }) {
  const [saved, setSaved] = useState(false)
  const [early, setEarly] = useState(false)
  const [copied, setCopied] = useState(false)
  return (
    <Dlg
      sticky
      onClose={() => (saved ? onClose() : setEarly(true))}
      title={t("settings.security.codes.yours")}
      description={t("settings.panel.security.codes.once")}
      footer={
        <>
          <Button onClick={() => copy(codes.join("\n"), () => setCopied(true))}>
            {copied ? t("settings.panel.copied") : t("common.action.copy")}
          </Button>
          <Button variant="neutral" disabled={!saved} onClick={onClose}>
            {t("common.action.done")}
          </Button>
        </>
      }
    >
      <ol className="grid grid-cols-2 gap-x-4 gap-y-2.5 rounded-xl bg-hover p-4 text-center font-mono text-base tabular-nums select-text max-md:px-2 max-md:text-sm">
        {codes.map((c) => (
          <li key={c} className="[overflow-wrap:anywhere]">
            {c}
          </li>
        ))}
      </ol>
      <label className="flex min-h-8 items-center gap-2.5 text-sm max-md:min-h-11">
        <Checkbox checked={saved} onCheckedChange={(v) => setSaved(v === true)} />
        {t("settings.security.codes.saved")}
      </label>
      {early && !saved && (
        <p role="alert" className="text-sm text-danger">
          {t("settings.security.codes.unsaved")}
        </p>
      )}
    </Dlg>
  )
}

function PasswordAndCodes({
  now,
  password,
  passwordAt,
  onPassword,
}: {
  now: number
  password: boolean | undefined
  passwordAt: number | undefined
  onPassword: () => void
}) {
  const left = useQuery("settings-recovery", () => recoveryCodes())
  const [open, setOpen] = useState<"password" | "ask">()
  const [codes, setCodes] = useState<string[]>()
  const close = () => setOpen(undefined)
  const count = left.data?.left ?? 0
  const renew = () =>
    void attempt(async () => {
      const r = await recoveryCodesNew()
      setCodes(r.codes ?? [])
      left.reload()
    })
  return (
    <Group title={t("settings.security.recovery.title")}>
      <Row
        label={t("settings.panel.security.password.title")}
        hint={
          password === false
            ? t("settings.panel.security.password.none")
            : passwordAt
              ? t("settings.panel.security.password.changed", { when: saidWhen(passwordAt, now) })
              : undefined
        }
      >
        <Act
          disabled={password === undefined}
          aria-label={t(
            password === false ? "settings.panel.security.password.set" : "settings.panel.security.password.change",
          )}
          onClick={() => setOpen("password")}
        >
          {t(password === false ? "settings.action.set" : "settings.action.change")}
        </Act>
      </Row>
      <Row
        label={t("settings.security.codes.label")}
        hint={t("settings.security.codes.about")}
        value={left.data && t("settings.security.codes.left", { left: left.data.left, total: left.data.total })}
      >
        <Act disabled={!left.data} onClick={() => (count > 0 ? setOpen("ask") : renew())}>
          {t("settings.security.codes.show")}
        </Act>
      </Row>
      {open === "password" && password !== undefined && (
        <PasswordDialog has={password} onClose={close} onDone={onPassword} />
      )}
      <Ask
        open={open === "ask"}
        onClose={close}
        title={t("settings.security.codes.question")}
        description={t("settings.security.codes.questionHint", { count })}
        confirm={t("settings.security.codes.confirm")}
        tone="primary"
        onConfirm={renew}
      />
      {codes && <CodesDialog codes={codes} onClose={() => setCodes(undefined)} />}
    </Group>
  )
}

function SignedIn({ now, q }: { now: number; q: ReturnType<typeof useSessions> }) {
  const [asked, setAsked] = useState(false)
  return (
    <Group
      title={t("settings.security.signedIn.title")}
      action={
        (q.data?.length ?? 0) > 1 && (
          <Act variant="danger-ghost" onClick={() => setAsked(true)}>
            {t("settings.security.signedIn.signOutOthers")}
          </Act>
        )
      }
    >
      <Loaded q={q}>
        {(list) =>
          list.map((ss) => {
            const name = browserName(ss.userAgent)
            return (
              <Row
                key={ss.id}
                label={<bdi>{name}</bdi>}
                hint={t("settings.panel.security.since", { time: saidWhen(ss.created, now) })}
              >
                {ss.current ? (
                  <StatusLabel status="ok">{t("settings.security.thisBrowser.label")}</StatusLabel>
                ) : (
                  <Act
                    aria-label={t("settings.security.signedIn.signOutOf", { name })}
                    onClick={() => void attempt(() => sessionRevoke({ id: ss.id }).then(q.reload))}
                  >
                    {t("settings.security.signedIn.signOut")}
                  </Act>
                )}
              </Row>
            )
          })
        }
      </Loaded>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("settings.security.signedIn.question")}
        description={t("settings.security.signedIn.questionHint")}
        confirm={t("settings.security.signedIn.confirm")}
        tone="primary"
        onConfirm={() => void attempt(() => sessionsRevokeOthers().then(q.reload))}
      />
    </Group>
  )
}

const useSessions = () => useQuery("settings-sessions", () => sessionsList())

function Staying({ s }: { s: Settings }) {
  return (
    <Group title={t("settings.security.sessions.title")}>
      <SettingPick
        s={s}
        k="security.sessionDays"
        label={t("settings.security.stay.label")}
        options={dayOptions(s.def("security.sessionDays")?.options ?? [])}
      />
      <SettingPick
        s={s}
        k="stash.revealMinutes"
        label={t("settings.panel.security.reveal.label")}
        hint={t("settings.panel.security.reveal.description")}
        options={["5", "10", "30", "60"].map((m) => [m, t("settings.panel.minutes", { count: Number(m) })] as const)}
      />
    </Group>
  )
}

export function Account({ s, now }: BodyProps) {
  const me = useQuery("settings-session", () => sessionState())
  const sessions = useSessions()
  const tokens = useQuery("settings-tokens", () => tokensList())
  const { mcp, api } = splitTokens(tokens.data ?? [])
  return (
    <>
      <Passkeys now={now} password={me.data?.hasPassword} />
      <PasswordAndCodes
        now={now}
        password={me.data?.hasPassword}
        passwordAt={me.data?.passwordAt}
        onPassword={() => {
          me.reload()
          sessions.reload()
        }}
      />
      <SignedIn now={now} q={sessions} />
      <Staying s={s} />
      <Group title={t("settings.security.programs.title")}>
        <OpenRow
          label={t("settings.map.keys.label")}
          hint={t("settings.security.programs.hint")}
          value={tokens.data && t("settings.access.count", { count: mcp.length + api.length })}
          href={settingsPath("account/keys")}
        />
      </Group>
    </>
  )
}
