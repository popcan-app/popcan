const assetRef = /^asset:([0-9a-f]{64})$/

export function mediaSrc(ref: string | undefined, sharpened = false): string | undefined {
  const id = ref ? assetRef.exec(ref)?.[1] : undefined
  if (!id) return undefined
  return sharpened ? `/media/${id}?v=sharp` : `/media/${id}`
}
