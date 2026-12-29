// Short product summary for answer engines, built from the page content so it cannot drift.
import { CONTENT } from "@/content/landing";
import { PAGES } from "@/content/pages";
import { DOCS_URL, PAGE_URL, plainText, README_URL } from "@/lib/llms";
import { docPath } from "@/lib/seo";
import { REPO_URL, SITE_URL } from "@/lib/site";

// Without it, output: "export" refuses the route at build time.
export const dynamic = "force-static";

export function GET(): Response {
  return plainText([
    "# Keyfold",
    "",
    `> ${CONTENT.en.definition}`,
    "",
    "Items (passwords, API tokens, SSH passphrases, notes) are encrypted with age (hybrid post-quantum identity built on ML-KEM-768, protected by the master password through scrypt) on the operator's own machine. Keyfold has a Go server, a Go command line tool (`kf`) with an MCP server for AI agents, and a React web UI. The server stores encrypted vault items and attachments.",
    "",
    "Encryption happens in the browser or in the CLI. An isolated client can use approved services through `kf mcp -agent` with only its session socket. Keep trusted credentials and owner controls outside the agent runtime. The server speaks plain HTTP and listens on loopback by default. Other devices connect through a TLS reverse proxy on the same machine. Declare the proxy host with `-allowed-hosts`, preserve `Host` and append the client IP to `X-Forwarded-For`.",
    "",
    "## Product page",
    "",
    `- [Product page (French)](${PAGE_URL.fr}): features, security model, FAQ`,
    `- [Product page (English)](${PAGE_URL.en}): same content in English`,
    `- [Full description for language models](${SITE_URL}/llms-full.txt): a self-contained factual summary in English`,
    "",
    "## Documentation",
    "",
    `- [Restricted MCP access](${DOCS_URL}/agent-access.md) covers profiles, catalog changes and approvals. Available from source revision 215104c, after v0.1.1.`,
    "",
    ...PAGES.map((page) => {
      const en = page.content.en;
      return `- [${en.h1}](${SITE_URL}${docPath(page, "en")}): ${en.description} French version: ${SITE_URL}${docPath(page, "fr")}`;
    }),
    "",
    "## Source and documentation",
    "",
    `- [GitHub repository](${REPO_URL}): Go server, CLI, MCP server and web UI source code`,
    `- [README](${README_URL}): what Keyfold is, quickstart for an AI agent, install, what is not done`,
    `- [Documentation](${DOCS_URL}): server, CLI commands, MCP tools, agent setup, security model, threat model, backup and restore`,
    "",
    "## Optional",
    "",
    "- [age encryption](https://age-encryption.org): the file encryption format and tool the vault is built on",
  ]);
}
