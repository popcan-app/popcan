import { Input } from "@popcan/ui"
import { useId, useState } from "react"
import { t } from "../../i18n"
import { parseShortcut, SHORTCUT_ACTIONS } from "../../lib/a11y-keys"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useShellStatus } from "../../shell/status"
import type { BodyProps } from "./body"
import { Group, Quiet, Row, SettingFlip, SettingPick } from "./quiet"

const RELEASE_KEYS = ["ctrlBracket", "ctrlBackquote", "ctrlPeriod"] as const

export function ShortcutRow({ s, k, label }: { s: Settings; k: string; label: string }) {
  const value = s.get(k)
  const [bad, setBad] = useState(false)
  const errorId = useId()
  return (
    <Row
      label={label}
      hint={
        bad && (
          <span id={errorId} role="alert" className="text-danger">
            {t("settings.accessibility.keys.invalid")}
          </span>
        )
      }
    >
      <Input
        aria-label={label}
        aria-invalid={bad || undefined}
        aria-describedby={bad ? errorId : undefined}
        key={value}
        defaultValue={value}
        placeholder={t("settings.option.off")}
        disabled={!s.ready}
        dir="ltr"
        spellCheck={false}
        autoComplete="off"
        className="w-36 max-w-full font-mono max-md:min-h-11 max-md:w-32"
        onBlur={(e) => {
          const next = e.currentTarget.value.trim()
          const ok = next === "" || parseShortcut(next) !== undefined
          setBad(!ok)
          if (ok && next !== value) void attempt(() => s.put(k, next))
        }}
      />
    </Row>
  )
}

export function KeyboardPage({ s }: BodyProps) {
  const { reload } = useShellStatus()
  return (
    <>
      <Group title={t("settings.accessibility.keyboard.title")}>
        <SettingPick
          s={s}
          k="a11y.releaseKey"
          label={t("settings.accessibility.releaseKey.label")}
          hint={t("settings.accessibility.releaseKey.description")}
          saved={reload}
          options={RELEASE_KEYS.map((k) => [k, t(`a11y.key.${k}`)] as const)}
        />
        <SettingFlip
          s={s}
          k="a11y.forwardTab"
          label={t("settings.accessibility.forwardTab.label")}
          hint={t("settings.accessibility.forwardTab.description")}
          saved={reload}
        />
      </Group>
      <Group title={t("settings.accessibility.keys.title")} description={t("settings.accessibility.keys.description")}>
        {SHORTCUT_ACTIONS.map((a) => (
          <ShortcutRow key={a} s={s} k={`a11y.keys.${a}`} label={t(`a11y.shortcut.${a}`)} />
        ))}
      </Group>
      {s.get("panel.shortcuts") === "true" && <Quiet>{t("settings.accessibility.keys.all")}</Quiet>}
    </>
  )
}
