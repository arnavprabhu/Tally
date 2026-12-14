import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { Caps, ContactBlock, LegalPage, List, Mail, Section } from "@/components/legal";
import { LEGAL } from "@/lib/legal";

const TITLE = "Terms of Service";
const DESCRIPTION = "The terms that apply when you use Tally, the tally agent and the dashboard.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/terms", TITLE, DESCRIPTION),
};

const TOC: [string, string][] = [
  ["agreement", "Agreement"],
  ["eligibility", "Who can use Tally"],
  ["account", "Your account"],
  ["service", "The Service"],
  ["agent", "The Tally agent"],
  ["providers", "Third-party AI providers"],
  ["estimates", "Cost estimates and alerts"],
  ["use", "Acceptable use"],
  ["your-data", "Your data"],
  ["feedback", "Feedback"],
  ["ip", "Our intellectual property"],
  ["termination", "Suspension and termination"],
  ["disclaimers", "Disclaimers"],
  ["liability", "Limitation of liability"],
  ["indemnity", "Indemnification"],
  ["law", "Governing law and disputes"],
  ["changes", "Changes to these Terms"],
  ["general", "General"],
  ["contact", "Contact"],
];

export default function TermsPage() {
  let n = 0;
  return (
    <LegalPage
      title="Terms of Service"
      current="/terms"
      toc={TOC}
      intro={
        <p>
          These Terms of Service (&ldquo;Terms&rdquo;) are a legal agreement between you and {LEGAL.operator} (&ldquo;Tally&rdquo;,
          &ldquo;we&rdquo;, &ldquo;us&rdquo;) for your use of the website and dashboard at {LEGAL.site}, the{" "}
          <code className="kbd">tally</code> agent and installer, and related emails and notifications (the
          &ldquo;Service&rdquo;). Please read them carefully. Sections 13 to 16 limit our liability and explain how
          disputes are handled.
        </p>
      }
    >
      <Section id="agreement" n={++n} title="Agreement">
        <p>
          By creating an account, signing in, installing or running the agent, or otherwise using the Service, you agree
          to these Terms and confirm that you have read the <Link href="/privacy" className="link">Privacy Policy</Link>{" "}
          and <Link href="/cookies" className="link">Cookie Policy</Link>. If you do not agree, do not use the Service.
        </p>
      </Section>

      <Section id="eligibility" n={++n} title="Who can use Tally">
        <p>
          You must be at least {LEGAL.minAge} years old and able to form a binding contract. If you use the Service for
          an organization, you confirm that you are authorized to accept these Terms for it, and &ldquo;you&rdquo;
          includes that organization. You may not use the Service if you are barred from doing so under the laws of the
          United States or your country, including sanctions laws.
        </p>
      </Section>

      <Section id="account" n={++n} title="Your install">
        <List>
          <li>Give accurate information and keep your email address current.</li>
          <li>
            Keep your machine tokens secure, and approve machine sign-in requests only for computers you control. You
            are responsible for activity under your install, including data sent by machines you approved.
          </li>
          <li>
            Tell us promptly at <Mail /> if you suspect unauthorized use. You can revoke any machine at any time on the{" "}
            <Link href="/dashboard/machines" className="link">Machines</Link> page.
          </li>
          <li>One person per account. Do not share your account or create accounts by automated means.</li>
        </List>
      </Section>

      <Section id="service" n={++n} title="The Service">
        <p>
          Tally is currently provided free of charge. We may add, change or remove features, set usage limits, or stop
          offering the Service, and we will give reasonable notice of significant changes where practicable. We do not
          promise that the Service will be available at any particular time or without interruption, and we do not
          provide a service-level agreement. If we ever introduce paid features, we will present their terms and prices
          before you are charged, and nothing will be charged without your agreement.
        </p>
      </Section>

      <Section id="agent" n={++n} title="The Tally agent">
        <p>
          Subject to these Terms, we grant you a personal, limited, non-exclusive, non-transferable, revocable license to
          download, install and run the agent on computers that you own or control, solely to use the Service. You may
          not sell, rent, sublicense or redistribute the agent, or modify, decompile or reverse engineer it, except to
          the extent the law allows despite this restriction.
        </p>
        <p>
          The agent includes open-source components that are licensed to you under their own licenses, listed on the{" "}
          <Link href="/open-source" className="link">open-source notices</Link> page and printed by{" "}
          <code className="kbd">tally licenses</code>. Nothing in these Terms limits your rights under those licenses.
        </p>
        <p>
          The agent reads usage data stored on your computer and, for some providers, uses credentials you supply to
          query those providers, as described in the <Link href="/privacy#agent" className="link">Privacy Policy</Link>{" "}
          and the <Link href="/docs" className="link">docs</Link>. You choose which providers it reads and can stop or
          uninstall it at any time. Updates are installed only when you run the installer or{" "}
          <code className="kbd">tally update</code>.
        </p>
      </Section>

      <Section id="providers" n={++n} title="Third-party AI providers">
        <p>
          Tally is an independent service. It is not affiliated with, endorsed by or sponsored by Anthropic, OpenAI,
          GitHub, Google, Microsoft, Cursor or any other provider whose usage it can track. Their names and marks belong
          to their respective owners and are used only to identify the services Tally works with.
        </p>
        <p>
          When you connect a provider account, supply its credentials, or let the agent read it, you are responsible
          for making sure you are allowed to do so and that your use complies with that provider&rsquo;s terms. Only
          connect accounts you own or are authorized to access. Providers can change their products, data formats or
          terms at any time, which may stop Tally from reporting data correctly. We are not responsible for third-party
          services or for any action a provider takes regarding your account with it.
        </p>
      </Section>

      <Section id="estimates" n={++n} title="Cost estimates and alerts">
        <p>
          Costs, &ldquo;API-equivalent&rdquo; values, plan-limit percentages and other figures shown by Tally are
          estimates based on data reported by your tools and providers and on published price lists. They may be
          incomplete, delayed or wrong, and they are not invoices. Always rely on your provider&rsquo;s own billing and
          usage pages for billing, budgeting, accounting or tax purposes. Alerts and notifications may be delayed or not
          delivered. Tally is not financial, accounting or tax advice.
        </p>
      </Section>

      <Section id="use" n={++n} title="Acceptable use">
        <p>You agree not to:</p>
        <List>
          <li>use the Service in violation of any law or anyone else&rsquo;s rights;</li>
          <li>access, or try to access, another person&rsquo;s account, data or provider accounts without permission;</li>
          <li>
            probe, scan or test the vulnerability of the Service, or bypass its security, authentication or rate limits,
            except through responsible disclosure to <Mail />;
          </li>
          <li>interfere with or overload the Service, including by sending excessive, automated or deliberately false data;</li>
          <li>upload malware or content that is unlawful, infringing or that you do not have the right to share;</li>
          <li>use the Service to send spam or to harass anyone;</li>
          <li>resell, sublicense or provide the Service to others as a commercial offering; or</li>
          <li>use the Service in breach of US or other applicable export-control or sanctions laws.</li>
        </List>
      </Section>

      <Section id="your-data" n={++n} title="Your data">
        <p>
          You keep all rights to the data you or your machines send to Tally (&ldquo;Your Data&rdquo;). You give us a
          worldwide, non-exclusive, royalty-free license to host, store, process, copy and display Your Data only as
          needed to provide, secure and support the Service for you. This license ends when Your Data is deleted, except
          for copies in backups, which are deleted on the schedule in the{" "}
          <Link href="/privacy#retention" className="link">Privacy Policy</Link>. You confirm that you have the rights
          needed to send Your Data to us. Our handling of personal information is described in the Privacy Policy.
        </p>
      </Section>

      <Section id="feedback" n={++n} title="Feedback">
        <p>
          If you send us ideas or suggestions, you allow us to use them without restriction or payment to you. You are
          not obliged to send feedback.
        </p>
      </Section>

      <Section id="ip" n={++n} title="Our intellectual property">
        <p>
          The Service, including its software (other than open-source components), design, text, graphics and the Tally
          name and logo, is owned by us and protected by intellectual property laws. Apart from the rights expressly
          granted in these Terms, no rights are transferred to you.
        </p>
      </Section>

      <Section id="termination" n={++n} title="Suspension and termination">
        <p>
          You may stop using the Service at any time and delete your account from{" "}
          <Link href="/dashboard/settings" className="link">Settings</Link>. We may suspend or terminate your access,
          revoke machine tokens or remove data if you breach these Terms, if your use creates a security, legal or
          operational risk, if required by law, or if we stop providing the Service. Where reasonable, we will tell you
          beforehand and give you a chance to export your data. Sections 9 to 18 survive termination, along with any
          other terms that by their nature should survive.
        </p>
      </Section>

      <Section id="disclaimers" n={++n} title="Disclaimers">
        <Caps>
          The Service, including the agent, is provided &ldquo;as is&rdquo; and &ldquo;as available&rdquo;, without
          warranties of any kind, whether express, implied or statutory, including implied warranties of
          merchantability, fitness for a particular purpose, title, non-infringement and accuracy, and any warranties
          arising from course of dealing or usage of trade. We do not warrant that the Service will be uninterrupted,
          secure or error-free, that data or estimates will be accurate or complete, or that defects will be corrected.
        </Caps>
        <p>
          Some jurisdictions do not allow the exclusion of certain warranties, so some of these exclusions may not apply
          to you.
        </p>
      </Section>

      <Section id="liability" n={++n} title="Limitation of liability">
        <Caps>
          To the fullest extent permitted by law, Tally and its operator will not be liable for any indirect,
          incidental, special, consequential, exemplary or punitive damages, or for any loss of profits, revenue, data,
          goodwill or business opportunity, or for charges, overages or account actions by third-party providers,
          arising out of or relating to these Terms or the Service, however caused and even if advised of the
          possibility of such damages. Our total liability for all claims arising out of or relating to these Terms or
          the Service will not exceed the greater of the amount you paid us for the Service in the 12 months before the
          claim arose or fifty US dollars (US$50).
        </Caps>
        <p>
          Nothing in these Terms excludes or limits liability that cannot be excluded or limited under applicable law,
          including liability for fraud, gross negligence, willful misconduct, or death or personal injury caused by
          negligence. If you are a consumer in the European Economic Area, the United Kingdom or Switzerland, we are
          liable under statutory provisions for intent and gross negligence, and for slight negligence only for breach
          of an essential contractual obligation, limited to foreseeable, typical damage.
        </p>
      </Section>

      <Section id="indemnity" n={++n} title="Indemnification">
        <p>
          To the extent permitted by law, you will indemnify and hold harmless Tally and its operator from claims,
          losses and reasonable costs (including legal fees) brought by third parties that arise from your breach of
          these Terms, your violation of law or of a third party&rsquo;s rights (including a provider&rsquo;s terms),
          or Your Data. We will notify you of any such claim and let you participate in its defense.
        </p>
      </Section>

      <Section id="law" n={++n} title="Governing law and disputes">
        <p>
          These Terms are governed by{" "}
          {LEGAL.state
            ? `the laws of the State of ${LEGAL.state} and applicable US federal law`
            : "the laws of the place where the operator of this server is established"}
          , without regard to conflict-of-laws rules. Before filing a claim, you agree to try to resolve the dispute
          informally by contacting <Mail /> with a description of the issue; if it is not resolved within 30 days,
          either party may bring proceedings. Subject to the next sentence, any proceedings will be brought exclusively
          in{" "}
          {LEGAL.state ? `the state or federal courts located in the State of ${LEGAL.state}` : "the courts of that place"},
          and both parties consent to their jurisdiction. If you
          are a consumer living outside the United States, you keep the protection of the mandatory laws of your country
          of residence and may bring proceedings in its courts.
        </p>
      </Section>

      <Section id="changes" n={++n} title="Changes to these Terms">
        <p>
          We may update these Terms. We will post the new version here and change the &ldquo;Last updated&rdquo; date.
          If a change is material, we will notify you by email or in the dashboard at least 14 days before it takes
          effect, unless the change is required by law or needed urgently for security, in which case it applies
          immediately. If you keep using the Service after a change takes effect, you accept the new Terms. If you do not
          agree, stop using the Service and delete your account.
        </p>
      </Section>

      <Section id="general" n={++n} title="General">
        <List>
          <li>
            These Terms, together with the Privacy Policy and Cookie Policy, are the entire agreement between you and us
            about the Service and replace any earlier agreements.
          </li>
          <li>If any provision is found unenforceable, it will be limited to the minimum extent needed and the rest stays in effect.</li>
          <li>Our failure to enforce a provision is not a waiver of our right to do so later.</li>
          <li>
            You may not assign these Terms without our written consent. We may assign them to a successor in connection
            with a transfer of the Service, with notice to you.
          </li>
          <li>There are no third-party beneficiaries of these Terms.</li>
          <li>We are not liable for delays or failures caused by events beyond our reasonable control.</li>
          <li>
            We may send notices to the email address on your account. You can send notices to <Mail />.
          </li>
          <li>These Terms are written in English, which controls if there is a conflict with any translation.</li>
        </List>
      </Section>

      <Section id="contact" n={++n} title="Contact">
        <ContactBlock />
      </Section>
    </LegalPage>
  );
}
