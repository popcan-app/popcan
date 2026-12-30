import { Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { modelRoleClear, modelRoles, modelRoleSet, type ModelConnection, type ModelRole } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { connectionsFor, emptyPick, modelNameOk } from "../agent-model"
import { AdvicePicks } from "../usage-advice"
import { Act, ChooseField, Dlg, DlgActions, Group, Row } from "./quiet"

const EMPTY = "none"

function RoleDialog({
  role: r,
  connections,
  onClose,
  onDone,
}: {
  role: ModelRole
  connections: readonly ModelConnection[]
  onClose: () => void
  onDone: () => void
}) {
  const form = useId()
  const [connection, setConnection] = useState(r.connection ?? EMPTY)
  const [model, setModel] = useState(r.model ?? "")
  const { busy, error, act } = useAct(onDone)
  const options = connectionsFor(r.role, connections)
  const picked = options.find((c) => c.id === connection)
  const empty = emptyPick(r.role)
  const ok = modelNameOk(model) && (picked !== undefined || (empty !== undefined && connection === EMPTY))
  return (
    <Dlg
      onClose={onClose}
      title={t(`agentp.role.${r.role}.label`)}
      description={t(`agentp.role.${r.role}.sends`)}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("common.action.save")}
          busy={busy !== undefined}
          disabled={!ok}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ok) return
          act("save", () =>
            (picked || r.role === "agent"
              ? modelRoleSet({ role: r.role }, { connection, model: model.trim() })
              : modelRoleClear({ role: r.role })
            ).then(onClose),
          )
        }}
      >
        <Field label={t("agentp.role.connection")}>
          <ChooseField
            label={t("agentp.role.connection")}
            value={connection}
            onValueChange={(v) => {
              setConnection(v)
              setModel("")
            }}
            options={[
              ...(empty ? [{ value: EMPTY, label: t(empty) }] : []),
              ...options.map((c) => ({ value: c.id, label: c.name })),
            ]}
          />
        </Field>
        {picked && picked.kind !== "external" && (
          <Field
            label={t("agentp.role.model")}
            description={t("agentp.role.modelHint", { model: picked.model })}
            error={modelNameOk(model) ? undefined : t("agentp.conn.bad.model")}
          >
            <Input
              dir="ltr"
              value={model}
              onChange={(e) => setModel(e.target.value)}
              maxLength={128}
              autoComplete="off"
              spellCheck={false}
            />
          </Field>
        )}
        <AdvicePicks
          provider={picked?.provider}
          role={r.role}
          model={model || (picked?.model ?? "")}
          onPick={setModel}
        />
      </form>
      <ErrorLine text={error} />
    </Dlg>
  )
}

function RoleRow({ role: r, onEdit }: { role: ModelRole; onEdit: () => void }) {
  const label = t(`agentp.role.${r.role}.label`)
  const using = r.usedModel || r.connectionName
  return (
    <Row
      label={label}
      hint={
        <>
          {t(`agentp.role.${r.role}.sends`)}
          {r.address && (
            <span className="block">
              {t(r.local ? "agentp.role.staysAt" : "agentp.role.goesTo", { address: r.address })}
            </span>
          )}
          {r.problem && <span className="block text-warn">{t(`agentp.role.problem.${r.problem}`)}</span>}
        </>
      }
      value={
        using ? (
          r.from ? (
            t("agentp.role.sameAs", { model: using })
          ) : (
            <bdi>{using}</bdi>
          )
        ) : (
          t(r.builtin ? "speech.own" : "agentp.role.none")
        )
      }
    >
      <Act aria-label={t("settings.general.changeOf", { name: label })} onClick={onEdit}>
        {t("settings.action.change")}
      </Act>
    </Row>
  )
}

/** Which model does each kind of work, and where what it gets goes. `changes` is another text after each change elsewhere. */
export function ModelRoles({
  connections,
  changes,
  onChanged,
}: {
  connections: readonly ModelConnection[]
  changes: string
  onChanged: () => void
}) {
  const known = connections.map((c) => `${c.id}:${c.model}:${c.default}`).join()
  const roles = useQuery(`model-roles:${known}:${changes}`, () => modelRoles())
  const [editing, setEditing] = useState<ModelRole>()
  return (
    <Group title={t("agentp.role.title")} description={t("agentp.role.intro")}>
      <Loaded q={roles}>
        {(list) => list.map((r) => <RoleRow key={r.role} role={r} onEdit={() => setEditing(r)} />)}
      </Loaded>
      {editing && (
        <RoleDialog
          role={editing}
          connections={connections}
          onClose={() => setEditing(undefined)}
          onDone={() => {
            roles.reload()
            onChanged()
          }}
        />
      )}
    </Group>
  )
}
