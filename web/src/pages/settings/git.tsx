import { CopyField, Field, Input, Textarea } from "@popcan/ui"
import { useEffect, useId, useMemo, useState } from "react"
import { gitAccess, gitKeysAdd, gitKeysDelete, type GitKey, type GitState } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { pollWhileShown } from "../../lib/page-visible"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { needsReauth } from "../../shell/reauth"
import type { BodyProps } from "./body"
import { cloneCommand, gitKeyProblem, gitPort, gitSettling, type GitKeyProblem } from "./git-model"
import { useHead } from "./head"
import { Act, Ask, Dlg, DlgActions, Flip, Group, NoRows, Row } from "./quiet"
import { saidWhen } from "./said"

function AddKey({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const form = useId()
  const [key, setKey] = useState("")
  const [name, setName] = useState("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<GitKeyProblem>()
  const empty = key.trim() === ""
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.git.add.title")}
      description={t("settings.git.add.description")}
      footer={<DlgActions onCancel={onClose} form={form} label={t("common.action.add")} busy={busy} disabled={empty} />}
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (busy || empty) return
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
            dir="ltr"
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
      </form>
    </Dlg>
  )
}

function Port({ s, port: now, onSaved }: { s: Settings; port: number; onSaved: () => void }) {
  const [bad, setBad] = useState(false)
  return (
    <Row
      label={t("settings.git.port.label")}
      hint={
        bad ? (
          <span role="alert" className="text-danger">
            {t("settings.git.port.invalid")}
          </span>
        ) : (
          t("settings.git.port.description")
        )
      }
    >
      <Input
        key={now}
        aria-label={t("settings.git.port.label")}
        aria-invalid={bad || undefined}
        inputMode="numeric"
        maxLength={5}
        defaultValue={String(now)}
        disabled={!s.ready}
        className="w-20 tabular-nums max-md:min-h-11"
        onBlur={(e) => {
          const port = gitPort(e.currentTarget.value)
          setBad(port === undefined)
          if (port !== undefined && port !== now) void attempt(() => s.put("git.port", String(port)).then(onSaved))
        }}
      />
    </Row>
  )
}

function Computers({ keys, now, onChanged }: { keys: readonly GitKey[]; now: number; onChanged: () => void }) {
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<GitKey>()
  return (
    <Group
      title={t("settings.git.computers")}
      action={<Act onClick={() => setAdding(true)}>{t("settings.git.add.action")}</Act>}
    >
      {keys.length === 0 && <NoRows>{t("settings.git.keysEmpty")}</NoRows>}
      {keys.map((k) => (
        <Row
          key={k.id}
          label={<bdi>{k.name}</bdi>}
          hint={
            <>
              {k.lastUsedAt > 0
                ? t("settings.git.key.lastUsed", { when: saidWhen(k.lastUsedAt, now) })
                : t("settings.git.key.never")}
              <bdi className="block font-mono">{k.fingerprint}</bdi>
            </>
          }
        >
          <Act
            variant="danger-ghost"
            aria-label={t("settings.action.removeOf", { name: k.name })}
            onClick={() => setRemoving(k)}
          >
            {t("common.action.remove")}
          </Act>
        </Row>
      ))}
      {adding && (
        <AddKey
          onClose={() => setAdding(false)}
          onDone={() => {
            setAdding(false)
            onChanged()
          }}
        />
      )}
      <Ask
        open={removing !== undefined}
        onClose={() => setRemoving(undefined)}
        title={t("settings.git.key.question", { name: removing?.name ?? "" })}
        description={t("settings.git.key.explain")}
        confirm={t("common.action.remove")}
        onConfirm={() => {
          const key = removing
          setRemoving(undefined)
          if (key) void attempt(() => gitKeysDelete({ id: key.id }).then(onChanged))
        }}
      />
    </Group>
  )
}

function Access({ s, state: st, onChanged }: { s: Settings; state: GitState; onChanged: () => void }) {
  return (
    <Group title={t("settings.git.access")}>
      <Flip
        label={t("settings.git.enable.label")}
        hint={
          st.enabled &&
          st.error && (
            <span role="alert" className="text-danger">
              {t("settings.git.failed")}
            </span>
          )
        }
        checked={st.enabled}
        disabled={!s.ready}
        onChange={(on) => void attempt(() => s.put("git.ssh", String(on)).then(onChanged))}
      />
      {st.enabled && (
        <>
          <Port s={s} port={st.port} onSaved={onChanged} />
          <Row label={t("settings.git.clone.label")} hint={t("settings.git.clone.description")}>
            <CopyField
              {...kitProps.copyField}
              label={t("settings.git.clone.label")}
              value={cloneCommand(st, window.location.hostname)}
              onCopy={copy}
            />
          </Row>
          {st.fingerprint && (
            <Row
              label={t("settings.git.fingerprint.label")}
              hint={t("settings.git.fingerprint.description")}
              value={
                <bdi dir="ltr" className="font-mono text-xs select-all">
                  {st.fingerprint}
                </bdi>
              }
            />
          )}
        </>
      )}
    </Group>
  )
}

export function GitAccess({ s, now }: BodyProps) {
  const q = useQuery("git-access", () => gitAccess())
  const { data, reload } = q
  const settling = data !== undefined && gitSettling(data)
  useEffect(() => (settling ? pollWhileShown(reload, 1500) : undefined), [settling, reload])
  useHead(useMemo(() => ({ description: t("settings.git.enable.description") }), []))
  return (
    <Loaded q={q}>
      {(st) => (
        <>
          <Access s={s} state={st} onChanged={reload} />
          {(st.enabled || st.keys.length > 0) && <Computers keys={st.keys} now={now} onChanged={reload} />}
        </>
      )}
    </Loaded>
  )
}
