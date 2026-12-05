export interface ViewTransitionLike {
  updateCallbackDone: Promise<void>
  ready?: Promise<void>
  finished?: Promise<void>
}

export interface ViewTransitionHost {
  startViewTransition?: (update: () => void | Promise<void>) => ViewTransitionLike
}

export interface MediaHost {
  matchMedia?: (query: string) => { matches: boolean }
}

export interface ViewTransitionOptions {
  host?: ViewTransitionHost | undefined
  media?: MediaHost | undefined
  reducedMotion?: boolean | undefined
}

const ignore = () => {}

export function prefersReducedMotion(media: MediaHost | undefined): boolean {
  if (!media || typeof media.matchMedia !== "function") return false
  return media.matchMedia("(prefers-reduced-motion: reduce)").matches
}

export async function viewTransition(
  update: () => void | Promise<void>,
  { host, media, reducedMotion }: ViewTransitionOptions = {},
): Promise<void> {
  const target = host ?? (typeof document === "undefined" ? undefined : document)
  const reduced = reducedMotion ?? prefersReducedMotion(media ?? (typeof window === "undefined" ? undefined : window))
  if (reduced || !target || typeof target.startViewTransition !== "function") {
    await update()
    return
  }
  let transition: ViewTransitionLike
  try {
    transition = target.startViewTransition(update)
  } catch {
    await update()
    return
  }
  transition.ready?.catch(ignore)
  transition.finished?.catch(ignore)
  await transition.updateCallbackDone
}
