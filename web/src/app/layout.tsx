import type { Metadata, Viewport } from "next";
import { Space_Grotesk, JetBrains_Mono } from "next/font/google";
import { PrivateAnalytics } from "@/components/analytics";
import { CookieNotice } from "@/components/cookie-notice";
import { PatternDefs } from "@/components/charts/patterns";
import { THEME_INIT_SCRIPT } from "@/components/theme";
import "./globals.css";

const grotesk = Space_Grotesk({
  variable: "--font-grotesk",
  subsets: ["latin"],
  weight: ["400", "500", "700"],
});

const mono = JetBrains_Mono({
  variable: "--font-jbmono",
  subsets: ["latin"],
  weight: ["400", "500", "700", "800"],
});

export const metadata: Metadata = {
  metadataBase: new URL(process.env.NEXT_PUBLIC_APP_URL ?? "http://localhost:3000"),
  title: { default: "Tally — every AI token, every dollar", template: "%s — Tally" },
  description:
    "Tally tracks AI usage, API-equivalent cost, real spend and plan limits across every machine and account. Prompts, code and keys never leave your machine.",
};

export const viewport: Viewport = {
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#ffffff" },
    { media: "(prefers-color-scheme: dark)", color: "#000000" },
  ],
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className={`${grotesk.variable} ${mono.variable}`} suppressHydrationWarning>
      <head>
        {/* Runs before first paint: applies a pinned theme so there is no flash. */}
        <script dangerouslySetInnerHTML={{ __html: THEME_INIT_SCRIPT }} />
      </head>
      <body className="min-h-dvh flex flex-col antialiased">
        <a
          href="#main"
          className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-50 btn btn-primary"
        >
          Skip to content
        </a>
        <PatternDefs />
        {children}
        <CookieNotice />
        <PrivateAnalytics />
      </body>
    </html>
  );
}
