import type { MetadataRoute } from "next";
import { getProviderDocs } from "@/lib/data/provider-docs";
import { GUIDES } from "@/lib/guides";
import { FEATURED_PROVIDERS } from "@/lib/content";
import { COMPARISONS } from "@/lib/compare";
import { CONTENT_UPDATED, absUrl } from "@/lib/seo";

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const { providers } = await getProviderDocs();
  const lastModified = CONTENT_UPDATED;
  const featured = new Set(FEATURED_PROVIDERS);
  return [
    { url: absUrl("/"), lastModified, changeFrequency: "weekly", priority: 1 },
    { url: absUrl("/docs"), lastModified, changeFrequency: "weekly", priority: 0.9 },
    { url: absUrl("/providers"), lastModified, changeFrequency: "weekly", priority: 0.9 },
    { url: absUrl("/guides"), lastModified, changeFrequency: "weekly", priority: 0.8 },
    { url: absUrl("/how-it-works"), lastModified, changeFrequency: "monthly", priority: 0.8 },
    { url: absUrl("/compare"), lastModified, changeFrequency: "monthly", priority: 0.8 },
    ...COMPARISONS.map((c) => ({
      url: absUrl(`/compare/${c.slug}`),
      lastModified: c.checked,
      changeFrequency: "monthly" as const,
      priority: 0.7,
    })),
    { url: absUrl("/about"), lastModified, changeFrequency: "monthly", priority: 0.7 },
    ...GUIDES.map((g) => ({
      url: absUrl(`/guides/${g.slug}`),
      lastModified: g.updated,
      changeFrequency: "monthly" as const,
      priority: 0.8,
    })),
    ...providers.map((p) => ({
      url: absUrl(`/providers/${p.id}`),
      lastModified,
      changeFrequency: "monthly" as const,
      priority: featured.has(p.id) ? 0.8 : 0.6,
    })),
    ...["/privacy", "/terms", "/cookies", "/open-source"].map((path) => ({
      url: absUrl(path),
      changeFrequency: "yearly" as const,
      priority: 0.2,
    })),
  ];
}
