import { install, type PushWorkerScope } from "./worker"

install(self as unknown as PushWorkerScope)
