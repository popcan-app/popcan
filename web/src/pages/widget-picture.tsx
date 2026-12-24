import { Button, CopyField, Dialog, DialogContent, InlineConfirm, SettingsRow, SettingsSelect } from "@popcan/ui"
import { useState } from "react"
import { widgetsKey, widgetsKeyCreate, widgetsKeyRevoke, type HomeWidget, type WidgetKeyOut } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { shortDate, when } from "../lib/format"
import { useQuery } from "../lib/use-query"
import { sizeLabels } from "../lib/widget-labels"
import {
  firstLook,
  PICTURE_SCALES,
  PICTURE_SIZES,
  pictureAddress,
  storedId,
  type PictureLook,
  type PicturePhone,
  type PictureSize,
  type PictureTheme,
} from "./widget-picture-model"

const phones: readonly { value: PicturePhone; label: string }[] = [
  { value: "android", label: "Android" },
  { value: "ios", label: "iPhone" },
]

export function stateOf(k: WidgetKeyOut, nowMs: number): string {
  if (!k.exists) return t("home.picture.none")
  const until = k.lapses ? shortDate(k.lapses) : undefined
  if (k.lastUsed) {
    const time = when(k.lastUsed, nowMs)
    return until ? t("home.picture.used", { time, until }) : t("home.picture.usedLasting", { time })
  }
  return until ? t("home.picture.idle", { time: until }) : t("home.picture.lasting")
}

export function WidgetPicture({ w, now }: { w: HomeWidget; now: number }) {
  const id = storedId(w)
  const state = useQuery(`widget-key-${id}`, () => widgetsKey({ id }))
  const [look, setLook] = useState<PictureLook>(() => firstLook(w))
  const [key, setKey] = useState<string>()
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const pick = (change: Partial<PictureLook>) => {
    setLook({ ...look, ...change })
    setCopied(false)
  }
  const act = async (f: () => Promise<string | undefined>) => {
    setBusy(true)
    setFailed(false)
    try {
      setKey(await f())
      setCopied(false)
    } catch {
      setFailed(true)
    }
    setBusy(false)
    state.reload()
  }
  const exists = state.data?.exists ?? false
  return (
    <div className="grid min-w-0 gap-3">
      <p className="text-sm text-muted-foreground">{t("home.picture.hint")}</p>
      <div className="grid min-w-0">
        <SettingsRow label={t("home.picture.phone")} className="px-0">
          <SettingsSelect
            label={t("home.picture.phone")}
            value={look.phone}
            options={phones}
            onValueChange={(v) => pick({ phone: v as PicturePhone })}
          />
        </SettingsRow>
        <SettingsRow label={t("home.picture.size")} className="px-0">
          <SettingsSelect
            label={t("home.picture.size")}
            value={look.size}
            options={PICTURE_SIZES.map((value) => ({ value, label: sizeLabels[value] }))}
            onValueChange={(v) => pick({ size: v as PictureSize })}
          />
        </SettingsRow>
        <SettingsRow label={t("home.picture.themeLabel")} className="px-0">
          <SettingsSelect
            label={t("home.picture.themeLabel")}
            value={look.theme}
            options={[
              { value: "light", label: t("home.picture.theme.light") },
              { value: "dark", label: t("home.picture.theme.dark") },
            ]}
            onValueChange={(v) => pick({ theme: v as PictureTheme })}
          />
        </SettingsRow>
        <SettingsRow label={t("home.picture.scale")} className="px-0">
          <SettingsSelect
            label={t("home.picture.scale")}
            value={String(look.scale)}
            options={PICTURE_SCALES.map((n) => ({ value: String(n), label: String(n) }))}
            onValueChange={(v) => pick({ scale: Number(v) })}
          />
        </SettingsRow>
      </div>
      {key ? (
        <>
          <CopyField
            {...kitProps.copyField}
            label={t("home.picture.address")}
            value={pictureAddress(location.origin, id, look, key)}
            mono
            copied={copied}
            onCopy={(v) => void navigator.clipboard.writeText(v).then(() => setCopied(true))}
          />
          <p className="text-xs text-muted-foreground">{t("home.picture.once")}</p>
        </>
      ) : (
        state.data && <p className="text-sm">{stateOf(state.data, now)}</p>
      )}
      {(failed || state.error) && (
        <p role="alert" className="text-sm text-danger">
          {t("home.picture.failed")}
        </p>
      )}
      {exists && !key && <p className="text-xs text-muted-foreground">{t("home.picture.replaceNote")}</p>}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {exists && (
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("home.picture.stop")}
            question={t("home.picture.stopQuestion")}
            confirmLabel={t("home.picture.stop")}
            onConfirm={() => void act(() => widgetsKeyRevoke({ id }).then(() => undefined))}
          />
        )}
        {!key && (
          <Button
            variant={exists ? "flat" : "primary"}
            loading={busy}
            disabled={busy || !state.data}
            onClick={() => void act(async () => (await widgetsKeyCreate({ id })).key)}
          >
            {exists ? t("home.picture.replace") : t("home.picture.make")}
          </Button>
        )}
      </div>
    </div>
  )
}

export function WidgetPictureDialog({
  w,
  onClose,
  ...rest
}: {
  w: HomeWidget | undefined
  now: number
  onClose: () => void
}) {
  return (
    <Dialog open={w !== undefined} onOpenChange={(o) => !o && onClose()}>
      {w && (
        <DialogContent {...kitProps.dialogContent} title={t("home.picture.title", { title: w.title })}>
          <WidgetPicture key={w.id} w={w} {...rest} />
        </DialogContent>
      )}
    </Dialog>
  )
}
