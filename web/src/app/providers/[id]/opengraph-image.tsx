import { getProviderDoc, getProviderDocs } from "@/lib/data/provider-docs";
import { ogImage, OG_SIZE } from "@/lib/og";
import { providerTitle, trackedThings } from "@/lib/provider-copy";

export const alt = "Track AI tool usage, cost and limits with Tally";
export const size = OG_SIZE;
export const contentType = "image/png";

export async function generateStaticParams() {
  const { providers } = await getProviderDocs();
  return providers.map((p) => ({ id: p.id }));
}

export default async function Image({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  const p = await getProviderDoc(id);
  if (!p) return ogImage({ eyebrow: "Providers", title: "111 AI tools. One dashboard.", subtitle: "Usage, cost and limits." });
  const things = trackedThings(p);
  return ogImage({
    eyebrow: p.group,
    title: providerTitle(p),
    subtitle: things.length
      ? `${things.map((t) => t[0].toUpperCase() + t.slice(1)).join(" · ")} — across every machine, in one free dashboard.`
      : "Across every machine, in one free dashboard.",
  });
}
