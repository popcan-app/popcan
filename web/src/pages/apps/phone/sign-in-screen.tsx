import { DeviceStage, StageOverlay } from "@popcan/ui"
import type { Device, GoogleSignIn } from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { useDeviceStream } from "../../../lib/device-stream"
import { DeviceScreen } from "../../device-screen"

export function SignInScreen({ signIn, device, label }: { signIn: GoogleSignIn; device: Device; label: string }) {
  const stream = useDeviceStream(signIn.display, true, device.features.includes("screen"))
  return (
    <div className="h-[min(44rem,75dvh)] min-w-0 overflow-hidden rounded-xl">
      <DeviceStage
        label={label}
        aspectRatio={signIn.width / signIn.height}
        overlay={
          stream.status === "live" ? undefined : (
            <StageOverlay
              {...kitProps.stageOverlay}
              state={stream.status === "closed" ? "reconnecting" : "connecting"}
            />
          )
        }
      >
        <DeviceScreen stream={stream} label={t("apps.screen.touch", { name: label })} keys />
      </DeviceStage>
    </div>
  )
}
