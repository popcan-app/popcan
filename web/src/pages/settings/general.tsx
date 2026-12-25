import { Field, Input, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { useId, useMemo, useState } from "react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useShellStatus } from "../../shell/status"
import type { BodyProps } from "./body"
import { supportedZones, timeZones } from "./model"
import { Act, Dlg, DlgActions, Group, Row, SettingFlip, SettingPick } from "./quiet"
import { Weather } from "./weather"

const MAX_NAME = 60

function Name({
  s,
  k,
  label,
  hint,
  onSaved,
}: {
  s: Settings
  k: string
  label: string
  hint: string
  onSaved: () => void
}) {
  const form = useId()
  const [draft, setDraft] = useState<string>()
  const close = () => setDraft(undefined)
  return (
    <Row label={label} hint={hint} value={<bdi>{s.get(k)}</bdi>}>
      <Act
        disabled={!s.ready}
        aria-label={t("settings.general.changeOf", { name: label })}
        onClick={() => setDraft(s.get(k))}
      >
        {t("settings.action.change")}
      </Act>
      <Dlg
        open={draft !== undefined}
        onClose={close}
        title={label}
        footer={<DlgActions onCancel={close} form={form} label={t("common.action.save")} disabled={!draft?.trim()} />}
      >
        <form
          id={form}
          onSubmit={(e) => {
            e.preventDefault()
            const name = draft?.trim()
            if (!name) return
            close()
            if (name !== s.get(k)) void attempt(() => s.put(k, name).then(onSaved))
          }}
        >
          <Field label={label} description={hint}>
            <Input dir="auto" value={draft ?? ""} maxLength={MAX_NAME} onChange={(e) => setDraft(e.target.value)} />
          </Field>
        </form>
      </Dlg>
    </Row>
  )
}

function Two({
  s,
  k,
  label,
  options,
  onSaved,
}: {
  s: Settings
  k: string
  label: string
  options: readonly (readonly [string, string])[]
  onSaved?: () => void
}) {
  return (
    <Row label={label}>
      <SegmentedControl
        aria-label={label}
        value={s.get(k)}
        onValueChange={(v) => v && void attempt(() => s.put(k, v).then(onSaved))}
      >
        {options.map(([id, text]) => (
          <SegmentedControlItem key={id} value={id} disabled={!s.ready} className="max-md:min-h-11">
            {text}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    </Row>
  )
}

export function General({ s }: BodyProps) {
  const zones = useMemo(() => supportedZones(), [])
  const zone = s.get("server.timeZone")
  const { reload } = useShellStatus()
  return (
    <>
      <Group title={t("settings.general.names.title")}>
        <Name
          s={s}
          k="server.ownerName"
          label={t("settings.general.owner.label")}
          hint={t("settings.general.owner.description")}
          onSaved={reload}
        />
        <Name
          s={s}
          k="server.name"
          label={t("settings.general.name.label")}
          hint={t("settings.general.name.description")}
          onSaved={reload}
        />
      </Group>
      <Group title={t("settings.general.region.title")}>
        <SettingPick
          s={s}
          k="panel.language"
          label={t("settings.general.language.label")}
          hint={t("settings.panel.general.languageNote")}
          options={(s.def("panel.language")?.options ?? ["en"]).map((l) => [l, languageName(l)] as const)}
        />
        <ZonePick s={s} options={timeZones(zone, zones)} />
        <Two
          s={s}
          k="panel.weekStart"
          label={t("settings.general.weekStart.label")}
          options={[
            ["mon", t("settings.general.weekStart.monday")],
            ["sun", t("settings.general.weekStart.sunday")],
          ]}
        />
        <Two
          s={s}
          k="panel.timeFormat"
          label={t("settings.general.timeFormat.label")}
          onSaved={reload}
          options={[
            ["24", t("settings.general.timeFormat.hours24")],
            ["12", t("settings.general.timeFormat.hours12")],
          ]}
        />
        <Weather s={s} />
      </Group>
      <Group title={t("settings.general.behaviour.title")}>
        <SettingPick
          s={s}
          k="panel.openOn"
          label={t("settings.general.openOn.label")}
          saved={reload}
          options={[
            ["overview", t("settings.general.openOn.overview")],
            ["phone", t("settings.general.openOn.phone")],
            ["inbox", t("settings.general.openOn.inbox")],
            ["last", t("settings.general.openOn.lastPage")],
          ]}
        />
        <SettingFlip
          s={s}
          k="panel.shortcuts"
          label={t("settings.general.shortcuts.label")}
          hint={t("settings.general.shortcuts.description")}
          saved={reload}
        />
      </Group>
    </>
  )
}

const OWN_ZONE = "server"

/** The server's own zone is an empty setting, which a list of choices cannot hold. */
function ZonePick({ s, options }: { s: Settings; options: readonly string[] }) {
  const bound: Settings = {
    ...s,
    get: (k) => s.get(k) || OWN_ZONE,
    put: (k, v) => s.put(k, v === OWN_ZONE ? "" : v),
  }
  return (
    <SettingPick
      s={bound}
      k="server.timeZone"
      label={t("settings.general.timeZone.label")}
      hint={t("settings.general.timeZone.description")}
      options={[
        [OWN_ZONE, t("settings.panel.general.serverZone")] as const,
        ...options.map((z) => [z, z.replaceAll("_", " ")] as const),
      ]}
    />
  )
}

export function languageName(code: string): string {
  try {
    return new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code
  } catch {
    return code
  }
}
