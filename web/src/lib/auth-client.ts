import { createAuthClient } from "better-auth/react";
import { magicLinkClient } from "better-auth/client/plugins";

// Same-origin: Better Auth handler lives at /api/auth/*.
export const authClient = createAuthClient({ plugins: [magicLinkClient()] });

export const { signIn, signUp, signOut, useSession } = authClient;
