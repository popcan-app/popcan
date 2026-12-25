import {
  Button,
  CopyField,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  SettingsAction,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  Switch,
  Textarea,
} from "@popcan/ui"
import { Plus, TriangleAlert } from "lucide-react"
import { useEffect, useState } from "react"
import { gitAccess, gitKeysAdd, gitKeysDelete, type GitState } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { when } from "../../lib/format"
import { pollWhileShown } from "../../lib/page-visible"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import { cloneCommand, gitKeyProblem, gitPort, gitSettling, type GitKeyProblem } from "./git-model"
import { Mono } from "./parts"

function AddKey({ onDone }: { onDone: () => void }) {
  const [key, setKey] = useState("")
  const [name, setName] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<GitKeyProblem>()
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (busy || key.trim() === "") return
        setBusy(true)
        setProblem(undefined)
        void attempt(async () => {
          try {
            await gitKeysAdd({ key: key.trim(), name: name.trim() || undefined })
            onDone()
          } catch (err) {
            if (needsReauth(err)) throw err
            setProblem(gitKeyProblem(err))
          }
        }).finally(() => setBusy(false))
      }}
    >
      <Field
        label={t("settings.git.add.keyLabel")}
        error={problem && (problem === "failed" ? t("app.error") : t(`settings.git.add.error.${problem}`))}
      >
        <Textarea
          className="font-mono text-xs"
          rows={4}
          value={key}
          maxLength={16384}
          autoComplete="off"
          spellCheck={false}
          placeholder="ssh-ed25519 AAAA..."
          onChange={(e) => setKey(e.target.value)}
        />
      </Field>
      <Field label={t("settings.git.add.nameLabel")} description={t("settings.git.add.nameHint")}>
        <Input value={name} maxLength={60} autoComplete="off" onChange={(e) => setName(e.target.value)} />
      </Field>
      <Button
        type="submit"
        variant="primary"
        className="justify-self-end"
        loading={busy}
        disabled={busy || key.trim() === ""}
      >
        {t("common.action.add")}
      </Button>
    </form>
  )
}

function Port({ s, state, onSaved }: { s: Settings; state: GitState; onSaved: () => void }) {
  const [bad, setBad] = useState(false)
  return (
    <SettingsRow
      label={t("settings.git.port.label")}
      description={bad ? t("settings.git.port.invalid") : t("settings.git.port.description")}
    >
      <Input
        key={state.port}
        aria-label={t("settings.git.port.label")}
        aria-invalid={bad}
        inputMode="numeric"
        defaultValue={String(state.port)}
        disabled={!s.ready}
        className="w-24"
        onBlur={(e) => {
          const port = gitPort(e.currentTarget.value)
          setBad(port === undefined)
          if (port !== undefined && port !== state.port)
            void attempt(() => s.put("git.port", String(port)).then(onSaved))
        }}
      />
    </SettingsRow>
  )
}

export function GitAccess({ s, now }: { s: Settings; now: number }) {
  const q = useQuery("git-access", () => gitAccess())
  const [adding, setAdding] = useState(false)
  const st = q.data
  const { reload } = q
  const settling = st !== undefined && gitSettling(st)
  useEffect(() => (settling ? pollWhileShown(reload, 1500) : undefined), [settling, reload])
  if (!st) return null
  const clone = cloneCommand(st, window.location.hostname)
  return (
    <>
      <SettingsGroup title={t("settings.git.title")}>
        <SettingsRow label={t("settings.git.enable.label")} description={t("settings.git.enable.description")}>
          <Switch
            aria-label={t("settings.git.enable.label")}
            checked={st.enabled}
            disabled={!s.ready}
            onCheckedChange={(on) => void attempt(() => s.put("git.ssh", on ? "true" : "false").then(reload))}
          />
        </SettingsRow>
        {st.enabled && (
          <>
            <Port s={s} state={st} onSaved={reload} />
            <SettingsRow label={t("settings.git.clone.label")} description={t("settings.git.clone.description")}>
              <CopyField {...kitProps.copyField} label={t("settings.git.clone.label")} value={clone} onCopy={copy} />
            </SettingsRow>
            {st.fingerprint && (
              <SettingsRow
                label={t("settings.git.fingerprint.label")}
                description={t("settings.git.fingerprint.description")}
              >
                <Mono>{st.fingerprint}</Mono>
              </SettingsRow>
            )}
          </>
        )}
        {(st.enabled || st.keys.length > 0) && (
          <>
            {st.keys.map((k) => (
              <SettingsRow
                key={k.id}
                label={<bdi>{k.name}</bdi>}
                description={
                  <>
                    <Mono>{k.fingerprint}</Mono>
                    <br />
                    {k.lastUsedAt > 0
                      ? t("settings.git.key.lastUsed", { when: when(k.lastUsedAt, now) })
                      : t("settings.git.key.never")}
                  </>
                }
              >
                <InlineConfirm
                  {...kitProps.inlineConfirm}
                  label={t("common.action.remove")}
                  question={t("settings.git.key.question", { name: k.name })}
                  confirmLabel={t("common.action.remove")}
                  onConfirm={() => void attempt(() => gitKeysDelete({ id: k.id }).then(reload))}
                />
              </SettingsRow>
            ))}
            <SettingsAction hint={st.keys.length === 0 ? t("settings.git.keysEmpty") : undefined}>
              <Button size="sm" onClick={() => setAdding(true)}>
                <Plus aria-hidden />
                {t("settings.git.add.action")}
              </Button>
            </SettingsAction>
          </>
        )}
      </SettingsGroup>
      {st.enabled && st.error && <SettingsNote icon={<TriangleAlert />}>{t("settings.git.failed")}</SettingsNote>}
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent
          {...kitProps.dialogContent}
          showClose
          title={t("settings.git.add.title")}
          description={t("settings.git.add.description")}
        >
          <AddKey
            onDone={() => {
              setAdding(false)
              reload()
            }}
          />
        </DialogContent>
      </Dialog>
    </>
  )
}
