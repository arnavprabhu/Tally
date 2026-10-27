import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { LegalPage, List, H3, Mail, Section, Table } from "@/components/legal";
import { LEGAL } from "@/lib/legal";

const TITLE = "Privacy Policy";
const DESCRIPTION = "What Tally collects, why, who processes it, how long it is kept and how to exercise your privacy rights.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/privacy", TITLE, DESCRIPTION),
};

const TOC: [string, string][] = [
  ["who", "Who we are"],
  ["summary", "Summary"],
  ["collect", "Information we collect"],
  ["agent", "What the agent does on your computer"],
  ["use", "How we use information"],
  ["bases", "Legal bases (EEA, UK, Switzerland)"],
  ["share", "Who we share it with"],
  ["transfers", "International transfers"],
  ["retention", "How long we keep it"],
  ["rights", "Your choices and rights"],
  ["us-states", "US state privacy disclosures"],
  ["signals", "Do Not Track and Global Privacy Control"],
  ["cookies", "Cookies"],
  ["security", "Security"],
  ["children", "Children"],
  ["changes", "Changes to this policy"],
  ["contact", "Contact"],
];

export default function PrivacyPage() {
  let n = 0;
  return (
    <LegalPage
      title="Privacy Policy"
      current="/privacy"
      toc={TOC}
      intro={
        <>
          <p>
            This policy explains what personal information Tally collects, why, who processes it, how long it is kept,
            and the rights you have. It covers the website and dashboard at <strong>{LEGAL.site}</strong>, the{" "}
            <code className="kbd">tally</code> agent and installer, and the emails and browser notifications we send
            (together, the &ldquo;Service&rdquo;).
          </p>
          <p className="text-[15px] text-muted">
            Please also read the <Link href="/terms" className="link">Terms of Service</Link> and the{" "}
            <Link href="/cookies" className="link">Cookie Policy</Link>.
          </p>
        </>
      }
    >
      <Section id="who" n={++n} title="Who we are">
        <p>
          Tally is operated by <strong>{LEGAL.operator}</strong>, {LEGAL.operatorDescription} (&ldquo;Tally&rdquo;,
          &ldquo;we&rdquo;, &ldquo;us&rdquo;). We decide how and why your personal information is processed, which
          makes us the &ldquo;controller&rdquo; under the EU and UK General Data Protection Regulation (GDPR) and the
          &ldquo;controller&rdquo; or &ldquo;business&rdquo; under US state privacy laws, where those laws apply.
        </p>
        <p>
          Contact for anything in this policy: <Mail />.
        </p>
      </Section>

      <Section id="summary" n={++n} title="Summary">
        <List>
          <li>
            The agent uploads <strong>usage totals and a few labels</strong> (for example token counts, cost, model
            name, project folder name, machine hostname and provider account label). It never uploads your prompts,
            AI responses, source code, full file paths, API keys or provider credentials.
          </li>
          <li>We use your information only to run Tally for you. We do not sell it, rent it, or use it for advertising.</li>
          <li>We do not use your information to train AI models.</li>
          <li>
            We use a small number of service providers (hosting, database, email, sign-in) who process data on our
            behalf. They are listed in <a href="#share" className="link">section 7</a>.
          </li>
          <li>
            You can export your usage data and delete your account and all associated data at any time from{" "}
            <Link href="/dashboard/settings" className="link">Settings</Link>.
          </li>
          <li>We only set cookies needed to sign you in and keep the Service secure, plus an optional theme preference.</li>
        </List>
      </Section>

      <Section id="collect" n={++n} title="Information we collect">
        <H3>3.1 Account information (from you)</H3>
        <List>
          <li>Email address and name.</li>
          <li>
            If you sign up with a password: a salted, one-way hash of your password (we never store or see the password
            itself).
          </li>
          <li>
            If you sign in with GitHub: your GitHub account ID, name, email address and profile picture URL, as shared by
            GitHub with your permission. GitHub also returns access tokens; we do not use them, and they are stored
            encrypted.
          </li>
          <li>Whether your email address is verified, your plan (currently always &ldquo;free&rdquo;) and when your account was created or updated.</li>
        </List>

        <H3>3.2 Information from the Tally agent</H3>
        <p>When you link a computer and run the agent, it sends the following to Tally:</p>
        <List>
          <li>
            <strong>Machine details:</strong> hostname, operating system, CPU architecture and agent version, and the
            time the machine last synced. Hostnames often contain a person&rsquo;s name (for example
            &ldquo;janes-macbook&rdquo;); you can rename a machine in the dashboard.
          </li>
          <li>
            <strong>Hourly usage records:</strong> AI provider, model name, the name of the project folder (only the
            last part of the path, such as &ldquo;my-app&rdquo;, never the full path), the hour, input, output, cache and
            reasoning token counts, number of requests, cost in US dollars and the type of source.
          </li>
          <li>
            <strong>Plan limits:</strong> quota window name and label, percent or amount used, the limit and the reset
            time.
          </li>
          <li>
            <strong>Provider accounts:</strong> a one-way hash of the account identifier at each AI provider (so we can
            tell accounts apart without storing the identifier), an account label, plan name, billing mode and monthly
            plan price. <strong>The label may be the email address or organization name of that provider account</strong>;
            you can rename or hide it on the <Link href="/dashboard/accounts" className="link">Accounts</Link> page.
          </li>
          <li>
            <strong>Machine sign-in requests:</strong> when you run <code className="kbd">tally login</code>, the
            hostname, operating system, architecture and agent version are sent with the request so you can recognize
            it on the approval page.
          </li>
        </List>
        <p>
          The agent does <strong>not</strong> send prompts, AI responses, source code, diffs, full file paths, API keys,
          provider passwords, OAuth tokens or session cookies. You can see the exact data before it is sent with{" "}
          <code className="kbd">tally sync --dry-run</code>.
        </p>

        <H3>3.3 Information you enter in the dashboard</H3>
        <List>
          <li>Machine names, account labels, plan prices, billing modes and hidden flags you edit.</li>
          <li>Alert rules (thresholds, budgets, channels) and the history of alerts that fired.</li>
          <li>Settings: time zone and your email, push and weekly-summary preferences.</li>
        </List>

        <H3>3.4 Browser push notifications (only if you turn them on)</H3>
        <p>
          The push subscription your browser creates: an endpoint URL at your browser&rsquo;s push service, the
          public encryption keys for that subscription and your browser&rsquo;s user-agent string.
        </p>

        <H3>3.5 Security, session and technical information</H3>
        <List>
          <li>
            For each signed-in session: a session identifier, the IP address and browser user-agent string used to sign
            in, and when the session was created and expires.
          </li>
          <li>
            Abuse-prevention counters: to rate-limit requests we store a short-lived counter keyed by a one-way hash of
            your IP address, machine or account identifier.
          </li>
          <li>
            Server logs: our hosting provider records technical details of each request (such as IP address, URL
            requested, time, response status and user-agent) to operate and secure the Service.
          </li>
        </List>

        <H3>3.6 Website analytics</H3>
        <p>
          We use Vercel Web Analytics to count page views. It does not use cookies or store anything on your device. It
          receives the page address (we remove query strings and fragments before sending), the referring page, and
          your approximate location (such as country or region), device type, browser and operating system, which
          Vercel derives from the request.
          Vercel recognizes a returning visitor only within the same day, using a hash of request data that is
          discarded after 24 hours. Analytics are turned off if your browser sends a Global Privacy Control or Do Not
          Track signal, or if you opt out on the <Link href="/cookies" className="link">Cookie Policy</Link> page.
        </p>

        <H3>3.7 Communications</H3>
        <p>If you email us, we keep your message, your email address and our reply.</p>

        <H3>3.8 What we do not collect</H3>
        <p>
          We do not knowingly collect sensitive data such as health, biometric, precise location, religious, racial or
          sexual-orientation information, and we ask you not to put such information in labels or names. We do not buy
          data about you from data brokers.
        </p>
      </Section>

      <Section id="agent" n={++n} title="What the agent does on your computer">
        <p>The agent runs on your computer under your user account. To work out your usage it:</p>
        <List>
          <li>reads usage logs and databases that your AI tools already store on your computer;</li>
          <li>
            for some providers, uses credentials you give it (with <code className="kbd">tally keys set</code>) or, when
            you allow it, a login the provider&rsquo;s own app saved on your computer (for example in the macOS
            Keychain), to ask that provider for your usage and limits.
          </li>
        </List>
        <p>
          Those requests go <strong>directly from your computer to the provider</strong>. They do not pass through
          Tally, and the provider&rsquo;s own privacy policy and terms apply to them. Credentials you store stay in the
          agent&rsquo;s configuration file on your computer (readable only by your user account) and are never sent to
          Tally.
        </p>
        <p>
          The agent also keeps local state and logs on your computer. Run <code className="kbd">tally logout</code> to
          remove the machine token, <code className="kbd">tally service uninstall</code> to stop the background sync,
          and delete the <code>tally</code> binary and its <code>~/.config/tally</code> and{" "}
          <code>~/.local/state/tally</code> folders to remove it completely.
        </p>
      </Section>

      <Section id="use" n={++n} title="How we use information">
        <p>We use personal information only to:</p>
        <List>
          <li>create and secure your account and sign you in;</li>
          <li>link your computers and receive their usage data;</li>
          <li>show your dashboard, compute cost estimates and track plan limits;</li>
          <li>send the alerts, weekly summaries and push notifications you turn on, and service emails (sign-in links, email verification, password resets);</li>
          <li>prevent abuse, rate-limit requests, detect and fix errors, and keep the Service secure;</li>
          <li>understand, in aggregate, which pages are used so we can improve the Service;</li>
          <li>tell you about important changes to the Service or these policies; and</li>
          <li>comply with the law and enforce our <Link href="/terms" className="link">Terms</Link>.</li>
        </List>
        <p>
          We do <strong>not</strong> sell personal information, share it for cross-context behavioral advertising, show
          ads, build advertising profiles, use it to train AI or machine-learning models, or make decisions about you
          based solely on automated processing that have legal or similarly significant effects.
        </p>
      </Section>

      <Section id="bases" n={++n} title="Legal bases (EEA, UK, Switzerland)">
        <p>If the GDPR or a similar law applies to you, we rely on these legal bases:</p>
        <Table
          head={["Purpose", "Legal basis"]}
          rows={[
            ["Providing your account, the agent, the dashboard, alerts you set up and service emails", "Performance of a contract (Art. 6(1)(b) GDPR)"],
            ["Security, rate limiting, abuse prevention, server logs, error fixing", "Our legitimate interest in keeping the Service secure and working (Art. 6(1)(f))"],
            ["Cookie-free aggregate analytics", "Our legitimate interest in understanding how the Service is used (Art. 6(1)(f)); you can opt out at any time"],
            ["Push notifications and weekly summary emails", "Your consent (Art. 6(1)(a)); you can withdraw it at any time in Settings or your browser"],
            ["Keeping records and responding to legal requests", "Compliance with a legal obligation (Art. 6(1)(c))"],
          ]}
        />
        <p>
          Giving us your email address is necessary to create an account. Everything the agent sends is necessary for
          the Service to show your usage; you control what it sends by enabling or disabling providers.
        </p>
      </Section>

      <Section id="share" n={++n} title="Who we share it with">
        <p>We share personal information only with the service providers below, who process it on our behalf under contracts that limit its use to providing their services to us, and in the situations listed after the table.</p>
        <Table
          head={["Provider", "What they do", "Data involved", "Location"]}
          rows={[
            [
              <a key="v" href="https://vercel.com/legal/privacy-policy" className="link">Vercel Inc.</a>,
              "Hosting, content delivery, server logs, cookie-free web analytics",
              "All data passing through the Service; request logs; analytics events",
              "United States (content delivery from worldwide edge locations)",
            ],
            [
              <a key="n" href="https://neon.com/privacy-policy" className="link">Neon, Inc.</a>,
              "Database hosting (runs on Amazon Web Services)",
              "All data stored by the Service",
              "United States (AWS us-east-1, Virginia)",
            ],
            [
              <a key="r" href="https://resend.com/legal/privacy-policy" className="link">Resend</a>,
              "Sending emails",
              "Your email address and the content of emails we send you",
              "United States",
            ],
            [
              <a key="g" href="https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement" className="link">GitHub, Inc.</a>,
              "Sign-in, only if you choose “Continue with GitHub”",
              "Data GitHub shares with your permission (see 3.1)",
              "United States",
            ],
            [
              "Your browser’s push service (Google, Mozilla, Apple or Microsoft)",
              "Delivering push notifications, only if you turn them on",
              "Encrypted notification content (the push service cannot read it), endpoint and timing",
              "Depends on your browser",
            ],
          ]}
        />
        <p>We may also disclose personal information:</p>
        <List>
          <li>if required by law, subpoena, court order or other valid legal process, after checking that the request is valid;</li>
          <li>when we believe in good faith it is needed to protect the rights, property or safety of you, other users, Tally or the public, including to prevent fraud or abuse;</li>
          <li>
            to a successor if Tally is transferred to another person or organization (for example through a sale or
            merger), in which case we will notify you and the successor must honor this policy for data collected under it; and
          </li>
          <li>with your consent or at your direction.</li>
        </List>
      </Section>

      <Section id="transfers" n={++n} title="International transfers">
        <p>
          Tally is run from the United States and your information is stored and processed in the United States. If
          you use Tally from outside the United States, your information will be transferred to the United States,
          where data protection laws may differ from those in your country. Where the GDPR or UK GDPR applies, our
          service providers transfer and protect personal data under their data processing terms, which rely on the
          European Commission&rsquo;s Standard Contractual Clauses (and the UK Addendum) or the EU-U.S. Data Privacy
          Framework where applicable. Contact us for more information.
        </p>
      </Section>

      <Section id="retention" n={++n} title="How long we keep it">
        <Table
          head={["Data", "How long"]}
          rows={[
            ["Account, settings, machines, usage records, current plan limits, provider accounts, alert rules", "Until you delete them or your account"],
            ["Usage records of a machine you delete", "Deleted with the machine (Machines page: revoke, then delete)"],
            ["Plan-limit history", "30 days"],
            ["Alert history", "400 days, or until you delete your account"],
            ["Sign-in sessions (with IP address and user-agent)", "Until they expire (7 days after last use) or you sign out; expired sessions are deleted within a day"],
            ["Sign-in links, email verification and password-reset tokens", "10 minutes to 1 hour; deleted within a day of expiry"],
            ["Machine sign-in requests", "Expire after 15 minutes; deleted about an hour later"],
            ["Rate-limit counters", "About one day"],
            ["Push subscriptions", "Until you turn notifications off, delete your account, or the push service reports the subscription is no longer valid"],
            ["Server logs", "A limited period set by Vercel (typically from hours to a few days), then deleted by Vercel"],
            ["Analytics", "Aggregated by Vercel; the daily visitor hash is discarded after 24 hours"],
            ["Emails you send us", "As long as needed to handle your request and keep a record of it"],
          ]}
        />
        <p>
          When you delete your account, we delete your data from the live database immediately. Copies may remain in
          our database provider&rsquo;s point-in-time recovery history for up to 30 days before they are overwritten.
          We may keep information longer if the law requires it or to resolve a dispute, and only for that purpose.
        </p>
      </Section>

      <Section id="rights" n={++n} title="Your choices and rights">
        <H3>In the dashboard, any time</H3>
        <List>
          <li>Export your hourly usage data as CSV (Settings → Export).</li>
          <li>Rename or hide provider accounts and machines; revoke and delete machines.</li>
          <li>Turn email alerts, push notifications and weekly summaries on or off.</li>
          <li>Delete your account and all associated data (Settings → Danger zone).</li>
          <li>Choose which providers the agent reads (<code className="kbd">tally providers disable &lt;id&gt;</code>).</li>
        </List>
        <H3>Rights you can exercise by contacting us</H3>
        <p>
          Wherever you live, you can ask us to: confirm whether we process your personal information and give you a
          copy of it; correct it; delete it; give it to you in a portable, machine-readable format; restrict or object
          to our processing of it; and withdraw any consent you gave (this does not affect processing before you
          withdrew it). Email <Mail /> from the email address on your account. If you write from a different address,
          we may need to verify that the account is yours before acting. You may use an authorized agent; we may ask
          the agent for proof of your permission and ask you to confirm your identity.
        </p>
        <p>
          We respond within 30 days. If a request is complex or we receive many, we may extend this as the applicable
          law allows, and we will tell you why. Requests are free unless they are clearly unfounded or excessive.
        </p>
        <H3>Appeals</H3>
        <p>
          If we decline your request, you can appeal by replying to our decision with the word &ldquo;Appeal&rdquo;.
          We will answer within 60 days and explain our reasons. If your appeal is denied, you may contact your state
          attorney general (for example:{" "}
          <a href="https://www.texasattorneygeneral.gov/consumer-protection/file-consumer-complaint" className="link">
            texasattorneygeneral.gov
          </a>
          ).
        </p>
        <H3>Complaints (EEA, UK, Switzerland)</H3>
        <p>
          You have the right to lodge a complaint with the data protection authority where you live or work, or where
          you believe a violation occurred. We would appreciate the chance to address your concern first.
        </p>
        <p>We will not discriminate against you for exercising any of these rights.</p>
      </Section>

      <Section id="us-states" n={++n} title="US state privacy disclosures">
        <p>
          Some US state laws (for example in California, Texas, Colorado, Connecticut, Virginia and Oregon) require
          specific disclosures. Some of these laws may not apply to Tally because of its size, but we provide the
          information and honor the rights they describe for all users.
        </p>
        <Table
          head={["Category", "Examples", "Source", "Purpose"]}
          rows={[
            ["Identifiers", "Name, email address, account and session IDs, IP address, machine hostname", "You, GitHub (if used), your browser, the agent", "Providing and securing the Service"],
            ["Account login credentials (sensitive)", "Email address with password hash", "You", "Signing you in only"],
            ["Internet or network activity", "Pages visited, request logs, browser and device type", "Your browser", "Security, operations, aggregate analytics"],
            ["Approximate location", "Country or region derived from IP address", "Your browser (via Vercel)", "Aggregate analytics"],
            ["Commercial and usage information", "AI usage, costs, plan names and prices, limits", "The agent, you", "Providing the Service"],
          ]}
        />
        <List>
          <li>We disclose these categories only to the service providers in section 7, for the purposes above.</li>
          <li>
            We do not sell or &ldquo;share&rdquo; personal information (as those terms are defined in the California
            Consumer Privacy Act), process it for targeted advertising, or use it for profiling that produces legal or
            similarly significant effects, and have not done so in the past 12 months.
          </li>
          <li>We use sensitive personal information only to provide the Service, as permitted by law.</li>
          <li>
            California &ldquo;Shine the Light&rdquo;: we do not disclose personal information to third parties for
            their own direct marketing.
          </li>
          <li>We do not knowingly sell personal information of consumers under 16.</li>
        </List>
      </Section>

      <Section id="signals" n={++n} title="Do Not Track and Global Privacy Control">
        <p>
          Tally does not track you across other websites. If your browser sends a Global Privacy Control (GPC) or Do
          Not Track signal, we treat it as a request to opt out and do not send analytics events from that browser.
        </p>
      </Section>

      <Section id="cookies" n={++n} title="Cookies">
        <p>
          We use only cookies and similar storage that are needed to sign you in, keep the Service secure and remember
          your theme choice. We do not use advertising or cross-site tracking cookies. The full list is in the{" "}
          <Link href="/cookies" className="link">Cookie Policy</Link>.
        </p>
      </Section>

      <Section id="security" n={++n} title="Security">
        <p>We protect your information with measures appropriate to its sensitivity, including:</p>
        <List>
          <li>encryption in transit (HTTPS with HSTS) for every connection, and encryption at rest by our database provider;</li>
          <li>machine tokens stored only as SHA-256 hashes, passwords stored only as salted hashes, and OAuth tokens stored encrypted;</li>
          <li>download checksums verified by the installer before the agent is installed;</li>
          <li>rate limiting, framing protection and strict scoping of every request to the signed-in account.</li>
        </List>
        <p>
          No system is completely secure. If a security incident affects your personal information, we will notify you
          and the relevant authorities as required by applicable law. Please report security issues to <Mail />.
        </p>
      </Section>

      <Section id="children" n={++n} title="Children">
        <p>
          Tally is a tool for developers and is not directed to children. You must be at least {LEGAL.minAge} years old
          to use it. We do not knowingly collect personal information from anyone under {LEGAL.minAge}. If you believe a
          child has given us personal information, contact <Mail /> and we will delete it.
        </p>
      </Section>

      <Section id="changes" n={++n} title="Changes to this policy">
        <p>
          We may update this policy as the Service changes or the law requires. We will post the new version here and
          change the &ldquo;Last updated&rdquo; date. If a change is material, we will tell you by email or with a
          notice in the dashboard before it takes effect. We will not use personal information collected under this
          policy in a materially different way without your consent where the law requires it.
        </p>
      </Section>

      <Section id="contact" n={++n} title="Contact">
        <p>
          {LEGAL.operator}
          <br />
          {LEGAL.state}, {LEGAL.country}
          <br />
          Email: <Mail />
        </p>
      </Section>
    </LegalPage>
  );
}
