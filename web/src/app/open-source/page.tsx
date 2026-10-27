import type { Metadata } from "next";
import { pageSeo } from "@/lib/seo";
import Link from "next/link";
import { LegalPage, Mail, Section, Table } from "@/components/legal";

const TITLE = "Open-source notices";
const DESCRIPTION = "Third-party open-source software included in the Tally agent and website, and their licenses.";

export const metadata: Metadata = {
  title: TITLE,
  description: DESCRIPTION,
  ...pageSeo("/open-source", TITLE, DESCRIPTION),
};

const AGENT: [string, string, string][] = [
  ["Go standard library and runtime", "The Go Authors", "BSD 3-Clause"],
  ["CodexBar (portions of provider integrations)", "Peter Steinberger", "MIT"],
  ["github.com/dustin/go-humanize", "Dustin Sallings", "MIT"],
  ["github.com/google/uuid", "Google Inc.", "BSD 3-Clause"],
  ["github.com/mattn/go-isatty", "Yasuhiro Matsumoto", "MIT"],
  ["github.com/ncruces/go-strftime", "Nuno Cruces", "MIT"],
  ["github.com/remyoudompheng/bigfft", "The Go Authors", "BSD 3-Clause"],
  ["golang.org/x/sys", "The Go Authors", "BSD 3-Clause"],
  ["modernc.org/libc (includes musl libc and other components)", "The Libc Authors and others", "BSD 3-Clause; MIT and others for bundled components"],
  ["modernc.org/mathutil", "The Mathutil Authors", "BSD 3-Clause"],
  ["modernc.org/memory", "The Memory Authors and others", "BSD 3-Clause and others"],
  ["modernc.org/sqlite (includes SQLite and sqlite-vec)", "The Sqlite Authors; SQLite is public domain; Alex Garcia", "BSD 3-Clause; public domain; MIT"],
];

const WEB: [string, string][] = [
  ["Next.js", "MIT"],
  ["React and React DOM", "MIT"],
  ["Better Auth", "MIT"],
  ["Drizzle ORM", "Apache 2.0"],
  ["Neon serverless driver", "MIT"],
  ["Zod", "MIT"],
  ["web-push", "MPL 2.0"],
  ["Resend Node.js SDK", "MIT"],
  ["Vercel Analytics", "MIT"],
  ["Tailwind CSS", "MIT"],
  ["Space Grotesk and JetBrains Mono fonts", "SIL Open Font License 1.1"],
];

export default function OpenSourcePage() {
  let n = 0;
  return (
    <LegalPage
      title="Open-source notices"
      current="/open-source"
      toc={[]}
      intro={
        <p>
          Tally is built with open-source software. We are grateful to its authors. The components below are used under
          their own licenses, which apply to those components instead of our{" "}
          <Link href="/terms" className="link">Terms of Service</Link>.
        </p>
      }
    >
      <Section id="agent" n={++n} title="Tally agent (tally binary)">
        <p>
          The full copyright notices and license texts are in{" "}
          <a href="/legal/third-party-notices.txt" className="link">third-party-notices.txt</a>, in the{" "}
          <code>THIRD_PARTY_NOTICES.txt</code> file inside every download, and printed by{" "}
          <code className="kbd">tally licenses</code>.
        </p>
        <Table head={["Component", "Copyright holder", "License"]} rows={AGENT.map((r) => [...r])} />
      </Section>

      <Section id="web" n={++n} title="Website and dashboard">
        <p>
          The website uses these open-source packages, among others. Their license texts are included in the packages
          published on npm and in their source repositories.
        </p>
        <Table head={["Component", "License"]} rows={WEB.map((r) => [...r])} />
      </Section>

      <Section id="contact" n={++n} title="Questions">
        <p>
          If you believe a notice is missing or incorrect, email <Mail /> and we will fix it.
        </p>
      </Section>
    </LegalPage>
  );
}
