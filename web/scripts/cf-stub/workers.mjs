// Stand-in for the `cloudflare:workers` module outside workerd.
export const env = (globalThis.__CF_ENV__ ??= {});
