import { Input, SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Keyboard } from "lucide-react"
import { useId, useState } from "react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { parseShortcut, SHORTCUT_ACTIONS } from "../../lib/a11y-keys"
import type { Settings } from "../../lib/settings"
import { useShellStatus } from "../../shell/status"
import { Choice, Toggle } from "./parts"
import type { BodyProps } from "./body"

const RELEASE_KEYS = ["ctrlBracket", "ctrlBackquote", "ctrlPeriod"] as const

export function ShortcutField({ s, k, label }: { s: Settings; k: string; label: string }) {
  const value = s.get(k)
  const [bad, setBad] = useState(false)
  const errorId = useId()
  return (
    <div className="grid min-w-0 justify-items-end gap-1">
      <Input
        aria-label={label}
        aria-invalid={bad || undefined}
        aria-describedby={bad ? errorId : undefined}
        key={value}
        defaultValue={value}
        disabled={!s.ready}
        dir="ltr"
        spellCheck={false}
        autoComplete="off"
        className="w-40 max-w-full font-mono"
        onBlur={(e) => {
          const next = e.currentTarget.value.trim()
          const ok = next === "" || parseShortcut(next) !== undefined
          setBad(!ok)
          if (ok && next !== value) void attempt(() => s.put(k, next))
        }}
      />
      {bad ? (
        <p id={errorId} className="text-xs text-destructive">
          {t("settings.accessibility.keys.invalid")}
        </p>
      ) : null}
    </div>
  )
}

export function KeyboardPage({ s }: BodyProps) {
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void attempt(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <SettingsGroup title={t("settings.accessibility.keyboard.title")}>
        <SettingsRow
          label={t("settings.accessibility.releaseKey.label")}
          description={t("settings.accessibility.releaseKey.description")}
        >
          <Choice
            s={s}
            k="a11y.releaseKey"
            label={t("settings.accessibility.releaseKey.label")}
            onChange={panel("a11y.releaseKey")}
            options={RELEASE_KEYS.map((k) => [k, t(`a11y.key.${k}`)] as const)}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.forwardTab.label")}
          description={t("settings.accessibility.forwardTab.description")}
        >
          <Toggle
            s={s}
            k="a11y.forwardTab"
            label={t("settings.accessibility.forwardTab.label")}
            onChange={panel("a11y.forwardTab")}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.keys.title")}>
        <SettingsNote icon={<Keyboard />}>{t("settings.accessibility.keys.description")}</SettingsNote>
        {SHORTCUT_ACTIONS.map((a) => (
          <SettingsRow key={a} label={t(`a11y.shortcut.${a}`)}>
            <ShortcutField s={s} k={`a11y.keys.${a}`} label={t(`a11y.shortcut.${a}`)} />
          </SettingsRow>
        ))}
      </SettingsGroup>
    </>
  )
}
