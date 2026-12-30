import { type MessageKey, t } from "../../i18n"

const doctorKeys: Readonly<Record<string, MessageKey>> = {
  "app-copies": "settings.panel.doctor.appCopies",
  binder: "settings.panel.doctor.binder",
  "dma-heap": "settings.panel.doctor.dmaHeap",
  "cgroup-v2": "settings.panel.doctor.cgroupV2",
  docker: "settings.panel.doctor.docker",
  memory: "settings.panel.doctor.memory",
  "no-backup": "settings.panel.doctor.noBackup",
  "panel-address": "settings.panel.doctor.panelAddress",
  "pages-address": "settings.panel.doctor.pagesAddress",
  phone: "settings.panel.doctor.phone",
  "phone-backup": "settings.panel.doctor.phoneBackup",
  tunnel: "settings.panel.doctor.tunnel",
  "nft-tproxy": "settings.panel.doctor.nftTproxy",
}

/** A check of a server by its name; one this panel does not know keeps its id. */
export function doctorName(id: string): string {
  const key = Object.hasOwn(doctorKeys, id) ? doctorKeys[id] : undefined
  return key ? t(key) : id
}
