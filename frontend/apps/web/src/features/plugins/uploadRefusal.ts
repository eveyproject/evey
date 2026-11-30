type Translate = (key: string, options?: Record<string, unknown>) => string;

// Stable codes of an archive refused for its version (409), and the keys that
// say it in the admin's language.
const VERSION_REFUSALS: Record<string, string> = {
  plugin_version_installed: "admin.plugins.versionInstalled",
  plugin_version_older: "admin.plugins.versionOlder",
};

// The upload route answers a refused archive (a broken manifest, a hash that
// does not match) with {"message": "..."}: that reason is what the admin needs
// to fix the archive, so it wins over the generic "install failed". A refusal
// carrying a known code is said in the admin's language instead. Anything
// without a readable message keeps the fallback.
export async function uploadRefusalMessage(
  res: { ok: boolean; json: () => Promise<unknown> },
  fallback: string,
  t?: Translate,
): Promise<string> {
  if (res.ok) return fallback;
  const body = (await res.json().catch(() => null)) as {
    message?: unknown;
    code?: unknown;
    installed_version?: unknown;
    uploaded_version?: unknown;
  } | null;
  const key = typeof body?.code === "string" ? VERSION_REFUSALS[body.code] : undefined;
  if (t && key && typeof body?.installed_version === "string") {
    const uploaded = typeof body.uploaded_version === "string" ? body.uploaded_version : "";
    return t(key, { installed: body.installed_version, uploaded });
  }
  if (body && typeof body.message === "string" && body.message.trim()) return body.message;
  return fallback;
}
