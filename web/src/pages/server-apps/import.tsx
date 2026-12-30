import { Field, Input } from "@popcan/ui"
import { useRef, useState } from "react"
import { serverAppsList } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { sendPackage } from "../../api/server-files"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { navigate } from "../../lib/router"
import { Act, Dlg, DlgActions } from "../settings/quiet"
import { tried } from "./bits"
import { nameFits } from "./model"
import { serverAppPath } from "./paths"

const FORM = "server-app-import"

/** The name of the app in the name of its package, also when the browser put a number behind it. */
export const appIn = (file: string): string => {
  const name = file
    .replace(/\.zip$/i, "")
    .replace(/ ?\(\d+\)$/, "")
    .toLowerCase()
  return nameFits(name) ? name : ""
}

function ImportDialog({ packed, onClose }: { packed: File; onClose: () => void }) {
  const [name, setName] = useState(() => appIn(packed.name))
  const [fault, setFault] = useState<"bad" | "file" | "taken">()
  const [busy, setBusy] = useState(false)
  const bring = async () => {
    setBusy(true)
    await tried(async () => {
      if ((await serverAppsList()).some((a) => a.id === name)) {
        setFault("taken")
        return
      }
      try {
        await sendPackage(name, packed)
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 422) throw e
        setFault("file")
        return
      }
      navigate(serverAppPath(name, "file"))
    })
    setBusy(false)
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.import.title", { name: packed.name })}
      description={t("serverapps.import.text")}
      footer={<DlgActions onCancel={onClose} form={FORM} label={t("serverapps.import.do")} busy={busy} />}
    >
      <form
        id={FORM}
        className="grid min-w-0 gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (busy) return
          if (nameFits(name)) void bring()
          else setFault("bad")
        }}
      >
        <Field
          label={t("serverapps.name.label")}
          description={t("serverapps.name.hint")}
          error={fault && fault !== "file" ? t(`serverapps.name.${fault}`) : undefined}
        >
          <Input
            dir="ltr"
            autoCapitalize="off"
            autoComplete="off"
            spellCheck={false}
            value={name}
            onChange={(e) => {
              setName(e.target.value)
              setFault(undefined)
            }}
          />
        </Field>
        <ErrorLine text={fault === "file" ? t("serverapps.import.bad") : undefined} />
      </form>
    </Dlg>
  )
}

/** Takes the package that the history of an app gives as a download, and makes a new app of it that does not run yet. */
export function Import() {
  const input = useRef<HTMLInputElement>(null)
  const [packed, setPacked] = useState<File>()
  return (
    <>
      <Act onClick={() => input.current?.click()}>{t("serverapps.import.do")}</Act>
      <input
        ref={input}
        type="file"
        accept=".zip,application/zip"
        hidden
        aria-label={t("serverapps.import.do")}
        onChange={(e) => {
          setPacked(e.target.files?.[0])
          e.target.value = ""
        }}
      />
      {packed && <ImportDialog packed={packed} onClose={() => setPacked(undefined)} />}
    </>
  )
}
