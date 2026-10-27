import { buildLlmsFullTxt, textResponse } from "@/lib/llms";

// GET /llms-full.txt — the whole public site (docs, providers, guides) as one markdown file.
export async function GET() {
  return textResponse(await buildLlmsFullTxt());
}
