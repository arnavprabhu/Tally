// Worker entry: vinext serves every request; the Cron Trigger (cloudflare.config.ts) runs the
// daily maintenance job that Vercel Cron used to call at /api/cron/daily.
import handler from "vinext/server/fetch-handler";
import { runDailyCron } from "../src/lib/server/cron";

export default {
  ...handler,
  async scheduled(controller: ScheduledController, _env: unknown, ctx: ExecutionContext) {
    ctx.waitUntil(
      runDailyCron(new Date(controller.scheduledTime)).then((r) => {
        if (!r.ok) console.error("[cron] daily run had failures", JSON.stringify(r));
        else console.log("[cron] daily run ok", JSON.stringify(r));
      }),
    );
  },
} satisfies ExportedHandler;
