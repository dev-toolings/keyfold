import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

/** Writes /sw.js: src/sw.js with the list of files to keep, and a version that changes with any of them. */
function serviceWorker(): Plugin {
  const read = (path: string) => readFileSync(new URL(path, import.meta.url));
  return {
    name: "keyfold-service-worker",
    apply: "build",
    generateBundle: {
      order: "post",
      handler(_, bundle) {
        const publicFiles = readdirSync(new URL("public", import.meta.url), { recursive: true, withFileTypes: true })
          .filter((entry) => entry.isFile() && entry.name !== "robots.txt")
          .map((entry) => `${entry.parentPath}/${entry.name}`.split("/public/").pop() as string);
        const assets = Object.keys(bundle).filter((name) => name.startsWith("assets/") && !name.endsWith(".map"));
        const shell = ["/", ...[...publicFiles, ...assets].sort().map((name) => `/${name}`)];
        const source = read("src/sw.js").toString();
        const hash = createHash("sha256").update(source).update(read("index.html")).update(shell.join());
        for (const name of publicFiles.sort()) hash.update(read(`public/${name}`));
        const version = `keyfold-${hash.digest("hex").slice(0, 12)}`;
        this.emitFile({
          type: "asset",
          fileName: "sw.js",
          source: `const VERSION = ${JSON.stringify(version)};\nconst SHELL = ${JSON.stringify(shell)};\n${source}`,
        });
      },
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), serviceWorker()],
  // Resolves the "@/*" alias from tsconfig.json paths.
  resolve: { tsconfigPaths: true },
  server: {
    // Same variable as the CLI: point both at another vault server if needed.
    proxy: { "/api": process.env.KEYFOLD_SERVER ?? "http://127.0.0.1:8717" },
  },
});
