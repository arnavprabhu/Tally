import { createAuthClient } from "better-auth/react";

// Same-origin: Better Auth handler lives at /api/auth/*.
export const authClient = createAuthClient();

export const { signIn, signUp, signOut, useSession } = authClient;
