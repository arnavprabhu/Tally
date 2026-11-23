// Cloudflare Workers deployment for the Tally web app (vinext). See MIGRATION_PLAN.md.
//
//   pnpm build:vinext && pnpm deploy:vinext                 → production Worker "tally"
//   pnpm deploy:staging                                      → staging Worker "tally-staging"
//
// The environment is the Vite mode (`--env staging` / `--mode staging`). Each environment has
// its own Worker and its own D1 database. Secrets are declared here and set with
// `npx wrangler secret put NAME --name <worker>` (values never live in this repo).
import { bindings, defineConfig, defineWorker, triggers } from "cf/config";

export default defineConfig({
  accountId: "aca30c9402e9dc26c1a9682a003ce669",
  worker: defineWorker((ctx) => {
    const staging = ctx.mode === "staging";
    return {
      name: staging ? "tally-staging" : "tally",
      entrypoint: "./worker/index.ts",
      compatibilityDate: "2026-11-22",
      // node:crypto (hashing, randomBytes, timingSafeEqual) and process.env populated from env.
      compatibilityFlags: ["nodejs_compat"],
      observability: { enabled: true },
      assets: {
        htmlHandling: "none",
        notFoundHandling: "none",
        runWorkerFirst: ["/*", "!/_next/static/*", "!/*/_next/static/*"],
      },
      // Daily maintenance + Monday weekly summaries (was the Vercel cron /api/cron/daily).
      triggers: [triggers.scheduled({ schedule: "0 12 * * *" })],
      env: {
        ASSETS: bindings.assets(),
        DB: staging
          ? bindings.d1({ name: "tally-staging-db", id: "00000000-0000-0000-0000-000000000000" })
          : bindings.d1({ name: "tally-db", id: "00000000-0000-0000-0000-000000000001" }),
        TALLY_ENV: bindings.text(staging ? "staging" : "production"),
        TALLY_SYNC_INTERVAL_SECONDS: bindings.text("3600"),
        BETTER_AUTH_SECRET: bindings.secret(),
        // Optional: features that need them stay off until set.
        RESEND_API_KEY: bindings.secret(),
        EMAIL_FROM: bindings.secret(),
        GITHUB_CLIENT_ID: bindings.secret(),
        GITHUB_CLIENT_SECRET: bindings.secret(),
        VAPID_PRIVATE_KEY: bindings.secret(),
        VAPID_SUBJECT: bindings.secret(),
        CRON_SECRET: bindings.secret(),
      },
    };
  }),
});
