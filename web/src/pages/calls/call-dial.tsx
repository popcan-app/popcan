import {
  Button,
  CallView,
  Dialog,
  DialogContent,
  Field,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from "@popcan/ui"
import { Phone } from "lucide-react"
import { useState } from "react"
import type { NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { usePhone } from "../../shell/phone"
import { callable, dialLine } from "./calls-model"
import { shortLabel } from "../numbers/numbers-model"

/** Calls a number that is in no list yet. */
export function DialNumber({ lines, outgoing }: { lines: readonly NumbersLine[]; outgoing: string | undefined }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Phone aria-hidden />
        {t("callsp.dial.action")}
      </Button>
      {open && <DialDialog lines={lines} outgoing={outgoing} onClose={() => setOpen(false)} />}
    </>
  )
}

function DialDialog({
  lines,
  outgoing,
  onClose,
}: {
  lines: readonly NumbersLine[]
  outgoing: string | undefined
  onClose: () => void
}) {
  const { dial } = usePhone()
  const ids = lines.map((l) => l.id)
  const [line, setLine] = useState(dialLine(ids, outgoing) ?? "")
  const [to, setTo] = useState("")
  const call = () => {
    if (!line || !callable(to)) return
    void dial(line, to)
    onClose()
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("callsp.dial.title")}>
        <div className="grid min-w-0 gap-3">
          {lines.length > 1 && (
            <Field label={t("callsp.outgoing.label")}>
              <Select value={line} onValueChange={setLine}>
                <SelectTrigger aria-label={t("callsp.outgoing.label")} />
                <SelectContent>
                  {lines.map((l) => (
                    <SelectItem key={l.id} value={l.id}>
                      {shortLabel(l)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )}
          <CallView {...kitProps.callView} status="idle" dialValue={to} onDialValueChange={setTo} onCall={call} />
        </div>
      </DialogContent>
    </Dialog>
  )
}
