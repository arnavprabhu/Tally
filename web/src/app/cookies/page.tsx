import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { LegalPage, List, Mail, Section, Table } from "@/components/legal";
import { AnalyticsToggle } from "./analytics-toggle";

const TITLE = "Cookie Policy";
const DESCRIPTION = "The cookies and browser storage Tally uses, why, and how to control them.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/cookies", TITLE, DESCRIPTION),
};

const TOC: [string, string][] = [
  ["what", "What cookies are"],
  ["list", "Cookies and storage we use"],
  ["analytics", "Analytics"],
  ["consent", "Why there is no consent banner"],
  ["control", "How to control cookies"],
  ["changes", "Changes and contact"],
];

const AUTH = "__Secure-better-auth.";

export default function CookiesPage() {
  let n = 0;
  return (
    <LegalPage
      title="Cookie Policy"
      current="/cookies"
      toc={TOC}
      intro={
        <p>
          Tally uses only the cookies and browser storage it needs to sign you in, keep your account secure and remember
          your settings. We do not use advertising, social-media or cross-site tracking cookies, and our analytics do
          not use cookies at all. This page lists everything we store in your browser. It is part of our{" "}
          <Link href="/privacy" className="link">Privacy Policy</Link>.
        </p>
      }
    >
      <Section id="what" n={++n} title="What cookies are">
        <p>
          Cookies are small text files a website stores in your browser. Similar technologies include local storage and
          service workers. &ldquo;First-party&rdquo; means set by Tally itself on {""}
          <code>tally.example.com</code>; Tally sets no third-party cookies.
        </p>
      </Section>

      <Section id="list" n={++n} title="Cookies and storage we use">
        <p className="font-bold">Strictly necessary cookies (first-party, secure, HTTP-only)</p>
        <Table
          head={["Name", "Purpose", "Duration"]}
          rows={[
            [<code key="a">{AUTH}session_token</code>, "Keeps you signed in and identifies your session.", "7 days, renewed while you use Tally; removed when you sign out"],
            [<code key="b">{AUTH}session_data</code>, "Short-lived cache of your session to reduce database lookups (only if used).", "Up to 5 minutes"],
            [<code key="c">{AUTH}dont_remember</code>, "Ends your session when the browser closes, if you chose not to stay signed in.", "Browser session"],
            [<code key="d">{AUTH}state</code>, "Protects the GitHub sign-in flow against cross-site request forgery.", "About 5 minutes, during sign-in only"],
          ]}
        />
        <p className="font-bold mt-2">Preferences and browser storage</p>
        <Table
          head={["Name", "Type", "Purpose", "Duration"]}
          rows={[
            [<code key="e">tally-theme</code>, "Cookie and local storage", "Remembers light or dark mode, only if you choose one.", "1 year (cookie); until cleared (local storage)"],
            [<code key="f">tally-cookie-notice</code>, "Local storage", "Remembers that you dismissed the cookie notice.", "Until cleared"],
            [<code key="g">tally-analytics-optout</code>, "Local storage", "Remembers that you turned off analytics on this page.", "Until cleared"],
            ["Service worker and push subscription", "Browser storage", "Delivers alert notifications, only if you turn on browser notifications.", "Until you turn notifications off or clear site data"],
          ]}
        />
        <p className="text-muted">
          Cookie names may appear without the <code>__Secure-</code> prefix when Tally is run locally for development.
          Sign-in cookies are sent only over HTTPS and cannot be read by JavaScript.
        </p>
      </Section>

      <Section id="analytics" n={++n} title="Analytics">
        <p>
          We use Vercel Web Analytics to count page views. It sets no cookies and stores nothing in your browser. Before
          an event is sent we remove query strings and fragments from the page address. Vercel recognizes a returning
          visitor only within the same day, using a hash of request data that it discards after 24 hours. Details are in
          the <Link href="/privacy#collect" className="link">Privacy Policy</Link>.
        </p>
        <p>
          Analytics are off automatically if your browser sends a Global Privacy Control or Do Not Track signal. You can
          also turn them off for this browser here:
        </p>
        <AnalyticsToggle />
      </Section>

      <Section id="consent" n={++n} title="Why there is no consent banner">
        <p>
          Laws such as the EU ePrivacy Directive and the UK PECR require consent for cookies and similar storage unless
          they are strictly necessary for a service you asked for, or store a choice you made. Every cookie and storage
          item above falls into one of those categories, and our analytics store nothing on your device. That is why we
          show a short notice instead of asking for consent. If we ever add non-essential cookies, we will ask for your
          consent first and update this page.
        </p>
      </Section>

      <Section id="control" n={++n} title="How to control cookies">
        <List>
          <li>Sign out to remove the session cookie.</li>
          <li>Use your browser settings to view, block or delete cookies and site data for {""}<code>tally.example.com</code>.</li>
          <li>Turn browser notifications off in Tally (Alerts page) or in your browser&rsquo;s site settings.</li>
        </List>
        <p>If you block strictly necessary cookies, you will not be able to sign in.</p>
      </Section>

      <Section id="changes" n={++n} title="Changes and contact">
        <p>
          We will update this page if the cookies we use change. Questions: <Mail />.
        </p>
      </Section>
    </LegalPage>
  );
}
