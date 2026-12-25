import {
  Button,
  Dialog,
  DialogContent,
  InlineConfirm,
  PasskeyList,
  PasswordForm,
  SettingsGroup,
  SettingsRow,
  Tag,
} from "@popcan/ui"
import { Copy, Globe } from "lucide-react"
import { useState } from "react"
import {
  passkeyAddBegin,
  passkeyAddFinish,
  passkeyDelete,
  passkeysList,
  passwordChange,
  recoveryCodes,
  recoveryCodesNew,
  sessionRevoke,
  sessionsList,
  sessionsRevokeOthers,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { when } from "../../lib/format"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { createPasskey, passkeysAvailable, unlessDismissed } from "../../lib/webauthn"
import { Choice } from "./parts"
import type { BodyProps } from "./body"
import { PartLinks } from "./links"

function days(s: Settings, key: string) {
  return (s.def(key)?.options ?? []).map((d) => [d, t("settings.option.days", { count: Number(d) })] as const)
}

function Recovery() {
  const state = useQuery("settings-recovery", () => recoveryCodes())
  const [codes, setCodes] = useState<string[] | null>(null)
  const [copied, setCopied] = useState(false)
  const renew = () =>
    attempt(async () => {
      const r = await recoveryCodesNew()
      setCopied(false)
      setCodes(r.codes ?? [])
      state.reload()
    })
  return (
    <SettingsGroup title={t("settings.security.recovery.title")}>
      <SettingsRow
        label={t("settings.security.codes.label")}
        description={
          state.data
            ? t("settings.security.codes.description", { left: state.data.left, total: state.data.total })
            : undefined
        }
      >
        <Button size="sm" onClick={() => void renew()}>
          {t("settings.security.codes.show")}
        </Button>
      </SettingsRow>
      <Dialog open={codes !== null} onOpenChange={(o) => !o && setCodes(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("settings.security.codes.label")}>
          <p className="text-sm text-muted-foreground">{t("settings.panel.security.codes.once")}</p>
          <ol className="grid grid-cols-2 gap-1.5 font-mono text-sm tabular-nums">
            {(codes ?? []).map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ol>
          <div className="flex justify-end gap-2">
            <Button onClick={() => copy((codes ?? []).join("\n"), () => setCopied(true))}>
              <Copy aria-hidden />
              {copied ? t("settings.panel.copied") : t("common.action.copy")}
            </Button>
            <Button variant="primary" onClick={() => setCodes(null)}>
              {t("common.action.done")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </SettingsGroup>
  )
}

export function Account({ s, now }: BodyProps) {
  const passkeys = useQuery("settings-passkeys", () => passkeysList())
  const sessions = useQuery("settings-sessions", () => sessionsList())
  const [adding, setAdding] = useState(false)
  const [pwError, setPwError] = useState<string>()
  const [pwDone, setPwDone] = useState(false)
  const [pwPending, setPwPending] = useState(false)
  const add = async () => {
    setAdding(true)
    await attempt(() =>
      unlessDismissed(async () => {
        const begin = await passkeyAddBegin({ name: t("settings.panel.security.passkeyName") })
        const response = await createPasskey(begin.options)
        await passkeyAddFinish({ ceremony: begin.ceremony, response })
        passkeys.reload()
      }),
    )
    setAdding(false)
  }
  return (
    <>
      <SettingsGroup title={t("settings.security.passkeys.title")}>
        <PasskeyList
          {...kitProps.passkeyList}
          passkeys={(passkeys.data ?? []).map((p) => ({
            id: p.id,
            name: p.name,
            createdAt: p.created * 1000,
            lastUsedAt: p.lastUsed ? p.lastUsed * 1000 : null,
          }))}
          now={now}
          loading={passkeys.loading && !passkeys.data}
          error={passkeys.error ? t("app.error") : undefined}
          onRetry={passkeys.reload}
          onAdd={passkeysAvailable() ? () => void add() : undefined}
          adding={adding}
          onRemove={(id) => void attempt(() => passkeyDelete({ id }).then(passkeys.reload))}
          text={{
            ...kitProps.passkeyList.text,
            remove: t("settings.revoke.label"),
            removeQuestion: (name) => t("settings.revoke.question", { name }),
          }}
          className="rounded-none border-0"
        />
      </SettingsGroup>
      <SettingsGroup title={t("settings.panel.security.password.title")}>
        <PasswordForm
          {...kitProps.passwordForm}
          className="p-3"
          minLength={10}
          maxLength={1024}
          pending={pwPending}
          errors={pwError ? { current: pwError } : undefined}
          success={pwDone ? t("settings.panel.security.password.done") : undefined}
          onSubmit={(v) => {
            setPwPending(true)
            setPwError(undefined)
            setPwDone(false)
            passwordChange(v)
              .then(() => {
                setPwDone(true)
                sessions.reload()
              })
              .catch((e: unknown) =>
                setPwError(
                  e instanceof ApiError && e.status < 500
                    ? t("settings.panel.security.password.wrong")
                    : t("app.error"),
                ),
              )
              .finally(() => setPwPending(false))
          }}
        />
      </SettingsGroup>
      <Recovery />
      <SettingsGroup
        title={t("settings.security.signedIn.title")}
        action={
          (sessions.data?.length ?? 0) > 1 ? (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => void attempt(() => sessionsRevokeOthers().then(sessions.reload))}
            >
              {t("settings.security.signedIn.signOutOthers")}
            </Button>
          ) : undefined
        }
      >
        {(sessions.data ?? []).map((ss) => (
          <SettingsRow
            key={ss.id}
            icon={<Globe />}
            label={<bdi className="truncate">{ss.userAgent || t("settings.panel.security.unknownBrowser")}</bdi>}
            description={
              ss.current ? (
                <span className="inline-flex min-w-0 flex-wrap items-center gap-1">
                  <Tag size="sm" tone="ok">
                    {t("settings.security.thisBrowser.current")}
                  </Tag>
                  {t("settings.panel.security.since", { time: when(ss.created, now) })}
                </span>
              ) : (
                t("settings.panel.security.since", { time: when(ss.created, now) })
              )
            }
          >
            {ss.current ? null : (
              <InlineConfirm
                {...kitProps.inlineConfirm}
                label={t("settings.revoke.label")}
                question={t("settings.revoke.question", { name: ss.userAgent || ss.id })}
                confirmLabel={t("settings.revoke.label")}
                onConfirm={() => void attempt(() => sessionRevoke({ id: ss.id }).then(sessions.reload))}
              />
            )}
          </SettingsRow>
        ))}
      </SettingsGroup>
      <SettingsGroup title={t("settings.security.sessions.title")}>
        <SettingsRow label={t("settings.security.stay.label")}>
          <Choice
            s={s}
            k="security.sessionDays"
            label={t("settings.security.stay.label")}
            options={days(s, "security.sessionDays")}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.security.reveal.label")}
          description={t("settings.panel.security.reveal.description")}
        >
          <Choice
            s={s}
            k="stash.revealMinutes"
            label={t("settings.panel.security.reveal.label")}
            options={["5", "10", "30", "60"].map(
              (m) => [m, t("settings.panel.minutes", { count: Number(m) })] as const,
            )}
          />
        </SettingsRow>
      </SettingsGroup>
      <PartLinks parts={["account/keys"]} />
    </>
  )
}
