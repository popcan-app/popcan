export interface Dropped {
  /** Its name with the folders it was in */
  path: string
  file: File
}

const MOST = 2_000
const JUNK = new Set([".DS_Store", "Thumbs.db", "desktop.ini"])

const useful = ({ path }: Dropped) => {
  const parts = path.split("/")
  return !JUNK.has(parts.at(-1) ?? "") && !parts.slice(0, -1).includes(".git")
}

/** The files of an input, with their folders when a whole folder was chosen. */
export const chosenFiles = (list: FileList | null): Dropped[] =>
  [...(list ?? [])]
    .map((file) => ({ path: file.webkitRelativePath || file.name, file }))
    .filter(useful)
    .slice(0, MOST)

const fileOf = (entry: FileSystemFileEntry) => new Promise<File>((resolve, reject) => entry.file(resolve, reject))

const someOf = (reader: FileSystemDirectoryReader) =>
  new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject))

/** The files that were dropped, with all that is in dropped folders. */
export async function droppedFiles(data: DataTransfer): Promise<Dropped[]> {
  const entries = [...data.items].flatMap((item) => item.webkitGetAsEntry?.() ?? [])
  if (entries.length === 0) return chosenFiles(data.files)
  const found: Dropped[] = []
  const waiting = entries.map((entry) => ({ entry, path: entry.name }))
  for (let next = waiting.shift(); next && found.length < MOST; next = waiting.shift()) {
    const { entry, path } = next
    if (entry.isFile) found.push({ path, file: await fileOf(entry as FileSystemFileEntry) })
    else if (entry.isDirectory && entry.name !== ".git") {
      const reader = (entry as FileSystemDirectoryEntry).createReader()
      for (let some = await someOf(reader); some.length > 0; some = await someOf(reader))
        waiting.push(...some.map((e) => ({ entry: e, path: `${path}/${e.name}` })))
    }
  }
  return found.filter(useful)
}
