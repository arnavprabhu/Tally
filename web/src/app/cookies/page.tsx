import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { LegalPage, List, Mail, Section, Table } from "@/components/legal";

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

export default function CookiesPage() {
  let n = 0;
  return (
    <LegalPage
      title="Cookie Policy"
      current="/cookies"
      toc={TOC}
      intro={
        <p>
          Tally uses only the browser storage it needs to remember your settings. This is a single-user install with
          no sign-in and no account cookies. We do not use advertising, social-media or cross-site tracking cookies,
          and this build sends no analytics at all. This page lists everything we store in your browser. It is part of our{" "}
          <Link href="/privacy" className="link">Privacy Policy</Link>.
        </p>
      }
    >
      <Section id="what" n={++n} title="What cookies are">
        <p>
          Cookies are small text files a website stores in your browser. Similar technologies include local storage and
          service workers. &ldquo;First-party&rdquo; means set by Tally itself on {" "}
          <code>localhost:3000</code>; Tally sets no third-party cookies.
        </p>
      </Section>

      <Section id="list" n={++n} title="Cookies and storage we use">
        <p>
          There is no sign-in on this single-user install, so Tally sets no account, session or CSRF cookies.
        </p>
        <p className="font-bold mt-2">Preferences and browser storage</p>
        <Table
          head={["Name", "Type", "Purpose", "Duration"]}
          rows={[
            [<code key="e">tally-theme</code>, "Cookie and local storage", "Remembers light or dark mode, only if you choose one.", "1 year (cookie); until cleared (local storage)"],
            [<code key="f">tally-cookie-notice</code>, "Local storage", "Remembers that you dismissed the cookie notice.", "Until cleared"],
            ["Service worker and push subscription", "Browser storage", "Delivers alert notifications, only if you turn on browser notifications.", "Until you turn notifications off or clear site data"],
          ]}
        />
        <p className="text-muted">
          Cookie names may appear without the <code>__Secure-</code> prefix when Tally is run locally for development.
        </p>
      </Section>

      <Section id="analytics" n={++n} title="Analytics">
        <p>
          This local-only build ships no analytics and no third-party scripts, so no page views or usage events leave
          your machine. If you add analytics later, update this page and the{" "}
          <Link href="/privacy#collect" className="link">Privacy Policy</Link> before enabling it.
        </p>
      </Section>

      <Section id="consent" n={++n} title="Why there is no consent banner">
        <p>
          Laws such as the EU ePrivacy Directive and the UK PECR require consent for cookies and similar storage unless
          they are strictly necessary for a service you asked for, or store a choice you made. Every cookie and storage
          item above falls into one of those categories, and this build sends no analytics. That is why we
          show a short notice instead of asking for consent. If we ever add non-essential cookies, we will ask for your
          consent first and update this page.
        </p>
      </Section>

      <Section id="control" n={++n} title="How to control cookies">
        <List>
          <li>Use your browser settings to view, block or delete cookies and site data for {" "}<code>localhost:3000</code>.</li>
          <li>Turn browser notifications off in Tally (Alerts page) or in your browser&rsquo;s site settings.</li>
        </List>
        <p>Tally sets no account or session cookies, so clearing site data only removes the theme and notice preferences.</p>
      </Section>

      <Section id="changes" n={++n} title="Changes and contact">
        <p>
          We will update this page if the cookies we use change. Questions: <Mail />.
        </p>
      </Section>
    </LegalPage>
  );
}
