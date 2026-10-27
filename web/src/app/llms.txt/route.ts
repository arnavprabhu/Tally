import { buildLlmsTxt, textResponse } from "@/lib/llms";

// GET /llms.txt — site index for AI assistants and answer engines (llmstxt.org).
export async function GET() {
  return textResponse(await buildLlmsTxt());
}
