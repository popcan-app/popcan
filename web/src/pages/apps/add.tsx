import {
  Button,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Field,
  Input,
} from "@popcan/ui"
import { Globe, Link, Package, Plus, Upload } from "lucide-react"
import { useState } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { FILE_PATH, listPath } from "../apps-model"
import { PACKS_PATH } from "../packs/paths"
import { isLink } from "../store-model"
import { AddSource } from "./updates"

const MAX_LINK = 200

function LinkForm({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState("")
  const [bad, setBad] = useState(false)
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        const link = text.trim()
        setBad(!isLink(link))
        if (!isLink(link)) return
        onClose()
        navigate(listPath("all", "", link))
      }}
    >
      <Field
        label={t("apps.add.linkField")}
        description={t("apps.add.linkHint")}
        error={bad ? t("apps.add.badLink") : undefined}
      >
        <Input
          type="url"
          inputMode="url"
          dir="ltr"
          spellCheck={false}
          value={text}
          maxLength={MAX_LINK}
          onChange={(e) => {
            setText(e.currentTarget.value)
            setBad(false)
          }}
        />
      </Field>
      <div>
        <Button type="submit" variant="primary">
          {t("apps.add.linkOpen")}
        </Button>
      </div>
    </form>
  )
}

export function AddMenu({ onSourceAdded }: { onSourceAdded: () => void }) {
  const [asking, setAsking] = useState<"link" | "source">()
  const close = () => setAsking(undefined)
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost">
            <Plus aria-hidden />
            {t("apps.add.title")}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => navigate(FILE_PATH)}>
            <Upload aria-hidden />
            {t("apps.add.file")}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setAsking("link")}>
            <Link aria-hidden />
            {t("apps.add.link")}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setAsking("source")}>
            <Globe aria-hidden />
            {t("apps.updates.source.new")}
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => navigate(PACKS_PATH)}>
            <Package aria-hidden />
            {t("packs.title")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={asking !== undefined} onOpenChange={(open) => (open ? undefined : close())}>
        {asking ? (
          <DialogContent
            {...kitProps.dialogContent}
            title={t(asking === "link" ? "apps.add.link" : "apps.updates.source.new")}
            description={asking === "source" ? t("apps.updates.sourcesText") : undefined}
          >
            {asking === "link" ? <LinkForm onClose={close} /> : <AddSource onAdded={onSourceAdded} onClose={close} />}
          </DialogContent>
        ) : null}
      </Dialog>
    </>
  )
}
