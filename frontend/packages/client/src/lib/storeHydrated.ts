// The persisted stores rehydrate ASYNCHRONOUSLY (SecureStore), so reading
// them at boot races the storage: deciding before they land is how the server
// default used to beat a known profile. The timeout keeps a broken storage
// from hanging the boot forever.
export async function storeHydrated(store: {
  persist?: { hasHydrated: () => boolean; onFinishHydration: (cb: () => void) => () => void };
}): Promise<void> {
  const p = store.persist;
  if (!p || p.hasHydrated()) return;
  await new Promise<void>((resolve) => {
    let unsub: (() => void) | undefined;
    const timer = setTimeout(() => {
      unsub?.();
      resolve();
    }, 3000);
    unsub = p.onFinishHydration(() => {
      clearTimeout(timer);
      unsub?.();
      resolve();
    });
  });
}
