import { Button, IconButton, Input } from "@popcan/ui"
import { Eye, EyeOff, Plus } from "lucide-react"
import { useState, type ReactNode } from "react"
import { t } from "../../i18n"

export function Secret({
  label,
  value,
  saved,
  onChange,
  end,
  maxLength = 16_384,
  numeric,
  ...field
}: {
  label: string
  value: string
  saved?: boolean
  onChange: (value: string) => void
  end?: ReactNode
  maxLength?: number
  numeric?: boolean
}) {
  const [shown, setShown] = useState(false)
  return (
    <Input
      {...field}
      type={shown ? "text" : "password"}
      autoComplete="new-password"
      inputMode={numeric ? "numeric" : undefined}
      maxLength={maxLength}
      value={value}
      placeholder={saved ? t("stash.form.savedHidden") : undefined}
      onChange={(event) => onChange(event.target.value)}
      end={
        <>
          {end}
          {(value !== "" || !saved) && (
            <IconButton
              size="sm"
              label={t(shown ? "stash.hide.field" : "stash.show.field", { label })}
              onClick={() => setShown(!shown)}
            >
              {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
            </IconButton>
          )}
        </>
      }
    />
  )
}

export function AddButton({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <Button variant="ghost" onClick={onClick}>
      <Plus aria-hidden />
      {children}
    </Button>
  )
}

export const addRow = "-ms-2.75 -mt-1 flex min-w-0 flex-wrap gap-1"
