import { Check, Copy } from "lucide-react"
import { cn } from "../../lib/utils"
import { IconButton, type IconButtonProps } from "../button"

export interface CopyButtonLabels {
  copyLabel: string
  copiedLabel: string
}

export const copyButtonLabels: CopyButtonLabels = {
  copyLabel: "Copy",
  copiedLabel: "Copied",
}

export interface CopyButtonProps extends Omit<IconButtonProps, "label" | "children"> {
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
}

function CopyButton({
  copied = false,
  copyLabel = copyButtonLabels.copyLabel,
  copiedLabel = copyButtonLabels.copiedLabel,
  size = "sm",
  className,
  ...props
}: CopyButtonProps) {
  return (
    <>
      <IconButton
        data-slot="copy-button"
        data-state={copied ? "copied" : "idle"}
        size={size}
        label={copied ? copiedLabel : copyLabel}
        className={cn(copied && "text-ok", className)}
        {...props}
      >
        {copied ? <Check aria-hidden /> : <Copy aria-hidden />}
      </IconButton>
      <span data-slot="copy-button-status" role="status" className="sr-only">
        {copied ? copiedLabel : ""}
      </span>
    </>
  )
}

export { CopyButton }
