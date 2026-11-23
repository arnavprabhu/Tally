// Holds BETTER_AUTH_SECRET and OAuth client secrets: never bundle into client code.
import "server-only";
import { betterAuth } from "better-auth";
import { drizzleAdapter } from "better-auth/adapters/drizzle";
import { nextCookies } from "better-auth/next-js";
import { magicLink } from "better-auth/plugins";
import { APIError, createAuthMiddleware } from "better-auth/api";
import { db, schema } from "@/db";
import { sendEmail } from "@/lib/server/email";
import { rateLimit } from "@/lib/server/rate-limit";

const socialProviders: Record<string, { clientId: string; clientSecret: string }> = {};
if (process.env.GITHUB_CLIENT_ID && process.env.GITHUB_CLIENT_SECRET) {
  socialProviders.github = {
    clientId: process.env.GITHUB_CLIENT_ID,
    clientSecret: process.env.GITHUB_CLIENT_SECRET,
  };
}
if (process.env.GOOGLE_CLIENT_ID && process.env.GOOGLE_CLIENT_SECRET) {
  socialProviders.google = {
    clientId: process.env.GOOGLE_CLIENT_ID,
    clientSecret: process.env.GOOGLE_CLIENT_SECRET,
  };
}

/**
 * Per-recipient cap on auth emails (sign-in links, verification, password
 * reset), on top of Better Auth's per-IP limits, so nobody can use Tally to
 * flood one inbox from many IPs. Over the cap we silently skip the send: the
 * caller sees the same response either way, so this leaks nothing about the
 * address. Fails closed (no email) if the shared counter is down.
 */
async function allowAuthEmail(kind: string, email: string): Promise<boolean> {
  const r = await rateLimit(`auth-email:${kind}:${email.trim().toLowerCase()}`, 5, 60 * 60_000, { failClosed: true });
  if (!r.ok) console.warn(`[auth] ${kind} email suppressed: per-recipient limit`);
  return r.ok;
}

/**
 * Origins Better Auth accepts: the canonical app URL (NEXT_PUBLIC_APP_URL / BETTER_AUTH_URL;
 * on Cloudflare the workers.dev URL for staging, the custom domain in production). The
 * Vercel entries only apply when running on Vercel (rollback).
 */
const trustedOrigins = [
  process.env.NEXT_PUBLIC_APP_URL ?? "http://localhost:3000",
  ...(process.env.BETTER_AUTH_URL ? [process.env.BETTER_AUTH_URL] : []),
  ...(process.env.VERCEL_PROJECT_PRODUCTION_URL ? [`https://${process.env.VERCEL_PROJECT_PRODUCTION_URL}`] : []),
  ...(process.env.VERCEL_ENV !== "production"
    ? [process.env.VERCEL_URL, process.env.VERCEL_BRANCH_URL].filter(Boolean).map((h) => `https://${h}`)
    : []),
];

export const auth = betterAuth({
  baseURL: process.env.BETTER_AUTH_URL ?? process.env.NEXT_PUBLIC_APP_URL,
  secret: process.env.BETTER_AUTH_SECRET,
  database: drizzleAdapter(db, {
    provider: "sqlite",
    schema: {
      user: schema.user,
      session: schema.session,
      account: schema.account,
      verification: schema.verification,
    },
  }),
  // Email + password is on in every environment (SPEC "Auth"): it requires a
  // verified email, revokes sessions on reset, and its endpoints use the shared,
  // fail-closed rate limiter below.
  emailAndPassword: {
    enabled: true,
    minPasswordLength: 8,
    // Email ownership must be proven before a password account can sign in. This also stops
    // someone pre-registering your email and then inheriting your GitHub sign-in via linking.
    requireEmailVerification: true,
    revokeSessionsOnPasswordReset: true,
    sendResetPassword: async ({ user, url }) => {
      if (!(await allowAuthEmail("reset", user.email))) return;
      await sendEmail({
        to: user.email,
        subject: "Reset your Tally password",
        text: `Someone (hopefully you) asked to reset the password for ${user.email}.\n\nReset it here (valid for 1 hour):\n${url}\n\nIf this wasn't you, ignore this email. Your password is unchanged.`,
      });
    },
  },
  emailVerification: {
    sendOnSignUp: true,
    // Only fires after the correct password for an existing, unverified account
    // (so it can't target arbitrary addresses), and is capped per recipient.
    sendOnSignIn: true,
    autoSignInAfterVerification: true,
    sendVerificationEmail: async ({ user, url }) => {
      if (!(await allowAuthEmail("verify", user.email))) return;
      await sendEmail({
        to: user.email,
        subject: "Confirm your email for Tally",
        text: `Confirm ${user.email} to finish setting up your Tally account:\n${url}\n\nIf you didn't sign up, ignore this email.`,
      });
    },
  },
  socialProviders,
  hooks: {
    // Per-account password attempts, on top of the per-IP limit: 10 tries per account per
    // 15 minutes from any number of IPs, so a botnet can't brute-force one account
    // while a shared NAT/campus IP still gets a workable per-IP allowance (below).
    before: createAuthMiddleware(async (ctx) => {
      if (ctx.path !== "/sign-in/email") return;
      const email = typeof ctx.body?.email === "string" ? ctx.body.email.trim().toLowerCase().slice(0, 320) : "";
      if (!email) return;
      const r = await rateLimit(`auth-account:sign-in:${email}`, 10, 15 * 60_000, { failClosed: true });
      if (!r.ok) {
        throw new APIError("TOO_MANY_REQUESTS", {
          message: "Too many sign-in attempts for this account. Try again later, or use a sign-in link.",
        });
      }
    }),
  },
  rateLimit: {
    // Better Auth's built-in password rule is 3 per 10 s per IP, which locks out a
    // whole NAT after a few typos; per-account limits (hooks above) stop brute force.
    customRules: {
      "/sign-in/email": { window: 60, max: 15 },
    },
    // Better Auth's default store is per-instance memory. Paths that send email or
    // check passwords use the shared D1 counter so the limit holds across
    // serverless instances; everything else stays in memory (no DB write per request).
    customStorage: {
      consume: async (key, rule) => {
        const path = key.slice(key.lastIndexOf("|") + 1);
        const shared = /^\/(sign-in|sign-up|forget-password|request-password-reset|reset-password|send-verification-email|magic-link)/.test(path);
        // Shared (credential / email) paths fail closed if the counter store is down.
        const r = await rateLimit(`auth:${key}`, rule.max, rule.window * 1000, { shared, failClosed: shared });
        return { allowed: r.ok, retryAfter: r.ok ? null : r.retryAfter };
      },
    },
  },
  account: {
    accountLinking: { enabled: true, trustedProviders: ["github", "google"] },
    // Tally never calls GitHub/Google APIs, but Better Auth still stores the OAuth
    // tokens; encrypt them with BETTER_AUTH_SECRET so a DB dump alone can't use them.
    encryptOAuthTokens: true,
  },
  user: {
    additionalFields: {
      plan: { type: "string", required: false, defaultValue: "free", input: false },
    },
  },
  trustedOrigins,
  // Hash verification identifiers (password-reset tokens, OAuth state, …) at
  // rest so a DB read can't be replayed. Lookups fall back to plain rows, so
  // reset links issued before this change keep working until they expire
  // (magic links issued before it stop working; they only live 10 minutes).
  verification: { storeIdentifier: "hashed" },
  plugins: [
    magicLink({
      expiresIn: 60 * 10,
      // Store only a hash of the sign-in token.
      storeToken: "hashed",
      sendMagicLink: async ({ email, url }) => {
        if (!(await allowAuthEmail("magic-link", email))) return;
        await sendEmail({
          to: email,
          subject: "Your Tally sign-in link",
          text: `Click to sign in to Tally (valid for 10 minutes, works once):\n${url}\n\nIf you didn't ask for this, ignore this email.`,
        });
      },
    }),
    nextCookies(), // must stay last
  ],
});

/** Social providers that are configured (GitHub today). Magic link + password are always on. */
export const enabledSocialProviders = Object.keys(socialProviders);
