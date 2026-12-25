import type { RouteProps } from "../../routes"
import Numbers from "../numbers"
import { Recent } from "./recent"

export default function Page({ match }: RouteProps) {
  return match.params.tab === "numbers" ? <Numbers /> : <Recent talk={match.params.talk} />
}
