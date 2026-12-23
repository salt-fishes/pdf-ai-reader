export type CachedPageSize = { width: number; height: number };

const cache = new Map<string, CachedPageSize[]>();

/** Page sizes already known in this session, so switching tabs can lay out before paint. */
export function getCachedPageMetrics(hash: string): CachedPageSize[] | undefined {
  if (!hash) return undefined;
  return cache.get(hash);
}

export function setCachedPageMetrics(hash: string, sizes: CachedPageSize[]): void {
  if (!hash || !sizes.length) return;
  cache.set(hash, sizes);
}

export function deleteCachedPageMetrics(hash: string): void {
  if (hash) cache.delete(hash);
}

export function clearCachedPageMetrics(): void {
  cache.clear();
}
