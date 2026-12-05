import type { FileEntry } from "./file-model"
import type { StorageRoot } from "./storage-tree"

const minute = 60_000
const day = 86_400_000
const kb = 1024
const mb = 1024 * 1024
const gb = 1024 * 1024 * 1024

export const sampleNow = Date.UTC(2026, 11, 4, 15, 0)

export const sampleEntries: FileEntry[] = [
  { id: "documents", name: "Documents", kind: "folder", modifiedAt: sampleNow - 2 * 60 * minute },
  { id: "photos", name: "Photos", kind: "folder", modifiedAt: sampleNow - day },
  { id: "scans", name: "Scans", kind: "folder", modifiedAt: sampleNow - 2 * day },
  { id: "android", name: "Android", kind: "folder", system: true, modifiedAt: sampleNow - 3 * minute },
  {
    id: "shopping",
    name: "shopping-list.md",
    kind: "text",
    size: 1.2 * kb,
    modifiedAt: sampleNow - 50 * minute,
    madeBy: { kind: "agent", label: "Built-in agent" },
  },
  {
    id: "trip",
    name: "trip-plan.txt",
    kind: "text",
    size: 3.4 * kb,
    modifiedAt: sampleNow - day,
    madeBy: { kind: "mcp", label: "Claude via MCP" },
  },
  {
    id: "statement",
    name: "statement-2026-11.pdf",
    kind: "pdf",
    size: 182 * kb,
    modifiedAt: sampleNow - day - 4 * 60 * minute,
  },
  { id: "card", name: "greenleaf-card.png", kind: "image", size: 48 * kb, modifiedAt: sampleNow - 3 * day },
  {
    id: "passport",
    name: "passport-scan.jpg",
    kind: "image",
    size: 1.8 * mb,
    sensitive: true,
    modifiedAt: sampleNow - 83 * day,
  },
  { id: "apk", name: "testshop-0.9.0.apk", kind: "apk", size: 42 * mb, modifiedAt: sampleNow - 10 * minute },
  {
    id: "logcat",
    name: "logcat-1402.txt",
    kind: "text",
    size: 88 * kb,
    modifiedAt: sampleNow - 58 * minute,
    madeBy: { kind: "skill", label: "greenleaf/activate-promos.ts" },
  },
  { id: "call", name: "call-clinic-1440.m4a", kind: "audio", size: 820 * kb, modifiedAt: sampleNow - 20 * minute },
]

export const sampleText = "# Shopping\n\n- Milk\n- Bread\n- Coffee beans\n"

export const sampleRoots: StorageRoot[] = [
  {
    id: "shared",
    label: "Shared folder",
    subtitle: "On files.example.test · synced to all devices",
    used: 38 * gb,
    total: 200 * gb,
    folders: [
      { id: "documents", name: "Documents" },
      { id: "photos", name: "Photos" },
      { id: "scans", name: "Scans" },
    ],
  },
  {
    id: "phone",
    label: "Phone 6.1″",
    subtitle: "Internal storage",
    used: 18.4 * gb,
    total: 32 * gb,
    folders: [
      { id: "dcim", name: "DCIM" },
      { id: "download", name: "Download" },
      { id: "android", name: "Android", system: true },
    ],
  },
  {
    id: "tablet",
    label: "Tablet 11″",
    subtitle: "Internal storage · asleep",
    used: 9.1 * gb,
    total: 64 * gb,
    folders: [{ id: "download", name: "Download" }],
  },
  {
    id: "daily",
    label: "Daily",
    subtitle: "Internal storage",
    used: 61 * gb,
    total: 64 * gb,
    folders: [{ id: "recordings", name: "Recordings" }],
  },
]

export function sampleImages(count: number): FileEntry[] {
  return Array.from({ length: count }, (_, index) => ({
    id: `img-${index}`,
    name: `IMG_20261203_${String(1400 + index * 37)}.jpg`,
    kind: "image" as const,
    size: (2100 + index * 130) * kb,
    modifiedAt: sampleNow - day - index * 60 * minute,
  }))
}
