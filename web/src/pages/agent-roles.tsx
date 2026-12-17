import {
  Button,
  Dialog,
  DialogContent,
  Field,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  Switch,
  Tag,
} from "@popcan/ui"
import { useState } from "react"
import {
  modelRoleClear,
  modelRoles,
  modelRoleSet,
  settingsList,
  settingsPut,
  type ModelConnection,
  type ModelRole,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { connectionsFor, emptyPick, modelNameOk, settingMap } from "./agent-model"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

const CONSENT = "models.consent"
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
  const [connection, setConnection] = useState(r.connection ?? EMPTY)
  const [model, setModel] = useState(r.model ?? "")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const options = connectionsFor(r.role, connections)
  const picked = options.find((c) => c.id === connection)
  const empty = emptyPick(r.role)
  const ok = modelNameOk(model) && (!!picked || (!!empty && connection === EMPTY))
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("agentp.role.changeTitle", { role: t(`agentp.role.${r.role}.label`) })}
        description={t(`agentp.role.${r.role}.sends`)}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!ok) return
            setBusy(true)
            setError(undefined)
            const p =
              picked || r.role === "agent"
                ? modelRoleSet({ role: r.role }, { connection, model: model.trim() })
                : modelRoleClear({ role: r.role })
            p.then(onDone).catch((err: unknown) => {
              setError(errText(err))
              setBusy(false)
            })
          }}
        >
          <Field label={t("agentp.role.connection")}>
            <Select
              value={connection}
              onValueChange={(v) => {
                setConnection(v)
                setModel("")
              }}
            >
              <SelectTrigger aria-label={t("agentp.role.connection")} />
              <SelectContent>
                {empty ? <SelectItem value={EMPTY}>{t(empty)}</SelectItem> : null}
                {options.map((c) => (
                  <SelectItem key={c.id} value={c.id}>
                    {c.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          {picked && picked.kind !== "external" ? (
            <Field
              label={t("agentp.role.model")}
              description={t("agentp.role.modelHint", { model: picked.model })}
              error={modelNameOk(model) ? undefined : t("agentp.conn.bad.model")}
            >
              <Input
                value={model}
                onChange={(e) => setModel(e.target.value)}
                maxLength={128}
                autoComplete="off"
                spellCheck={false}
              />
            </Field>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          ) : null}
          <Button type="submit" variant="primary" disabled={busy || !ok}>
            {t("common.action.save")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function RoleRow({ role: r, onEdit }: { role: ModelRole; onEdit: () => void }) {
  const label = t(`agentp.role.${r.role}.label`)
  const using = r.usedModel
    ? t("agentp.role.using", { model: r.usedModel, connection: r.connectionName ?? "" })
    : r.connectionName
  return (
    <SettingsRow
      label={label}
      description={
        <span className="grid gap-0.5">
          <span>{t(`agentp.role.${r.role}.sends`)}</span>
          {using ? (
            <bdi className="break-words">{r.from ? `${t("agentp.role.sameAsAgent")}: ${using}` : using}</bdi>
          ) : null}
          {r.address ? (
            <span className="break-words">
              {t(r.local ? "agentp.role.staysAt" : "agentp.role.goesTo", { address: r.address })}
            </span>
          ) : null}
          {r.problem ? <span className="text-warn">{t(`agentp.role.problem.${r.problem}`)}</span> : null}
        </span>
      }
    >
      <span className="flex items-center gap-2">
        {r.local ? <Tag size="sm">{t("agentp.conn.local")}</Tag> : null}
        <Button size="sm" aria-label={`${t("agentp.role.change")}: ${label}`} onClick={onEdit}>
          {t("agentp.role.change")}
        </Button>
      </span>
    </SettingsRow>
  )
}

export function ModelRoles({
  connections,
  onChanged,
}: {
  connections: readonly ModelConnection[]
  onChanged: () => void
}) {
  const known = connections.map((c) => `${c.id}:${c.model}:${c.default}`).join()
  const roles = useQuery(`model-roles:${known}`, () => modelRoles())
  const settings = useQuery("agent-settings", () => settingsList())
  const [editing, setEditing] = useState<ModelRole>()
  const [error, setError] = useState<string>()
  const consent = settingMap(settings.data).get(CONSENT)
  const reload = () => {
    roles.reload()
    settings.reload()
    onChanged()
  }
  return (
    <SettingsGroup title={t("agentp.role.title")}>
      <p className="px-3 py-2 text-sm text-muted-foreground">{t("agentp.role.intro")}</p>
      {consent ? (
        <SettingsRow label={t("agentp.role.consent")} description={t("agentp.role.consentHint")}>
          <Switch
            aria-label={t("agentp.role.consent")}
            checked={consent.value === "true"}
            onCheckedChange={(v) => {
              setError(undefined)
              settingsPut({ key: CONSENT }, { value: String(v) })
                .then(reload)
                .catch((err: unknown) => setError(errText(err)))
            }}
          />
        </SettingsRow>
      ) : null}
      {(error ?? (roles.error && !roles.data)) ? (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {error ?? errText(roles.error)}
        </p>
      ) : null}
      {(roles.data ?? []).map((r) => (
        <RoleRow key={r.role} role={r} onEdit={() => setEditing(r)} />
      ))}
      {editing ? (
        <RoleDialog
          role={editing}
          connections={connections}
          onClose={() => setEditing(undefined)}
          onDone={() => {
            setEditing(undefined)
            reload()
          }}
        />
      ) : null}
    </SettingsGroup>
  )
}
