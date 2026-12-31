import { serverOrigin } from "./matching";

if (!Bun.argv[2]) throw Error("Usage: bun apps/extension/build.ts https://vault.example.test");
const origin = serverOrigin(Bun.argv[2]);
const target = Bun.argv[3] ?? "chrome";
if (!["chrome", "edge", "firefox", "safari"].includes(target)) throw Error("Choose chrome, edge, firefox or safari");
const outdir = `${import.meta.dir}/../../bin/extension${target === "chrome" ? "" : `-${target}`}`;
const bundle = await Bun.build({
  entrypoints: [`${import.meta.dir}/popup.ts`],
  target: "browser",
  outdir,
  define: { VAULT_ORIGIN: JSON.stringify(origin) },
});
if (!bundle.success) throw new AggregateError(bundle.logs, "Extension packaging failed");
const manifest = {
  manifest_version: 3,
  ...(target === "firefox"
    ? { browser_specific_settings: { gecko: { id: "keyfold@extension.invalid", strict_min_version: "128.0" } } }
    : {}),
  name: "Keyfold",
  version: "0.1.0",
  description: "Unlock the vault and fill a login on request.",
  action: { default_popup: "popup.html" },
  permissions: ["activeTab", "scripting"],
  host_permissions: [`https://${new URL(origin).hostname}/*`],
  content_security_policy: {
    extension_pages: `default-src 'self'; object-src 'none'; connect-src ${origin}; base-uri 'none'; form-action 'none'`,
  },
};
await Bun.write(`${outdir}/manifest.json`, JSON.stringify(manifest, null, 2));
for (const file of ["popup.html", "popup.css"])
  await Bun.write(`${outdir}/${file}`, Bun.file(`${import.meta.dir}/${file}`));
