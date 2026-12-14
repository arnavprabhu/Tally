// Facts used by the legal pages (/privacy, /terms, /cookies, /open-source) and /about.
// Who runs an install is its own business, so the operator details come from the
// environment (web/.env.local, read at build time) and every page has neutral wording
// for when they are not set. Bump `updated` when the wording of any policy changes.
const v = (s: string | undefined) => s?.trim() ?? "";

const operatorName = v(process.env.NEXT_PUBLIC_TALLY_OPERATOR);
const state = v(process.env.NEXT_PUBLIC_TALLY_OPERATOR_STATE);
const country = v(process.env.NEXT_PUBLIC_TALLY_OPERATOR_COUNTRY);

export const LEGAL = {
  /** The configured operator name, or "" when none is set. */
  operatorName,
  operator: operatorName || "the operator of this Tally server",
  operatorDescription:
    v(process.env.NEXT_PUBLIC_TALLY_OPERATOR_DESCRIPTION) || "the person or organization running this self-hosted install",
  /** US state whose law governs the terms, or "" for the operator's own jurisdiction. */
  state,
  country,
  /** "State, Country" for the contact blocks, or "". */
  location: [state, country].filter(Boolean).join(", "),
  /** Contact address, or "" when the operator publishes none. */
  email: v(process.env.NEXT_PUBLIC_TALLY_CONTACT_EMAIL),
  site: v(process.env.NEXT_PUBLIC_APP_URL).replace(/^https?:\/\//, "").replace(/\/+$/, "") || "localhost:3000",
  updated: "October 26, 2026",
  minAge: 16,
} as const;
