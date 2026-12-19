const assetRef = /^asset:([0-9a-f]{64})$/

export function mediaSrc(ref: string | undefined): string | undefined {
  const id = ref ? assetRef.exec(ref)?.[1] : undefined
  return id ? `/media/${id}` : undefined
}
