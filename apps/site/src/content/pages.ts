import type { Lang } from "@/content/landing";

/**
 * The content pages of the public site, one topic each, in both languages.
 * Every fact comes from the repository README. Text between backticks renders as inline code.
 */
export type PageKey = "security" | "cli" | "mcp" | "self-hosting";

export type Block =
  | { p: string }
  | { list: string[] }
  | { code: string }
  | { table: { head: string[]; rows: string[][] } };

export type Section = { id: string; title: string; blocks: Block[] };

export type PageContent = {
  /** Last path segment: "/securite" in French, "/en/security" in English. */
  slug: string;
  /** Short label for navigation and breadcrumbs. */
  nav: string;
  /** Meta title, under 60 characters, and meta description, under 160. */
  title: string;
  description: string;
  h1: string;
  /** The direct answer: one or two sentences an answer engine can quote alone. */
  lede: string;
  sections: Section[];
};

export type DocPage = {
  key: PageKey;
  /**
   * Date of the last content change (ISO), shown on the page and published as lastmod in the
   * sitemap. Change it with every edit of the page's content, and only then.
   */
  updated: string;
  content: Record<Lang, PageContent>;
};

type Labels = { home: string; docs: string; updated: string; onThisPage: string; related: string };

export const PAGE_LABELS: Record<Lang, Labels> = {
  fr: {
    home: "Accueil",
    docs: "Documentation",
    updated: "Mis à jour le",
    onThisPage: "Sur cette page",
    related: "À lire aussi",
  },
  en: { home: "Home", docs: "Documentation", updated: "Updated on", onThisPage: "On this page", related: "Read next" },
};

const security: DocPage = {
  key: "security",
  updated: "2026-12-23",
  content: {
    en: {
      slug: "security",
      nav: "Security",
      title: "Security model: client-side age encryption | Keyfold",
      description:
        "How Keyfold encrypts secrets with age in the client, what the server stores, how sessions and the TOTP second factor work, and what is not protected yet.",
      h1: "Security model",
      lede: "Keyfold encrypts every secret in the client with age, before it reaches the server. The server stores encrypted files and never sees the master password, the vault identity or a value.",
      sections: [
        {
          id: "encryption",
          title: "How is a secret encrypted?",
          blocks: [
            {
              p: "Encryption happens in the browser or in the `kf` command line, never on the server, with age.",
            },
            {
              list: [
                "The vault identity is a hybrid post-quantum age key, built on ML-KEM-768.",
                "That identity is encrypted with your master password, through the age scrypt recipient.",
                "Each item, its name included, is a separate age file encrypted to that identity.",
                "Attachments are encrypted in the browser with age too, and stored apart in `data/blobs/`.",
              ],
            },
          ],
        },
        {
          id: "server",
          title: "What does the server store and see?",
          blocks: [
            {
              table: {
                head: ["The server stores", "The server never sees"],
                rows: [
                  ["Encrypted item files", "Your master password"],
                  ["Encrypted attachments", "The vault identity"],
                  ["The encrypted identity", "A secret value"],
                  ["The TOTP secret in cleartext, once set up", "An item name"],
                ],
              },
            },
            {
              p: "Each access log line includes the method, path, status, duration, client IP, request ID and matched route pattern when available. It omits raw headers, the body and the query string. An internal error also logs its text, which can include file paths or operating system errors.",
            },
          ],
        },
        {
          id: "master-password",
          title: "Why does the master password matter so much?",
          blocks: [
            {
              p: "Anyone who obtains a copy of the encrypted identity, for example from a stolen disk, can try master passwords offline. The master password protects the identity in that copy.",
            },
            {
              p: "That is why a new vault needs a master password of at least 16 characters, in the web UI and in `kf init`.",
            },
          ],
        },
        {
          id: "sessions",
          title: "How do sessions work?",
          blocks: [
            {
              list: [
                "Protected API routes require a session token. To obtain one, decrypt a random challenge with the vault identity.",
                "A challenge expires after 60 seconds. A web UI session lives 7 days in an HttpOnly cookie; a CLI session expires after 15 minutes of inactivity or 12 hours from creation, whichever comes first. Challenges live in server memory and are lost on restart. Sessions live in the server database, under the SHA-256 of their token, and survive a restart.",
                "The web UI never sees its session token. It keeps the identity for 7 days, encrypted with a browser key that cannot be read out. It tries to clear a copied secret from the clipboard after 30 seconds.",
                "The CLI agent receives the identity through a pipe, never argv or the environment, and serves it on a `0600` socket in a `0700` directory. It exits after its TTL or on `kf lock`.",
              ],
            },
          ],
        },
        {
          id: "totp",
          title: "What does the second factor add?",
          blocks: [
            {
              p: "With TOTP off, the encrypted identity is available only to a loopback client using a loopback host with no forwarding headers. With TOTP on, downloading it requires a valid code or a live session.",
            },
            {
              list: [
                "The server rejects reused TOTP time steps across all clients and keeps the last accepted step in memory. After a restart, a code can be accepted again if it is still within the accepted window.",
                "Five wrong or replayed codes in a row lock TOTP checks for that client for 15 minutes. Each remote IP also has one budget of 60 calls per minute across status, vault creation, identity download, challenge and session routes. Direct loopback requests have a separate TOTP limit and are exempt from the call limit.",
                "The TOTP secret is stored in clear in the database `data/keyfold.db` (mode 0600), because the server must read it alone. TOTP does not protect a stolen disk.",
                "Phone lost: run `keyfold-server -disable-totp -data ./data` on the server machine.",
              ],
            },
          ],
        },
        {
          id: "limits",
          title: "What are the limits to know?",
          blocks: [
            {
              list: [
                "The server speaks plain HTTP and listens on loopback by default. For other devices, use a TLS reverse proxy on the same machine. Declare its host with `-allowed-hosts` and have the proxy preserve `Host` and append the client IP to `X-Forwarded-For`. The server accepts loopback and declared hosts.",
                "`packaging/` includes a container, a Compose example with Caddy and a systemd unit. The backup timer keeps local archives. Copying them off the machine is up to the operator.",
                "Changing the master password re-wraps the same identity: items are not re-encrypted, and an older copy of the data directory still opens with the old password.",
                "The breach check against Have I Been Pwned is off by default. Once allowed in Settings, it runs on request and sends only the first 5 characters of each password's SHA-1.",
                "The threat model in the repository says what each actor can and cannot do (the server, a network attacker, a thief of a backup, a local process, an AI agent, a script on the web UI origin) and lists every known limit: https://github.com/dev-toolings/keyfold/blob/main/docs/threat-model.md",
              ],
            },
          ],
        },
      ],
    },
    fr: {
      slug: "securite",
      nav: "Sécurité",
      title: "Modèle de sécurité : chiffrement age côté client | Keyfold",
      description:
        "Comment Keyfold chiffre vos secrets avec age côté client, ce que le serveur stocke, le rôle des sessions et du TOTP, et ce qui n'est pas encore protégé.",
      h1: "Modèle de sécurité",
      lede: "Keyfold chiffre chaque secret côté client avec age, avant qu'il n'atteigne le serveur. Le serveur stocke des fichiers chiffrés et ne voit jamais ni le mot de passe principal, ni l'identité du coffre, ni aucune valeur.",
      sections: [
        {
          id: "chiffrement",
          title: "Comment un secret est-il chiffré ?",
          blocks: [
            {
              p: "Le chiffrement se fait dans le navigateur ou dans la ligne de commande `kf`, jamais sur le serveur, avec age.",
            },
            {
              list: [
                "L'identité du coffre est une clé age hybride post-quantique, basée sur ML-KEM-768.",
                "Cette identité est chiffrée par votre mot de passe principal, avec le destinataire scrypt de age.",
                "Chaque élément, nom compris, est un fichier age distinct chiffré pour cette identité.",
                "Les pièces jointes sont elles aussi chiffrées avec age dans le navigateur, et rangées à part dans `data/blobs/`.",
              ],
            },
          ],
        },
        {
          id: "serveur",
          title: "Que stocke et que voit le serveur ?",
          blocks: [
            {
              table: {
                head: ["Le serveur stocke", "Le serveur ne voit jamais"],
                rows: [
                  ["Les fichiers chiffrés des éléments", "Votre mot de passe principal"],
                  ["Les pièces jointes chiffrées", "L'identité du coffre"],
                  ["L'identité chiffrée", "La valeur d'un secret"],
                  ["Le secret TOTP en clair, dès sa configuration", "Le nom d'un élément"],
                ],
              },
            },
            {
              p: "Chaque ligne du journal d'accès indique la méthode, le chemin, le statut, la durée, l'adresse IP du client, l'identifiant de requête et, si disponible, le motif de la route. Elle omet les en-têtes bruts, le corps et la chaîne de requête. Une erreur interne est aussi journalisée avec son texte, qui peut inclure des chemins de fichiers ou des erreurs du système.",
            },
          ],
        },
        {
          id: "mot-de-passe-principal",
          title: "Pourquoi le mot de passe principal compte-t-il autant ?",
          blocks: [
            {
              p: "Quiconque obtient une copie de l'identité chiffrée, par exemple sur un disque volé, peut essayer des mots de passe hors ligne. Le mot de passe principal protège l'identité dans cette copie.",
            },
            {
              p: "C'est pourquoi un nouveau coffre exige un mot de passe principal d'au moins 16 caractères, dans l'interface web comme avec `kf init`.",
            },
          ],
        },
        {
          id: "sessions",
          title: "Comment fonctionnent les sessions ?",
          blocks: [
            {
              list: [
                "Les routes protégées de l'API exigent un jeton de session. Pour l'obtenir, déchiffrez un défi aléatoire avec l'identité du coffre.",
                "Un défi expire après 60 secondes. Une session de l'interface web dure 7 jours, dans un cookie HttpOnly ; une session de la CLI expire après 15 minutes d'inactivité ou 12 heures après sa création, au premier des deux délais. Les défis sont gardés en mémoire et disparaissent au redémarrage du serveur. Les sessions sont gardées dans la base du serveur, sous l'empreinte SHA-256 de leur jeton, et survivent à un redémarrage.",
                "L'interface web ne voit jamais son jeton de session. Elle garde l'identité 7 jours, chiffrée par une clé du navigateur qu'on ne peut pas extraire. Elle tente d'effacer un secret copié du presse-papiers après 30 secondes.",
                "L'agent de la CLI reçoit l'identité par un tube, jamais par argv ni par l'environnement, et la sert sur un socket `0600` dans un dossier `0700`. Il s'arrête à la fin de sa durée de vie ou sur `kf lock`.",
              ],
            },
          ],
        },
        {
          id: "totp",
          title: "Qu'apporte le second facteur ?",
          blocks: [
            {
              p: "Sans TOTP, l'identité chiffrée est réservée aux clients en boucle locale qui utilisent un nom d'hôte de boucle locale, sans en-tête de transfert. Avec le TOTP activé, son téléchargement exige un code valide ou une session active.",
            },
            {
              list: [
                "Le serveur refuse de réutiliser un créneau TOTP, tous clients confondus, et garde en mémoire le dernier créneau accepté. Après un redémarrage, un code peut être accepté à nouveau s'il est encore dans la fenêtre admise.",
                "Cinq codes incorrects ou rejoués d'affilée bloquent les vérifications TOTP de ce client pendant 15 minutes. Chaque adresse IP distante dispose aussi de 60 appels par minute au total pour l'état du coffre, sa création, le téléchargement de l'identité, le défi et la session. Les requêtes directes en boucle locale ont une limite TOTP distincte et sont exemptées de la limite d'appels.",
                "Le secret TOTP est stocké en clair dans la base `data/keyfold.db` (mode 0600), car le serveur doit pouvoir le lire seul. Le TOTP ne protège pas un disque volé.",
                "Téléphone perdu : lancez `keyfold-server -disable-totp -data ./data` sur la machine du serveur.",
              ],
            },
          ],
        },
        {
          id: "limites",
          title: "Quelles sont les limites à connaître ?",
          blocks: [
            {
              list: [
                "Le serveur parle HTTP en clair et écoute en boucle locale par défaut. Pour les autres appareils, utilisez un proxy inverse TLS sur la même machine. Déclarez son nom d'hôte avec `-allowed-hosts`. Le proxy doit conserver `Host` et ajouter l'adresse IP du client à `X-Forwarded-For`. Le serveur accepte les noms d'hôte de boucle locale et ceux déclarés.",
                "`packaging/` fournit un conteneur, un exemple Compose avec Caddy et une unité systemd. Le minuteur de sauvegarde conserve des archives locales. Leur copie hors de la machine revient à l'opérateur.",
                "Changer le mot de passe principal ré-enveloppe la même identité : les éléments ne sont pas rechiffrés, et une ancienne copie du dossier de données s'ouvre toujours avec l'ancien mot de passe.",
                "La vérification des fuites auprès de Have I Been Pwned est désactivée par défaut. Une fois autorisée dans les Paramètres, elle s'exécute à la demande et n'envoie que les 5 premiers caractères du SHA-1 de chaque mot de passe.",
                "Le modèle de menace du dépôt (en anglais) dit ce que chaque acteur peut et ne peut pas faire (le serveur, un attaquant réseau, le voleur d'une sauvegarde, un processus local, un agent IA, un script sur l'origine de l'interface web) et liste chaque limite connue : https://github.com/dev-toolings/keyfold/blob/main/docs/threat-model.md",
              ],
            },
          ],
        },
      ],
    },
  },
};

const cli: DocPage = {
  key: "cli",
  updated: "2026-12-29",
  content: {
    en: {
      slug: "cli",
      nav: "CLI",
      title: "kf: the command line for scripts and secrets | Keyfold",
      description:
        "Use kf init to approve a write to an existing .env file. Learn how to run trusted programs, inspect MCP catalogs and revoke agent sessions.",
      h1: "The kf command line",
      lede: "With `kf init`, you can let an isolated agent request a write to an existing `.env` file. For trusted programs, `kf run` passes secrets directly through the environment.",
      sections: [
        {
          id: "folder",
          title: "How do I let an agent put an API key in .env?",
          blocks: [
            {
              p: "Use the CLI from revision `26bfa37` or later and point it at your existing vault. Open the target folder in a trusted terminal. It must already contain a private file such as `.env`, `.env.local` or `.env.development.local` with mode `0600`. Keyfold skips templates such as `.env.example` and never creates a missing destination.",
            },
            { code: "kf init" },
            {
              p: "Pick a variable by number or type its name, such as `STRIPE_SECRET_KEY`. If multiple files qualify, choose one for new bindings. Select a vault item and confirm the destination. You can close the terminal. Each variable gets one attempt within 20 minutes.",
            },
            { code: "kf agent permissions\nkf agent deliver STRIPE_SECRET_KEY" },
            {
              p: "These commands use the folder session. The agent gets a status. Keep its shell and tools isolated from the file and the application that loads it. On Linux, run a headless client with `kf agent run -- PROGRAM` using Bubblewrap. Cancel unused approvals here with `kf agent revoke`.",
            },
          ],
        },
        {
          id: "sessions",
          title: "How do I control a restricted session?",
          blocks: [
            {
              p: "Use the gateway from source revision `215104c` or later. Run these commands on the owner machine. Replace ID with the session ID. The console lets you inspect pending operations and approve one call. Revoke the session when the task ends.",
            },
            { code: "kf agent sessions\nkf agent console ID\nkf agent logs ID\nkf agent revoke ID" },
            {
              p: "Inside the isolated client, `kf agent permissions` lists approved bindings. Use `kf agent invoke NAME` or `kf api SERVICE METHOD PATH` for an exact route. The client needs the session socket in `KF_AGENT_SOCKET`.",
            },
          ],
        },
        {
          id: "install",
          title: "How do I install kf and reach the server?",
          blocks: [
            {
              p: "`kf` runs on Linux and macOS. Each release at https://github.com/dev-toolings/keyfold/releases has one archive per platform, `keyfold_<tag>_<os>_<arch>.tar.gz`, and a `checksums.txt` file. Download both into one directory, check the archive, then extract it:",
            },
            { code: "sha256sum -c --ignore-missing checksums.txt\ntar -xzf keyfold_<tag>_linux_amd64.tar.gz" },
            {
              p: "Each archive also carries a signed build provenance attestation. `gh attestation verify <archive> --repo dev-toolings/keyfold` checks that it came out of this repository's release workflow. To build from source instead:",
            },
            { code: "go build -o bin/kf ./apps/cli" },
            {
              p: "The server URL comes from the `-server` flag, then the `KEYFOLD_SERVER` environment variable, then `http://127.0.0.1:8717`. A URL that is not a loopback address must start with `https://`.",
            },
          ],
        },
        {
          id: "unlock",
          title: "How does unlocking work?",
          blocks: [
            {
              p: "You unlock once, and a local agent keeps the vault open for the commands that follow.",
            },
            {
              list: [
                "On an empty server, `kf init` asks for the master password twice and creates the vault. For remote creation, set `KEYFOLD_INSTALL_TOKEN` to the install token from the server log.",
                "`kf unlock [-ttl 1h]` asks for the master password and, if TOTP is enabled, a code. It decrypts the identity and starts a background agent for this server on `$XDG_RUNTIME_DIR/keyfold/agent-<key>.sock` or, if that variable is unset, on `keyfold-<uid>/agent-<key>.sock` in the temp directory. `<key>` comes from the server URL: each server has its own agent, so a local and a remote vault can be unlocked at the same time.",
                "`kf lock` stops the unlock agent and revokes folder sessions for this server.",
              ],
            },
          ],
        },
        {
          id: "commands",
          title: "Which commands does kf have?",
          blocks: [
            {
              table: {
                head: ["Command", "What it does"],
                rows: [
                  ["`kf get <name>`", "Prints the value to stdout. Refused when stdout is a terminal."],
                  [
                    "`kf set <name> [-kind K] [-note N]`",
                    "Reads the value from stdin. Kinds: `login` (default), `token`, `note`, `identity`, `ssh-key`, `ssh-passphrase`. The old value goes to the item history (20 values kept).",
                  ],
                  [
                    "`kf read kf://<name>/<field>`",
                    "Prints one field: `value` (or `password`), `username`, `note`, `url`, `totp` or a custom field name. Refused on a terminal.",
                  ],
                  [
                    "`kf run -env VAR=kf://<name>/<field> -- cmd`",
                    "Runs `cmd` with the secrets in its environment, never in argv or on disk. Exits with the command's code.",
                  ],
                  [
                    "`kf inject -i template [-o out]`",
                    "Replaces every `{{ kf://name/field }}` of the template. The output file is written `0600`. An unknown reference writes nothing.",
                  ],
                  [
                    "`kf generate [-len 24] [-symbols=false] [-words N]`",
                    "Prints a random password, or a passphrase of `N` words from the EFF large wordlist. Stores nothing: pipe it into `kf set`.",
                  ],
                  ["`kf totp <name>`", "Prints the item's current TOTP code."],
                  [
                    "`kf list`",
                    "Prints name, kind, project and environment in four tab-separated columns. Unset fields leave empty columns. Values are never printed.",
                  ],
                  [
                    "`kf move [-project P] [-env E] <name>...`",
                    "Files items under a project and an environment; values stay untouched.",
                  ],
                  ["`kf rm <name>`", "Deletes an item and its attachments."],
                  [
                    "`kf migrate [-apply]`",
                    "Lists the items stored in an older format; `-apply` rewrites them in the current one.",
                  ],
                  [
                    "`kf rekey`",
                    "Converts a vault made before hybrid keys to a hybrid post-quantum key. Run it again to resume after an interruption, then `kf unlock` on every device.",
                  ],
                  [
                    "`kf ssh-agent [-socket PATH]`",
                    "Serves the SSH keys you allowed on a Unix socket, so `ssh` signs with a key kept in the vault. Keys are read on each request: `kf lock` stops it. `-add <name>`, `-remove <name>` and `-list` choose which SSH key items it serves.",
                  ],
                  [
                    "`kf git-credential get|store|erase`",
                    "Git credential helper. `get` answers from the one login or token item whose address has the scheme and host git asks for. `store` and `erase` change nothing.",
                  ],
                  [
                    "`kf proxy [-listen 127.0.0.1:0] [-- cmd]`",
                    "Forwards requests to the upstreams you declared in `proxy.json` and adds the vault credential on the way out. The calling program holds a throwaway token only.",
                  ],
                ],
              },
            },
          ],
        },
        {
          id: "examples",
          title: "How do I pass a secret to a program?",
          blocks: [
            { p: "Start a program with its database password, without a `.env` file:" },
            { code: "kf run -env DB_PASSWORD=kf://prod-db/password -- ./server" },
            {
              p: "Feed an SSH key passphrase to `ssh-add` through `SSH_ASKPASS`, where `askpass.sh` contains `exec kf get github-key`:",
            },
            { code: "SSH_ASKPASS=./askpass.sh SSH_ASKPASS_REQUIRE=force ssh-add ~/path/to/key" },
          ],
        },
        {
          id: "import-export",
          title: "How do I import from Bitwarden or 1Password?",
          blocks: [
            {
              list: [
                "`kf import -format keyfold|bitwarden-json|1password-1pux|csv <file>` adds the items of an export. CSV reads the Chrome, Firefox, Bitwarden and 1Password headers.",
                "An item already present is skipped; another one with a taken name gets ` (2)`. Payment cards are skipped and listed.",
                "`kf export [-format keyfold|bitwarden-json] [-o file] (-encrypt | -plaintext)` exports every item. `-encrypt` asks a passphrase of at least 16 characters and writes an age file; `-plaintext` must be explicit.",
                "An export is never written to a terminal, and attachments are left out (a warning counts them).",
              ],
            },
          ],
        },
      ],
    },
    fr: {
      slug: "cli",
      nav: "CLI",
      title: "kf : la ligne de commande pour vos scripts | Keyfold",
      description:
        "Autorisez une écriture dans un .env existant avec kf init. Lancez vos programmes, examinez les catalogues MCP et révoquez les sessions des agents.",
      h1: "La ligne de commande kf",
      lede: "Avec `kf init`, vous pouvez autoriser un agent isolé à demander une écriture dans un fichier `.env` existant. Pour les programmes de confiance, `kf run` transmet les secrets directement dans l’environnement.",
      sections: [
        {
          id: "dossier",
          title: "Comment laisser un agent ajouter une clé API dans .env ?",
          blocks: [
            {
              p: "Utilisez la CLI à partir de la révision `26bfa37` et connectez-la à votre coffre existant. Ouvrez le dossier cible dans votre terminal de confiance. Il doit déjà contenir un fichier privé en mode `0600`, par exemple `.env`, `.env.local` ou `.env.development.local`. Keyfold ignore les modèles comme `.env.example` et ne crée jamais de fichier de destination.",
            },
            { code: "kf init" },
            {
              p: "Choisissez un numéro ou tapez le nom d’une variable, par exemple `STRIPE_SECRET_KEY`. Si plusieurs fichiers conviennent, choisissez celui des nouvelles associations. Sélectionnez un élément du coffre et confirmez la destination. Vous pouvez fermer le terminal. L’agent dispose de 20 minutes pour faire un essai par variable.",
            },
            { code: "kf agent permissions\nkf agent deliver STRIPE_SECRET_KEY" },
            {
              p: "Ces commandes utilisent la session du dossier. L’agent reçoit un statut. Isolez son terminal et ses outils du fichier et de l’application qui le charge. Sous Linux, `kf agent run -- PROGRAMME` lance un client sans interface avec Bubblewrap. Pour retirer les autorisations restantes de ce dossier, lancez `kf agent revoke`.",
            },
          ],
        },
        {
          id: "sessions",
          title: "Comment contrôler une session restreinte ?",
          blocks: [
            {
              p: "Utilisez la passerelle depuis la révision `215104c` ou une version ultérieure. Sur le poste propriétaire, remplacez ID par l’identifiant de session. La console permet d’inspecter les demandes et d’autoriser un appel. Révoquez la session à la fin de la tâche.",
            },
            { code: "kf agent sessions\nkf agent console ID\nkf agent logs ID\nkf agent revoke ID" },
            {
              p: "Dans le client isolé, `kf agent permissions` liste les opérations autorisées. Utilisez `kf agent invoke NAME` ou `kf api SERVICE METHOD PATH` pour une route précise. Le client utilise le socket de session indiqué dans `KF_AGENT_SOCKET`.",
            },
          ],
        },
        {
          id: "installation",
          title: "Comment installer kf et joindre le serveur ?",
          blocks: [
            {
              p: "`kf` fonctionne sous Linux et macOS. Chaque version publiée sur https://github.com/dev-toolings/keyfold/releases propose une archive par plateforme, `keyfold_<tag>_<os>_<arch>.tar.gz`, et un fichier `checksums.txt`. Téléchargez les deux dans le même dossier, vérifiez l'archive, puis extrayez-la :",
            },
            { code: "sha256sum -c --ignore-missing checksums.txt\ntar -xzf keyfold_<tag>_linux_amd64.tar.gz" },
            {
              p: "Chaque archive porte aussi une attestation de provenance signée. `gh attestation verify <archive> --repo dev-toolings/keyfold` vérifie qu'elle sort bien du workflow de release de ce dépôt. Pour compiler depuis les sources à la place :",
            },
            { code: "go build -o bin/kf ./apps/cli" },
            {
              p: "L'adresse du serveur vient de l'option `-server`, puis de la variable d'environnement `KEYFOLD_SERVER`, puis de `http://127.0.0.1:8717`. Une adresse qui n'est pas en boucle locale doit commencer par `https://`.",
            },
          ],
        },
        {
          id: "deverrouillage",
          title: "Comment fonctionne le déverrouillage ?",
          blocks: [
            {
              p: "Vous déverrouillez une fois, puis un agent local garde le coffre ouvert pour les commandes suivantes.",
            },
            {
              list: [
                "Sur un serveur vierge, `kf init` demande deux fois le mot de passe principal et crée le coffre. Pour une création à distance, définissez `KEYFOLD_INSTALL_TOKEN` avec le jeton d'installation du journal du serveur.",
                "`kf unlock [-ttl 1h]` demande le mot de passe principal et, si le TOTP est activé, un code. La commande déchiffre l'identité et lance un agent en arrière-plan pour ce serveur sur `$XDG_RUNTIME_DIR/keyfold/agent-<key>.sock` ou, si cette variable est absente, sur `keyfold-<uid>/agent-<key>.sock` dans le dossier temporaire. `<key>` dépend de l'URL du serveur : chaque serveur a son agent, donc un coffre local et un coffre distant peuvent être déverrouillés en même temps.",
                "`kf lock` arrête l’agent de déverrouillage et révoque les sessions de dossier de ce serveur.",
              ],
            },
          ],
        },
        {
          id: "commandes",
          title: "Quelles commandes propose kf ?",
          blocks: [
            {
              table: {
                head: ["Commande", "Ce qu'elle fait"],
                rows: [
                  ["`kf get <name>`", "Écrit la valeur sur la sortie standard. Refusée si la sortie est un terminal."],
                  [
                    "`kf set <name> [-kind K] [-note N]`",
                    "Lit la valeur sur l'entrée standard. Types : `login` (par défaut), `token`, `note`, `identity`, `ssh-key`, `ssh-passphrase`. L'ancienne valeur rejoint l'historique de l'élément (20 valeurs gardées).",
                  ],
                  [
                    "`kf read kf://<name>/<field>`",
                    "Écrit un seul champ : `value` (ou `password`), `username`, `note`, `url`, `totp` ou le nom d'un champ personnalisé. Refusée dans un terminal.",
                  ],
                  [
                    "`kf run -env VAR=kf://<name>/<field> -- cmd`",
                    "Lance `cmd` avec les secrets dans son environnement, jamais dans argv ni sur le disque. Se termine avec le code de sortie de la commande.",
                  ],
                  [
                    "`kf inject -i template [-o out]`",
                    "Remplace chaque `{{ kf://name/field }}` du modèle. Le fichier de sortie est écrit en `0600`. Une référence inconnue n'écrit rien.",
                  ],
                  [
                    "`kf generate [-len 24] [-symbols=false] [-words N]`",
                    "Affiche un mot de passe aléatoire, ou une phrase de passe de `N` mots tirés de la grande liste EFF. Ne stocke rien : redirigez-le vers `kf set`.",
                  ],
                  ["`kf totp <name>`", "Affiche le code TOTP courant de l'élément."],
                  [
                    "`kf list`",
                    "Affiche le nom, le type, le projet et l'environnement dans quatre colonnes séparées par des tabulations. Les champs absents laissent des colonnes vides. Les valeurs ne sont jamais affichées.",
                  ],
                  [
                    "`kf move [-project P] [-env E] <name>...`",
                    "Range des éléments dans un projet et un environnement, sans toucher aux valeurs.",
                  ],
                  ["`kf rm <name>`", "Supprime un élément et ses pièces jointes."],
                  [
                    "`kf migrate [-apply]`",
                    "Liste les éléments stockés dans un ancien format ; `-apply` les réécrit dans le format courant.",
                  ],
                  [
                    "`kf rekey`",
                    "Convertit un coffre créé avant les clés hybrides vers une clé hybride post-quantique. Relancez-la pour reprendre après une interruption, puis `kf unlock` sur chaque appareil.",
                  ],
                  [
                    "`kf ssh-agent [-socket PATH]`",
                    "Sert sur un socket Unix les clés SSH que vous avez autorisées : `ssh` signe avec une clé gardée dans le coffre. Les clés sont lues à chaque requête : `kf lock` l'arrête. `-add <nom>`, `-remove <nom>` et `-list` choisissent les clés SSH servies.",
                  ],
                  [
                    "`kf git-credential get|store|erase`",
                    "Assistant d'identifiants pour git. `get` répond avec le seul identifiant ou jeton dont l'adresse a le schéma et l'hôte demandés par git. `store` et `erase` ne modifient rien.",
                  ],
                  [
                    "`kf proxy [-listen 127.0.0.1:0] [-- cmd]`",
                    "Transmet les requêtes vers les services déclarés dans `proxy.json` et ajoute l'identifiant du coffre à la sortie. Le programme appelant ne détient qu'un jeton jetable.",
                  ],
                ],
              },
            },
          ],
        },
        {
          id: "exemples",
          title: "Comment passer un secret à un programme ?",
          blocks: [
            { p: "Lancer un programme avec le mot de passe de sa base, sans fichier `.env` :" },
            { code: "kf run -env DB_PASSWORD=kf://prod-db/password -- ./server" },
            {
              p: "Fournir la phrase de passe d'une clé SSH à `ssh-add` via `SSH_ASKPASS`, où `askpass.sh` contient `exec kf get github-key` :",
            },
            { code: "SSH_ASKPASS=./askpass.sh SSH_ASKPASS_REQUIRE=force ssh-add ~/path/to/key" },
          ],
        },
        {
          id: "import-export",
          title: "Comment importer depuis Bitwarden ou 1Password ?",
          blocks: [
            {
              list: [
                "`kf import -format keyfold|bitwarden-json|1password-1pux|csv <file>` ajoute les éléments d'un export. Le CSV lit les en-têtes de Chrome, Firefox, Bitwarden et 1Password.",
                "Un élément déjà présent est ignoré ; un autre dont le nom est pris reçoit le suffixe ` (2)`. Les cartes de paiement sont ignorées et listées.",
                "`kf export [-format keyfold|bitwarden-json] [-o file] (-encrypt | -plaintext)` exporte tous les éléments. `-encrypt` demande une phrase de passe d'au moins 16 caractères et écrit un fichier age ; `-plaintext` doit être demandé explicitement.",
                "Un export n'est jamais écrit dans un terminal, et les pièces jointes sont laissées de côté (un avertissement les compte).",
              ],
            },
          ],
        },
      ],
    },
  },
};

const mcp: DocPage = {
  key: "mcp",
  updated: "2026-12-29",
  content: {
    en: {
      slug: "mcp",
      nav: "MCP",
      title: "MCP gateway for AI agents | Keyfold",
      description:
        "Connect APIs and MCP tools through one restricted session. Choose which operations an isolated agent may call and approve changes to monitored tools.",
      h1: "One MCP connection for your services",
      lede: "An isolated agent can check a pull request without receiving your GitHub token. In `kf mcp -agent`, Keyfold authenticates the request and returns only the fields you chose.",
      sections: [
        {
          id: "folder",
          title: "How does MCP use a local folder?",
          blocks: [
            {
              p: "Use revision `26bfa37` or later. Set `KEYFOLD_SERVER` to the same vault for the CLI and the MCP client. Run `kf init` in the folder containing an existing private file such as `.env.local` (mode `0600`). Approve the variable, vault item and destination. Removing the selected file blocks delivery.",
            },
            {
              p: "Configure the MCP client to run `kf mcp -agent` in that folder. Use `search` to see the approved operations and send this request to `execute`.",
            },
            { code: 'return kf.deliver({name: "env.STRIPE_SECRET_KEY"})' },
            {
              p: "MCP and the CLI share one use per selected variable. The agent gets a status. Keep its shell away from the destination and the application. On Linux, `kf agent run -- kf mcp -agent` starts the MCP process in Bubblewrap after approval.",
            },
          ],
        },
        {
          id: "session",
          title: "How do I connect an isolated agent?",
          blocks: [
            {
              p: "The gateway is available in the source tree from commit `215104c`. The v0.1.1 archives predate it. Use a matching CLI and web UI.",
            },
            {
              p: "On the AI page, create a profile with one rule per operation. Name a GET request `github.pr`, fix its path to one pull request and allow only `state` and `draft`. Set a duration and call limit. Save the profile as `agent.json` on your machine.",
            },
            { code: "chmod 600 agent.json\nkf unlock\nkf agent serve -profile agent.json" },
            {
              p: "For monitored tools, review the catalog below before starting the session. Mount only the returned session socket at `/run/session.sock` in the isolated runtime. Keep your home, profile, unlock socket and owner socket out of reach. Register this stdio command in the client.",
            },
            { code: "KF_AGENT_SOCKET=/run/session.sock kf mcp -agent" },
            {
              p: "The agent discovers authorized operations with `search` and calls them with `execute`. This example returns the state and draft flag of the selected pull request.",
            },
            { code: 'return kf.invoke({ name: "github.pr" })' },
          ],
        },
        {
          id: "changes",
          title: "What happens when an MCP tool changes?",
          blocks: [
            {
              p: "Choose a trusted HTTPS endpoint, a tool and fixed public arguments. Set `catalog` to `mcp`. Generate a report on the owner machine and open it under Integrations on the AI page. The browser reads the report locally.",
            },
            {
              code: "kf mcp validate -profile agent.json\nkf mcp list -profile agent.json\nkf mcp diff -profile agent.json > report.json",
            },
            {
              p: "Review the changes. Replace REVISION with the exact digest you inspected. Keyfold checks it again before saving a private local record of names and fingerprints.",
            },
            { code: "kf mcp sync -profile agent.json -approve REVISION\nkf mcp status -profile agent.json" },
            {
              p: "Keyfold listens for notifications, checks the catalog every minute and rechecks before monitored calls. A missing or changed definition blocks that operation. New tools require explicit profile rules. After approval, an existing rule can resume in the same session. Editing the profile requires a new session.",
            },
          ],
        },
        {
          id: "approval",
          title: "Does every call require a password?",
          blocks: [
            {
              p: "Unlock once on the owner machine for private services. For sensitive rules, inspect the exact action in `kf agent console ID` and approve or deny it. After approval the agent retries the same operation once. Revocation blocks subsequent calls. Work already sent may finish.",
            },
            {
              p: "Use trusted providers and safe result fields. A program running as your user on the unlocked machine could access the vault directly. Linux users can isolate a headless command with Bubblewrap. Coding agents need an isolated workspace with its own network policy.",
            },
          ],
        },
        {
          id: "tools",
          title: "Which functions manage the vault?",
          blocks: [
            {
              p: "Vault maintenance uses `kf mcp` or `kf mcp -deposit`. Both expose `search` and `execute`. The JavaScript interpreter sees only `kf` and `console.log`. Scripts have a 30 second limit and 64 KiB of output. The following functions belong to the maintenance modes.",
            },
            {
              table: {
                head: ["Function", "What it returns or does"],
                rows: [
                  [
                    "`kf.listItems()`",
                    "The name, kind, optional project and environment, and creation and last modification dates of each item. With a deposit key: the same without dates, from a catalog the web UI writes for the key.",
                  ],
                  [
                    "`kf.generateItem({name, kind})`",
                    "Creates an item holding a random secret, generated and encrypted locally. It refuses a name that already exists. With a deposit key, it refuses a name of the catalog, and the item is deposited: a new name enters the vault when you open it in the web UI, a taken one waits for your choice.",
                  ],
                  [
                    "`kf.importEnv({source, keys})`",
                    "Copies variables of a remote env file into items named `<source>.<KEY>`. Declare the source in `~/.config/keyfold/sources.json` and set optional `project` and `environment` fields for new items. Allowed environments are `prod`, `preprod`, and `local`. Items with an environment use encrypted format v5. kf reads the file over ssh, encrypts the values locally, and returns a status per key only. It never overwrites an item. With a deposit key, the items are deposited: a new name enters the vault when you open it in the web UI, a name that holds another value waits for your choice.",
                  ],
                  [
                    "`kf.importFile({path, name, kind, username, urls, fields, project, environment, replace})`",
                    "Creates one item from a local file (absolute path or `~/...`, 512 KiB at most): a login, token or SSH passphrase stores the file as the secret, a note as its text, an identity reads `KEY=value` lines as custom fields, an SSH key (OpenSSH or PEM, encrypted or not) gets its public key and SHA256 fingerprint. kf reads and encrypts the file locally and returns the name and kind only. `urls` and `fields` are stored as given, such as the servers an SSH key opens. It refuses a name that already exists. With a deposit key, the item is deposited like the others, and `replace: true` proposes a new version of an existing item.",
                  ],
                  [
                    "`kf.pushEnv({target, keys, items, apply, overwrite})`",
                    "Unlocked vault only. Writes vault values into the env file of a source declared with `\"push\": true`, the file Shuttle's host backend reads. Without `apply` nothing is written and each key gets a status: added, unchanged, updated (the file holds an older value of the item), conflict (a value the vault does not know, left alone unless `overwrite` keeps it in the item's history first), missing or refused (other environment, kind, multi-line or unwritable value). Only the lines of the keys change; the file keeps its owner and mode and is replaced in one rename. No value is returned or put on a command line.",
                  ],
                  [
                    "`kf.vaultHealth()`",
                    "Unlocked vault only. What the server stores (item and attachment counts, sizes, free disk space, TOTP, open sessions) and the dashboard indicators as item names: stale, reused, short, weak, website without TOTP.",
                  ],
                ],
              },
            },
          ],
        },
        {
          id: "safety",
          title: "Why can an agent use it without seeing a secret?",
          blocks: [
            {
              p: "Whatever a script returns enters the model's conversation and its transcripts. So no function returns a value or a note, and none deletes an item.",
            },
            {
              p: "The health rules are the same as the web dashboard's: they exist in Go and in TypeScript, and both test suites check the same cases.",
            },
          ],
        },
        {
          id: "setup",
          title: "How do I connect a trusted vault client?",
          blocks: [
            {
              p: "`kf mcp` serves `search` and `execute` on stdin and stdout. It uses the local agent, so run `kf unlock` first. To register it in Claude Code, from the repository, after `make build`:",
            },
            { code: 'claude mcp add keyfold -- "$PWD/bin/kf" mcp' },
            {
              p: "For Codex and Grok Build (the editor named Cursor until 30 November 2026), the repository's `docs/agents.md` gives the same registration in both modes and says where each tool stores the deposit key: https://github.com/dev-toolings/keyfold/blob/main/docs/agents.md",
            },
            {
              p: "Deposit mode: `kf mcp -deposit` serves the same two tools with a deposit key created on the AI page of the web UI instead of the unlocked vault. `kf.generateItem`, `kf.importEnv` and `kf.importFile` encrypt new items for the vault's public key and deposit them; `kf.listItems` reads a catalog of names the web UI writes for the key; `kf.vaultHealth` does not exist. No unlock, and the key cannot read any value. Deposits stay outside the vault until you open it in the web UI: a new name is added, a name whose item does not already hold the deposit waits for your choice (replace, keep both, refuse).",
            },
          ],
        },
        {
          id: "programs",
          title: "How does a program get a secret, then?",
          blocks: [
            {
              p: "Through the command line, not through a tool. `kf run` starts a program with the secrets in its environment, never in argv or on disk, and `kf inject` fills a config template (a file written with `-o` gets mode `0600`).",
            },
            { code: "kf run -env DB_PASSWORD=kf://prod-db/password -- ./server" },
            {
              p: "A program started with `kf run` holds the secret and can print it. When it must only use one, `kf proxy -- command` starts it with a local address and a throwaway token: the proxy adds the vault credential to its API calls on the way out, for the upstreams you declared in `proxy.json`. On a machine where the vault is unlocked, a program that runs commands can still call `kf get` itself.",
            },
            { code: "kf proxy -- ./agent" },
          ],
        },
      ],
    },
    fr: {
      slug: "mcp",
      nav: "MCP",
      title: "Passerelle MCP pour agents IA | Keyfold",
      description:
        "Reliez vos API et outils MCP à un agent isolé. Choisissez ses actions, approuvez les changements d’outils et révoquez sa session.",
      h1: "Une connexion MCP pour vos services",
      lede: "Un agent isolé peut consulter une pull request sans recevoir votre jeton GitHub. Avec `kf mcp -agent`, Keyfold authentifie la requête et renvoie uniquement les champs que vous avez choisis.",
      sections: [
        {
          id: "dossier",
          title: "Comment le MCP utilise-t-il un dossier local ?",
          blocks: [
            {
              p: "Utilisez la révision `26bfa37` ou une version ultérieure. Indiquez la même adresse de coffre dans `KEYFOLD_SERVER` pour la CLI et le client MCP. Lancez `kf init` dans le dossier qui contient déjà un fichier privé comme `.env.local` (mode `0600`). Confirmez la variable, l’élément du coffre et la destination. La suppression du fichier choisi bloque l’écriture.",
            },
            {
              p: "Configurez le client MCP pour lancer `kf mcp -agent` dans ce dossier. Consultez les autorisations avec `search`, puis envoyez cette demande à `execute`.",
            },
            { code: 'return kf.deliver({name: "env.STRIPE_SECRET_KEY"})' },
            {
              p: "Le MCP et la CLI partagent une autorisation à usage unique par variable. L’agent reçoit un statut. Isolez son terminal du fichier et de l’application. Sous Linux, `kf agent run -- kf mcp -agent` lance le processus MCP dans Bubblewrap après votre accord.",
            },
          ],
        },
        {
          id: "session",
          title: "Comment connecter un agent isolé ?",
          blocks: [
            {
              p: "La passerelle est disponible dans les sources depuis le commit `215104c`. Les archives v0.1.1 ne la contiennent pas. Utilisez la CLI et l’interface web de la même révision.",
            },
            {
              p: "Dans la page IA, créez un profil avec une règle par action. Nommez par exemple `github.pr` une requête GET vers une pull request précise et ne retenez que les champs `state` et `draft`. Fixez la durée et le nombre d’appels. Enregistrez le profil sous `agent.json` sur votre poste.",
            },
            { code: "chmod 600 agent.json\nkf unlock\nkf agent serve -profile agent.json" },
            {
              p: "Pour les outils surveillés, approuvez le catalogue ci-dessous avant de lancer la session. Dans l’environnement isolé, montez uniquement le socket de session indiqué par la commande sous `/run/session.sock`. Gardez hors de portée votre dossier personnel, le profil et les sockets de déverrouillage et d’administration. Enregistrez cette commande dans le client MCP.",
            },
            { code: "KF_AGENT_SOCKET=/run/session.sock kf mcp -agent" },
            {
              p: "L’agent découvre ses actions avec `search` et les appelle avec `execute`. Dans cet exemple, il reçoit l’état de la pull request et son statut de brouillon.",
            },
            { code: 'return kf.invoke({ name: "github.pr" })' },
          ],
        },
        {
          id: "changements",
          title: "Que se passe-t-il quand un outil MCP change ?",
          blocks: [
            {
              p: "Choisissez un service HTTPS de confiance, un outil et des arguments publics fixes. Pour activer le suivi, donnez à `catalog` la valeur `mcp`. Générez un rapport puis ouvrez-le dans la rubrique Intégrations de la page IA. Le navigateur lit ce rapport localement.",
            },
            {
              code: "kf mcp validate -profile agent.json\nkf mcp list -profile agent.json\nkf mcp diff -profile agent.json > report.json",
            },
            {
              p: "Examinez les changements et remplacez REVISION par l’empreinte vérifiée. Keyfold la contrôle à nouveau avant d’enregistrer les noms et empreintes dans un fichier local privé.",
            },
            { code: "kf mcp sync -profile agent.json -approve REVISION\nkf mcp status -profile agent.json" },
            {
              p: "Keyfold écoute les notifications, vérifie le catalogue chaque minute et le relit avant chaque appel surveillé. Si une définition change ou disparaît, l’action est suspendue. Tout nouvel outil exige une règle explicite. Après approbation, une règle existante peut reprendre dans la même session. Modifier le profil impose une nouvelle session.",
            },
          ],
        },
        {
          id: "accord",
          title: "Faut-il saisir le mot de passe à chaque appel ?",
          blocks: [
            {
              p: "Pour un service privé, déverrouillez le coffre une fois sur votre poste. L’agent ne peut pas le faire à votre place. Vous pouvez imposer un accord par appel. Vérifiez la demande dans `kf agent console ID`, acceptez-la ou refusez-la. Après accord, l’agent relance la même opération. La révocation bloque les appels suivants. Une opération déjà envoyée peut se terminer.",
            },
            {
              p: "Choisissez des services de confiance et des champs que l’agent peut lire. Un programme lancé sous votre compte sur le poste déverrouillé pourrait lire directement le coffre. Sous Linux, la CLI peut isoler une commande avec Bubblewrap. Pour un agent de développement, prévoyez un environnement isolé avec ses propres règles réseau.",
            },
          ],
        },
        {
          id: "outils",
          title: "Quelles fonctions permettent de gérer le coffre ?",
          blocks: [
            {
              p: "Pour gérer le coffre, utilisez `kf mcp` ou `kf mcp -deposit`. Les deux modes exposent `search` et `execute`. L’interpréteur JavaScript ne voit que `kf` et `console.log`. Chaque script dispose de 30 secondes et de 64 Kio de sortie. Les fonctions ci-dessous concernent ces modes de gestion.",
            },
            {
              table: {
                head: ["Fonction", "Ce qu'elle renvoie ou fait"],
                rows: [
                  [
                    "`kf.listItems()`",
                    "Le nom, le type, le projet et l'environnement s'ils sont renseignés, ainsi que les dates de création et de dernière modification de chaque élément. Avec une clé de dépôt : la même chose sans les dates, depuis un catalogue que l'interface web écrit pour la clé.",
                  ],
                  [
                    "`kf.generateItem({name, kind})`",
                    "Crée un élément contenant un secret aléatoire, généré et chiffré en local. Elle refuse un nom déjà pris. Avec une clé de dépôt, elle refuse un nom du catalogue, et l'élément est déposé : un nouveau nom entre dans le coffre quand vous l'ouvrez dans l'interface web, un nom déjà pris attend votre choix.",
                  ],
                  [
                    "`kf.importEnv({source, keys})`",
                    "Copie les variables d'un fichier env distant dans des éléments nommés `<source>.<KEY>`. Déclarez la source dans `~/.config/keyfold/sources.json` et renseignez les champs facultatifs `project` et `environment` pour les nouveaux éléments. Les environnements autorisés sont `prod`, `preprod` et `local`. Les éléments avec un environnement utilisent le format chiffré v5. kf lit le fichier par ssh, chiffre les valeurs en local et ne renvoie qu'un statut par clé. Elle n'écrase jamais un élément. Avec une clé de dépôt, les éléments sont déposés : un nouveau nom entre dans le coffre quand vous l'ouvrez dans l'interface web, un nom qui porte une autre valeur attend votre choix.",
                  ],
                  [
                    "`kf.importFile({path, name, kind, username, urls, fields, project, environment, replace})`",
                    "Crée un élément à partir d'un fichier local (chemin absolu ou `~/...`, 512 Kio au plus) : un identifiant, un jeton ou une phrase SSH enregistre le fichier comme secret, une note comme son texte, une identité lit des lignes `KEY=value` comme champs personnalisés, une clé SSH (OpenSSH ou PEM, chiffrée ou non) reçoit sa clé publique et son empreinte SHA256. kf lit et chiffre le fichier en local et ne renvoie que le nom et le type. `urls` et `fields` sont enregistrés tels quels, par exemple les serveurs qu'ouvre une clé SSH. Elle refuse un nom déjà pris. Avec une clé de dépôt, l'élément est déposé comme les autres, et `replace: true` propose une nouvelle version d'un élément existant.",
                  ],
                  [
                    "`kf.pushEnv({target, keys, items, apply, overwrite})`",
                    "Coffre déverrouillé seulement. Écrit des valeurs du coffre dans le fichier env d'une source déclarée avec `\"push\": true`, le fichier que lit le backend host de Shuttle. Sans `apply`, rien n'est écrit et chaque clé reçoit un statut : added, unchanged, updated (le fichier porte une ancienne valeur de l'élément), conflict (une valeur inconnue du coffre, laissée en place sauf avec `overwrite`, qui la range d'abord dans l'historique de l'élément), missing ou refused (autre environnement, type, valeur sur plusieurs lignes ou impossible à écrire). Seules les lignes des clés changent ; le fichier garde son propriétaire et son mode et il est remplacé d'un seul renommage. Aucune valeur n'est renvoyée ni passée en ligne de commande.",
                  ],
                  [
                    "`kf.vaultHealth()`",
                    "Coffre déverrouillé seulement. Ce que le serveur stocke (nombre d'éléments et de pièces jointes, tailles, espace disque libre, TOTP, sessions ouvertes) et les indicateurs du tableau de bord, sous forme de noms d'éléments : à renouveler, réutilisé, court, faible, site sans TOTP.",
                  ],
                ],
              },
            },
          ],
        },
        {
          id: "surete",
          title: "Pourquoi un agent peut-il s'en servir sans voir de secret ?",
          blocks: [
            {
              p: "Tout ce qu'un script renvoie entre dans la conversation du modèle et dans ses transcriptions. Aucune fonction ne renvoie donc de valeur ni de note, et aucune ne supprime d'élément.",
            },
            {
              p: "Les règles de l'état du coffre sont celles du tableau de bord web : elles existent en Go et en TypeScript, et les deux suites de tests vérifient les mêmes cas.",
            },
          ],
        },
        {
          id: "installation",
          title: "Comment connecter un client de confiance au coffre ?",
          blocks: [
            {
              p: "`kf mcp` sert `search` et `execute` sur l'entrée et la sortie standard. Il passe par l'agent local : lancez d'abord `kf unlock`. Pour l'enregistrer dans Claude Code, depuis le dépôt, après `make build` :",
            },
            { code: 'claude mcp add keyfold -- "$PWD/bin/kf" mcp' },
            {
              p: "Pour Codex et Grok Build (l'éditeur appelé Cursor jusqu'au 30 novembre 2026), le fichier `docs/agents.md` du dépôt donne le même enregistrement dans les deux modes et indique où chaque outil garde la clé de dépôt : https://github.com/dev-toolings/keyfold/blob/main/docs/agents.md",
            },
            {
              p: "Mode dépôt : `kf mcp -deposit` sert les deux mêmes outils avec une clé de dépôt créée sur la page IA de l'interface web au lieu du coffre déverrouillé. `kf.generateItem`, `kf.importEnv` et `kf.importFile` chiffrent les nouveaux éléments pour la clé publique du coffre et les déposent ; `kf.listItems` lit un catalogue des noms que l'interface web écrit pour la clé ; `kf.vaultHealth` n'existe pas. Pas de déverrouillage, et la clé ne peut lire aucune valeur. Les dépôts restent hors du coffre jusqu'à ce que vous l'ouvriez dans l'interface web : un nouveau nom est ajouté, un nom dont l'élément ne contient pas déjà le dépôt attend votre choix (remplacer, garder les deux, refuser).",
            },
          ],
        },
        {
          id: "programmes",
          title: "Comment un programme reçoit-il un secret, alors ?",
          blocks: [
            {
              p: "Par la ligne de commande, pas par un outil. `kf run` lance un programme avec les secrets dans son environnement, jamais dans argv ni sur le disque, et `kf inject` remplit un modèle de configuration (un fichier écrit avec `-o` reçoit le mode `0600`).",
            },
            { code: "kf run -env DB_PASSWORD=kf://prod-db/password -- ./server" },
            {
              p: "Un programme lancé avec `kf run` détient le secret et peut l'afficher. Quand il doit seulement s'en servir, `kf proxy -- commande` le lance avec une adresse locale et un jeton jetable : le proxy ajoute l'identifiant du coffre à ses appels d'API à la sortie, pour les services que vous avez déclarés dans `proxy.json`. Sur une machine où le coffre est déverrouillé, un programme qui lance des commandes peut toutefois appeler `kf get` lui-même.",
            },
            { code: "kf proxy -- ./agent" },
          ],
        },
      ],
    },
  },
};

const selfHosting: DocPage = {
  key: "self-hosting",
  updated: "2026-12-23",
  content: {
    en: {
      slug: "self-hosting",
      nav: "Self-hosting",
      title: "Self-hosting: run your own secrets vault | Keyfold",
      description:
        "Install Keyfold on Linux, connect over HTTPS, create the vault, back it up, test a restore and update it.",
      h1: "Self-hosting Keyfold",
      lede: "Run Keyfold on a Linux machine you control. Set up HTTPS, create your vault and enable its second factor, then back up your data before your first update.",
      sections: [
        {
          id: "components",
          title: "What do I need?",
          blocks: [
            {
              p: "Use a Linux machine with Docker and Compose, or install the binaries and web UI on a Linux host with systemd. Choose a host name that your devices resolve to the HTTPS endpoint. Replace the example names `vault.example.com` for Caddy and `coffre.exemple.ts.net` for Tailscale with yours.",
            },
          ],
        },
        {
          id: "start",
          title: "How do I install Keyfold?",
          blocks: [
            {
              p: "Find the source and releases at https://github.com/dev-toolings/keyfold. When a version tag is pushed, `.github/workflows/release.yml` publishes GitHub release archives named `keyfold_<tag>_<os>_<arch>.tar.gz` and `checksums.txt`. Choose `linux` or `darwin` and `amd64` or `arm64`. All archives include `kf`. Linux archives also include `keyfold-server`, the built `web/` directory and `packaging/`. The workflow publishes `ghcr.io/dev-toolings/keyfold:<version>` for Linux, with the leading `v` removed from the release tag. The first release is `v0.1.0`. Check an archive with `sha256sum -c --ignore-missing checksums.txt`; each archive and the image also carry a signed build provenance attestation, checked with `gh attestation verify`.",
            },
            {
              p: "With Docker, use `packaging/compose.yml` and the adjacent `Caddyfile`. Set the `vault` service's `image` to the tagged GHCR image, `ghcr.io/dev-toolings/keyfold:0.1.1` for release 0.1.1. If the registry refuses the pull, run `make image` from a clone and keep the kit's local image reference. If the printed tag differs from `dev`, set `VERSION` to the part after `keyfold:`. Keep the same Compose project for setup and updates so it reuses the `vault-data` volume mounted at `/data`.",
            },
            {
              p: "With systemd, put `keyfold-server` at `/usr/local/bin/keyfold-server`, the contents of the built web UI in `/usr/local/share/keyfold/web` and `packaging/keyfold.service` at `/etc/systemd/system/keyfold.service`. The unit keeps the vault in `/var/lib/keyfold`. Put `kf` on the command path of the devices that need it. To build from a clone with Go and Bun installed, run `make install`, `make build` and `make web-build`. Use the binaries from `bin/` and the UI from `apps/web/dist`.",
            },
          ],
        },
        {
          id: "private-access",
          title: "How do I set up private HTTPS access?",
          blocks: [
            {
              p: "Prefer private HTTPS access. Keep Keyfold listening on loopback at `127.0.0.1:8717` and put the HTTPS proxy in the same network namespace. With Compose, Caddy shares the vault's loopback and the kit publishes TCP port 443 for HTTPS. Restrict that port to your private network. Use `KEYFOLD_HOST` to set the Caddy host name and populate `KEYFOLD_ALLOWED_HOSTS`. Use the same host name each time you start the stack.",
            },
            { code: "KEYFOLD_HOST=vault.example.com docker compose -f packaging/compose.yml up -d" },
            {
              p: "Use a name in a DNS zone you control that points at the host's private address, with no DNS proxy. A Let's Encrypt server cannot reach a private address, so Caddy proves the name with the ACME DNS challenge: use a Caddy build with your DNS provider's module (for example `caddy-dns/cloudflare`) and an API token limited to DNS edits on that zone, as described in `packaging/README.md`. Every device then trusts the certificate as it is. With systemd, set `KEYFOLD_ALLOWED_HOSTS` in the installed unit to your HTTPS host name. Run Caddy on the same machine, use the site block from `packaging/Caddyfile` with your host name and point it at `127.0.0.1:8717`. Serve HTTPS on port 443 for the private network only.",
            },
            { code: "sudo systemctl enable --now keyfold.service" },
            {
              p: "On a host installation you can also use Tailscale Serve (`tailscale serve`). Set `KEYFOLD_ALLOWED_HOSTS` to the HTTPS name of the machine on your tailnet, for example `coffre.exemple.ts.net`, and configure Serve to forward private HTTPS traffic to `http://127.0.0.1:8717`. Run both checks below before using it.",
            },
            {
              p: "The proxy must pass the original `Host`, whose name must be listed in `KEYFOLD_ALLOWED_HOSTS`. It must append the connecting client's IP address to `X-Forwarded-For`.",
            },
            {
              p: "If a proxy on the same machine replaces `Host` with the loopback upstream and sends no forwarding headers, Keyfold treats remote requests as local. Remote clients can then create the vault without the install token, bypass per-client rate limits, and retrieve the encrypted identity without enabling TOTP.",
            },
            {
              p: "Caddy's `reverse_proxy`, used in this kit, does both by default. Once Keyfold is running, check both from another device through the proxy before you create the vault. You can send the GET requests by opening the two paths on your HTTPS host in a browser.",
            },
            { p: "1. Send `GET /api/v1/alive`. HTTP 404 confirms that Keyfold treats the request as remote." },
            {
              p: "2. Send `GET /api/v1/status` because the alive probe is logged at debug level. Read the server access log with `docker compose -f packaging/compose.yml logs vault` for Compose or `journalctl -u keyfold` for systemd. The request's `client` field must show the device's IP address, confirming Keyfold uses the forwarded address. `127.0.0.1` or `::1` indicates the proxy's loopback address.",
            },
          ],
        },
        {
          id: "public-access",
          title: "Can I expose Keyfold on the internet?",
          blocks: [
            {
              p: "Use Caddy with a public DNS name and a publicly trusted certificate. Point the name at the proxy's public address and allow inbound TCP 443: Caddy then gets its certificate without the DNS challenge. Keep the same upstream and allowed host and run the two proxy checks before creating the vault.",
            },
            {
              p: "This exposes the web UI and API to anyone on the internet. Protected API routes still require a session. Remote unlock requires TOTP so a client must present a valid code or already have a live session to download the encrypted identity. A copy of that identity allows offline guesses of your master password.",
            },
          ],
        },
        {
          id: "vault",
          title: "How do I create and unlock the vault?",
          blocks: [
            {
              p: "Set a master password of at least 16 characters. Create the vault in the web UI on the server machine, then scan the QR code with your authenticator and confirm with a code. You can also enable the second factor later in Settings on the server machine. While TOTP is off, Keyfold refuses to hand the encrypted identity to a remote client, even if the vault was created remotely.",
            },
            {
              p: "For systemd, open `http://127.0.0.1:8717` directly. On a headless host you can use a local SSH port forward to the server's loopback, then open the forwarded loopback address in your browser. The connection must reach Keyfold with a loopback host and no HTTP forwarding headers.",
            },
            {
              p: "For Docker on Linux, after checking the proxy, take the stack down with the command below. It keeps the named volumes.",
            },
            { code: "docker compose -f packaging/compose.yml down" },
            {
              p: "Temporarily replace the `vault` service's `ports` block with `network_mode: host` in `packaging/compose.yml`. Start only the `vault` service so its loopback is the host's loopback for setup.",
            },
            { code: "KEYFOLD_HOST=vault.example.com docker compose -f packaging/compose.yml up -d vault" },
            {
              p: "Open `http://127.0.0.1:8717` as for a host installation and enable TOTP. Take the stack down again with the same command, restore the original `ports` block in place of `network_mode: host`, then start the full stack with the HTTPS command above. Retest the two proxy checks.",
            },
            {
              p: "If you create the vault remotely, read the single-use `installToken` from the server's startup log using the log command above. A restart before creation generates a new token. When you enter the token in the web form, the web UI sends it in `X-Install-Token`. The vault is created, then the page tries to unlock it and reports that you must enable the second factor on the server machine. Nothing is lost. Do not create the vault again. Open Keyfold over direct loopback as described above, unlock with the same master password and enable TOTP in Settings. Then reload the remote page and unlock with your master password and TOTP code. For remote `kf init`, set `KEYFOLD_INSTALL_TOKEN` to the install token, target the HTTPS URL and complete the same TOTP setup before unlocking remotely.",
            },
            {
              p: "To skip the install token and the loopback step, set up email setup: put `KEYFOLD_OWNER_EMAIL` and the `KEYFOLD_SMTP_*` settings in `/etc/keyfold/keyfold.env` (see `packaging/README.md`) and restart the service. The web form then asks for the owner's email, sends a 6 digit code to it, creates the vault and turns TOTP on from the same device.",
            },
          ],
        },
        {
          id: "connect-cli",
          title: "How do I connect kf from another device?",
          blocks: [
            {
              p: "Install `kf` for the device and make sure it trusts the HTTPS certificate. Choose the URL you configured, for example `https://vault.example.com` or `https://coffre.exemple.ts.net`. The CLI refuses plain HTTP for non-loopback addresses.",
            },
            { code: "export KEYFOLD_SERVER=https://vault.example.com\nkf version\nkf unlock\nkf list" },
            {
              p: "`kf version` prints the local build version and commit, if available. `kf unlock` asks for your master password and TOTP code, then starts a local background agent that holds the decrypted identity. `kf list` uses that agent to access the vault and prints each item's name, kind, project and environment. Run `kf lock` to stop the agent when you finish.",
            },
          ],
        },
        {
          id: "backup-restore",
          title: "How do I back up and restore the vault?",
          blocks: [
            {
              p: "On a host installation, run the backup with sudo to read the vault data. These commands create a new private directory in your home directory and make your account the owner of the 0600 archive.",
            },
            {
              code: 'backup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\nsudo /usr/local/bin/keyfold-server -data /var/lib/keyfold -backup "$backup_dir/vault.tar" &&\nsudo chown "$(id -u):$(id -g)" "$backup_dir/vault.tar"',
            },
            {
              p: "For Compose, run this command from the directory that contains `packaging/`, using your regular account with Docker access. With `-backup -` (Keyfold 0.1.1 or later) the server writes the archive to standard output: nothing is staged in the `/data` volume, and the file lands in a new private directory under your home directory. It gets its final name only when the backup succeeded. Keep `-T`: Keyfold refuses to write the archive to a terminal.",
            },
            {
              code: 'backup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\ndocker compose -f packaging/compose.yml exec -T vault keyfold-server -data /data -backup - > "$backup_dir/vault.tar.partial" &&\nchmod 600 "$backup_dir/vault.tar.partial" &&\nmv "$backup_dir/vault.tar.partial" "$backup_dir/vault.tar"',
            },
            {
              p: "If the command fails, remove the directory before retrying: a `vault.tar.partial` file is cut short and is not a backup.",
            },
            { code: 'rm -r "$backup_dir"' },
            {
              p: "The archive contains the encrypted identity, items and attachments, plus the public recipient, the layout version and the TOTP secret in clear if TOTP is configured. Use the same Keyfold version for the backup and the server on a local filesystem with flock support. During capture, Keyfold waits to publish, replace or delete attachments. To encrypt the entire archive and verify a private offsite copy, see https://github.com/dev-toolings/keyfold/blob/main/packaging/README.md#encrypted-offsite-recovery",
            },
            {
              p: "For a host installation, set up the kit's systemd timer from the directory that contains `packaging/`.",
            },
            {
              code: "sudo install -m 0755 packaging/keyfold-backup.sh /usr/local/bin/keyfold-backup\nsudo install -m 0644 packaging/keyfold-backup.service packaging/keyfold-backup.timer /etc/systemd/system/\nsudo systemctl daemon-reload\nsudo systemctl enable --now keyfold-backup.timer",
            },
            {
              p: "The timer runs daily, catches up after downtime and retains up to 14 archives named `keyfold-YYYYMMDDTHHMMSSZ.tar` in UTC. On the host they live in `/var/lib/private/keyfold-backups`, linked from `/var/lib/keyfold-backups`. Once an archive exists, use sudo to list and copy it. When `read` waits for input, enter the name of the archive you want. The copy belongs to your account and has mode 0600.",
            },
            {
              code: 'sudo ls -1 /var/lib/private/keyfold-backups &&\nread -r timer_archive &&\nbackup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\nsudo install -m 600 -o "$(id -u)" -g "$(id -g)" "/var/lib/private/keyfold-backups/$timer_archive" "$backup_dir/vault.tar"',
            },
            {
              p: "For a restore drill on a machine with the binaries and web UI, use the private directory from one of the steps above. If you moved the archive to another machine, set `backup_dir` to the private directory that holds `vault.tar`. Run the restore as your regular user. The `new` directory must be missing or empty.",
            },
            { code: 'keyfold-server -data "$backup_dir/new" -restore "$backup_dir/vault.tar"' },
            {
              p: "Start the restored copy on a separate loopback port. Unlock the isolated copy with the original master password and authenticator. Run `kf verify` on that copy and compare the record count with an independent inventory. Exit 3 means the check is incomplete. Shut down the drill and remove the restored copy when done. The full procedure is at https://github.com/dev-toolings/keyfold/blob/main/docs/backup.md#restore-drill",
            },
          ],
        },
        {
          id: "update",
          title: "How do I update or roll back?",
          blocks: [
            {
              list: [
                "Read `CHANGELOG.md` for the target version. Back up the vault before upgrading, and keep the previous image tag or release archive available.",
                "For Compose, take the stack down while keeping volumes, replace the vault image tag and start the stack again. With systemd, replace the binaries and web UI with files from the same release, then run `sudo systemctl restart keyfold.service`.",
                "Run `keyfold-server -version` on the host or inside the `vault` container to check the server binary. Run `kf version` on any updated device to check the CLI. Unlock over HTTPS and check that the vault opens.",
                "To roll back, stop the updated server and switch back to the previous version. The data directory records a layout version in `version`. An older server refuses to open a directory with a newer layout. If the layout changed, restore the pre-update archive into a fresh directory or volume, use that data with the previous server, and keep the newer data separate. This restores the vault as it was at backup time.",
              ],
            },
          ],
        },
        {
          id: "limits",
          title: "What limits should I know?",
          blocks: [
            {
              list: [
                "One user and one vault. Keyfold has a web UI and CLI. There is no browser extension or mobile app.",
                "The server is Unix-only and tested on Linux. It serves plain HTTP to the HTTPS proxy.",
                "The TOTP secret is stored in clear in `keyfold.db` on disk and in backups. Protect both.",
                "Remote rate limits use the full client IP address, including for IPv6. The proxy must preserve `Host` and append the client IP to `X-Forwarded-For`. Keyfold uses the last address in that header when the proxy connects over loopback.",
              ],
            },
          ],
        },
      ],
    },
    fr: {
      slug: "auto-hebergement",
      nav: "Auto-hébergement",
      title: "Auto-hébergement : votre propre coffre de secrets | Keyfold",
      description:
        "Installez Keyfold sur Linux, connectez-vous en HTTPS, créez le coffre, sauvegardez-le, testez sa restauration et mettez-le à jour.",
      h1: "Auto-héberger Keyfold",
      lede: "Installez Keyfold sur une machine Linux que vous contrôlez. Configurez HTTPS, créez votre coffre et activez son second facteur, puis sauvegardez vos données avant la première mise à jour.",
      sections: [
        {
          id: "composants",
          title: "De quoi ai-je besoin ?",
          blocks: [
            {
              p: "Utilisez une machine Linux avec Docker et Compose, ou installez les binaires et l'interface web sur un hôte Linux avec systemd. Choisissez un nom d'hôte que vos appareils résolvent vers le point d'accès HTTPS. Remplacez les noms d'exemple `vault.example.com` pour Caddy et `coffre.exemple.ts.net` pour Tailscale par les vôtres.",
            },
          ],
        },
        {
          id: "demarrage",
          title: "Comment installer Keyfold ?",
          blocks: [
            {
              p: "Le code source et les versions publiées sont disponibles sur https://github.com/dev-toolings/keyfold. Lorsqu'un tag de version est poussé, `.github/workflows/release.yml` publie sur GitHub des archives nommées `keyfold_<tag>_<os>_<arch>.tar.gz` et le fichier `checksums.txt`. Choisissez `linux` ou `darwin`, puis `amd64` ou `arm64`. Toutes les archives incluent `kf`. Celles pour Linux contiennent aussi `keyfold-server`, le dossier `web/` compilé et `packaging/`. Le workflow publie `ghcr.io/dev-toolings/keyfold:<version>` pour Linux en retirant le `v` initial du tag. La première version est `v0.1.0`. Vérifiez une archive avec `sha256sum -c --ignore-missing checksums.txt` ; chaque archive et l'image portent aussi une attestation de provenance signée, vérifiable avec `gh attestation verify`.",
            },
            {
              p: "Avec Docker, utilisez `packaging/compose.yml` et le fichier `Caddyfile` du même dossier. Remplacez l'`image` du service `vault` par l'image GHCR avec son tag, `ghcr.io/dev-toolings/keyfold:0.1.1` pour la version 0.1.1. Si le registre refuse le téléchargement, lancez `make image` depuis un clone et gardez la référence à l'image locale du kit. Si le tag affiché diffère de `dev`, donnez à `VERSION` la valeur qui suit `keyfold:`. Gardez le même projet Compose pour la configuration et les mises à jour afin de réutiliser le volume `vault-data` monté dans `/data`.",
            },
            {
              p: "Avec systemd, placez `keyfold-server` dans `/usr/local/bin/keyfold-server`, le contenu de l'interface web compilée dans `/usr/local/share/keyfold/web` et `packaging/keyfold.service` dans `/etc/systemd/system/keyfold.service`. L'unité conserve le coffre dans `/var/lib/keyfold`. Placez `kf` dans le chemin des commandes des appareils qui l'utilisent. Pour compiler depuis un clone avec Go et Bun installés, lancez `make install`, `make build` et `make web-build`. Utilisez les binaires de `bin/` et l'interface web de `apps/web/dist`.",
            },
          ],
        },
        {
          id: "acces-prive",
          title: "Comment configurer un accès HTTPS privé ?",
          blocks: [
            {
              p: "Privilégiez un accès HTTPS privé. Gardez Keyfold à l'écoute en boucle locale sur `127.0.0.1:8717` et placez le proxy HTTPS dans le même espace de noms réseau. Avec Compose, Caddy partage la boucle locale du coffre et le kit publie le port TCP 443 pour HTTPS. Réservez ce port à votre réseau privé. Définissez le nom d'hôte de Caddy avec `KEYFOLD_HOST`, qui renseigne aussi `KEYFOLD_ALLOWED_HOSTS`. Utilisez le même nom à chaque démarrage de la pile Compose.",
            },
            { code: "KEYFOLD_HOST=vault.example.com docker compose -f packaging/compose.yml up -d" },
            {
              p: "Utilisez un nom dans une zone DNS que vous gérez, qui pointe vers l'adresse privée de la machine, sans proxy DNS. Un serveur Let's Encrypt ne peut pas joindre une adresse privée : Caddy prouve donc le nom avec le défi ACME DNS. Prenez une version de Caddy avec le module de votre fournisseur DNS (par exemple `caddy-dns/cloudflare`) et un token d'API limité aux modifications DNS de cette zone, comme indiqué dans `packaging/README.md`. Chaque appareil reconnaît alors le certificat tel quel. Avec systemd, renseignez votre nom d'hôte HTTPS dans `KEYFOLD_ALLOWED_HOSTS` dans l'unité installée. Lancez Caddy sur la même machine avec le bloc de site de `packaging/Caddyfile`, votre nom d'hôte et la cible `127.0.0.1:8717`. Servez HTTPS sur le port 443 pour le réseau privé seulement.",
            },
            { code: "sudo systemctl enable --now keyfold.service" },
            {
              p: "Sur une installation sur l'hôte, vous pouvez aussi utiliser Tailscale Serve (`tailscale serve`). Donnez à `KEYFOLD_ALLOWED_HOSTS` le nom HTTPS de la machine sur votre réseau Tailscale, par exemple `coffre.exemple.ts.net`, et configurez Serve pour transmettre le trafic HTTPS privé à `http://127.0.0.1:8717`. Faites les deux vérifications ci-dessous avant de l'utiliser.",
            },
            {
              p: "Le proxy doit transmettre le `Host` d'origine, dont le nom doit figurer dans `KEYFOLD_ALLOWED_HOSTS`. Il doit ajouter l'adresse IP du client qui se connecte à la fin de `X-Forwarded-For`.",
            },
            {
              p: "Si un proxy sur la même machine remplace `Host` par la cible en boucle locale et n'envoie aucun en-tête de transfert, Keyfold traite les requêtes distantes comme locales. Les clients distants peuvent alors créer le coffre sans jeton d'installation, contourner les limites par client et récupérer l'identité chiffrée sans activer le TOTP.",
            },
            {
              p: "La directive `reverse_proxy` de Caddy utilisée par ce kit fait les deux par défaut. Une fois Keyfold démarré, vérifiez ces deux points depuis un autre appareil via le proxy avant de créer le coffre. Vous pouvez envoyer les requêtes GET en ouvrant les deux chemins sur votre hôte HTTPS dans un navigateur.",
            },
            {
              p: "1. Envoyez `GET /api/v1/alive`. Le statut HTTP 404 confirme que Keyfold traite la requête comme distante.",
            },
            {
              p: "2. Envoyez `GET /api/v1/status`, car la sonde de vie est journalisée au niveau debug. Lisez le journal d'accès du serveur avec `docker compose -f packaging/compose.yml logs vault` pour Compose, ou `journalctl -u keyfold` pour systemd. Le champ `client` de la requête doit indiquer l'adresse IP de l'appareil, ce qui confirme que Keyfold utilise l'adresse transmise. `127.0.0.1` ou `::1` désigne l'adresse de boucle locale du proxy.",
            },
          ],
        },
        {
          id: "acces-public",
          title: "Puis-je exposer Keyfold sur Internet ?",
          blocks: [
            {
              p: "Utilisez Caddy avec un nom DNS public et un certificat reconnu publiquement. Faites pointer le nom vers l'adresse publique du proxy et autorisez le trafic entrant sur le port TCP 443 : Caddy obtient alors son certificat sans le défi DNS. Gardez la même cible et le même nom d'hôte autorisé, puis faites les deux vérifications du proxy avant de créer le coffre.",
            },
            {
              p: "L'interface web et l'API deviennent accessibles à toute personne sur Internet. Les routes protégées de l'API exigent toujours une session. Le déverrouillage à distance exige le TOTP : un client doit présenter un code valide ou avoir déjà une session active pour télécharger l'identité chiffrée. Une copie de cette identité permet de tenter de deviner votre mot de passe principal hors ligne.",
            },
          ],
        },
        {
          id: "coffre",
          title: "Comment créer et déverrouiller le coffre ?",
          blocks: [
            {
              p: "Choisissez un mot de passe principal d'au moins 16 caractères. Créez le coffre dans l'interface web sur la machine serveur, puis scannez le QR code avec votre application d'authentification et confirmez avec un code. Vous pouvez aussi activer le second facteur plus tard dans les Paramètres sur la machine serveur. Tant que le TOTP est désactivé, Keyfold refuse de remettre l'identité chiffrée à un client distant, même si le coffre a été créé à distance.",
            },
            {
              p: "Avec systemd, ouvrez directement `http://127.0.0.1:8717`. Sur un hôte sans interface graphique, vous pouvez rediriger un port local par SSH vers la boucle locale du serveur, puis ouvrir l'adresse de boucle locale redirigée dans votre navigateur. La connexion doit atteindre Keyfold avec un nom d'hôte de boucle locale et sans en-têtes HTTP de transfert.",
            },
            {
              p: "Avec Docker sur Linux, après avoir vérifié le proxy, arrêtez la pile Compose avec la commande ci-dessous. Elle conserve les volumes nommés.",
            },
            { code: "docker compose -f packaging/compose.yml down" },
            {
              p: "Remplacez temporairement le bloc `ports` du service `vault` par `network_mode: host` dans `packaging/compose.yml`. Lancez uniquement le service `vault` pour qu'il utilise la boucle locale de l'hôte pendant la configuration.",
            },
            { code: "KEYFOLD_HOST=vault.example.com docker compose -f packaging/compose.yml up -d vault" },
            {
              p: "Ouvrez `http://127.0.0.1:8717` comme pour une installation sur l'hôte et activez le TOTP. Arrêtez de nouveau la pile avec la même commande, remettez le bloc `ports` d'origine à la place de `network_mode: host`, puis redémarrez toute la pile avec la commande HTTPS ci-dessus. Refaites les deux vérifications du proxy.",
            },
            {
              p: "Si vous créez le coffre à distance, récupérez le jeton à usage unique `installToken` dans le journal de démarrage du serveur avec la commande de lecture des journaux ci-dessus. Un redémarrage avant la création génère un nouveau jeton. Lorsque vous saisissez le jeton dans le formulaire, l'interface web l'envoie dans `X-Install-Token`. Le coffre est créé, puis la page tente de le déverrouiller et vous indique que vous devez activer la double authentification sur la machine serveur. Rien n'est perdu. Ne créez pas le coffre une seconde fois. Ouvrez Keyfold en boucle locale directe comme indiqué ci-dessus, déverrouillez le coffre avec le même mot de passe principal et activez le TOTP dans les Paramètres. Rechargez ensuite la page distante et déverrouillez le coffre avec votre mot de passe principal et votre code TOTP. Pour `kf init` à distance, donnez le jeton d'installation à `KEYFOLD_INSTALL_TOKEN`, utilisez l'URL HTTPS et suivez la même procédure d'activation du TOTP avant de déverrouiller le coffre à distance.",
            },
            {
              p: "Pour vous passer du jeton et de l'étape en boucle locale, activez la configuration par email : placez `KEYFOLD_OWNER_EMAIL` et les réglages `KEYFOLD_SMTP_*` dans `/etc/keyfold/keyfold.env` (voir `packaging/README.md`) puis redémarrez le service. Le formulaire demande alors l'email du propriétaire, y envoie un code à 6 chiffres, crée le coffre et active le TOTP depuis le même appareil.",
            },
          ],
        },
        {
          id: "connexion-cli",
          title: "Comment connecter kf depuis un autre appareil ?",
          blocks: [
            {
              p: "Installez `kf` sur l'appareil et vérifiez qu'il reconnaît le certificat HTTPS. Choisissez l'URL que vous avez configurée, par exemple `https://vault.example.com` ou `https://coffre.exemple.ts.net`. La CLI refuse HTTP en clair pour les adresses hors boucle locale.",
            },
            { code: "export KEYFOLD_SERVER=https://vault.example.com\nkf version\nkf unlock\nkf list" },
            {
              p: "`kf version` affiche la version locale et le commit, s'il est disponible. `kf unlock` demande votre mot de passe principal et votre code TOTP, puis lance un agent local en arrière-plan qui conserve l'identité déchiffrée. `kf list` utilise cet agent pour accéder au coffre et affiche le nom, le type, le projet et l'environnement de chaque élément. Lancez `kf lock` pour arrêter l'agent quand vous avez terminé.",
            },
          ],
        },
        {
          id: "sauvegarde-restauration",
          title: "Comment sauvegarder et restaurer le coffre ?",
          blocks: [
            {
              p: "Pour une installation sur l'hôte, lancez la sauvegarde avec sudo pour lire les données du coffre. Ces commandes créent un nouveau dossier privé dans votre répertoire personnel et attribuent à votre compte la propriété de l'archive, dont les permissions sont de 0600.",
            },
            {
              code: 'backup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\nsudo /usr/local/bin/keyfold-server -data /var/lib/keyfold -backup "$backup_dir/vault.tar" &&\nsudo chown "$(id -u):$(id -g)" "$backup_dir/vault.tar"',
            },
            {
              p: "Pour Compose, lancez cette commande depuis le dossier qui contient `packaging/`, avec votre compte habituel disposant d'un accès à Docker. Avec `-backup -` (Keyfold 0.1.1 ou plus récent), le serveur écrit l'archive sur la sortie standard : rien n'est déposé dans le volume `/data`, et le fichier arrive dans un nouveau dossier privé de votre répertoire personnel. Il ne reçoit son nom définitif que si la sauvegarde a réussi. Gardez `-T` : Keyfold refuse d'écrire l'archive dans un terminal.",
            },
            {
              code: 'backup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\ndocker compose -f packaging/compose.yml exec -T vault keyfold-server -data /data -backup - > "$backup_dir/vault.tar.partial" &&\nchmod 600 "$backup_dir/vault.tar.partial" &&\nmv "$backup_dir/vault.tar.partial" "$backup_dir/vault.tar"',
            },
            {
              p: "Si la commande échoue, supprimez le dossier avant de relancer la sauvegarde : un fichier `vault.tar.partial` est tronqué et n'est pas une sauvegarde.",
            },
            { code: 'rm -r "$backup_dir"' },
            {
              p: "L'archive contient l'identité, les éléments et les pièces jointes chiffrés, ainsi que le destinataire public, la version du format de stockage et le secret TOTP en clair si le TOTP est configuré. Utilisez la même version de Keyfold pour le serveur et la sauvegarde, sur un système de fichiers local compatible avec flock. Pendant la capture, Keyfold attend avant de publier, remplacer ou supprimer une pièce jointe. Pour chiffrer toute l’archive et vérifier une copie privée hors site, consultez https://github.com/dev-toolings/keyfold/blob/main/packaging/README.md#encrypted-offsite-recovery",
            },
            {
              p: "Pour une installation sur l'hôte, installez le minuteur systemd du kit depuis le dossier qui contient `packaging/`.",
            },
            {
              code: "sudo install -m 0755 packaging/keyfold-backup.sh /usr/local/bin/keyfold-backup\nsudo install -m 0644 packaging/keyfold-backup.service packaging/keyfold-backup.timer /etc/systemd/system/\nsudo systemctl daemon-reload\nsudo systemctl enable --now keyfold-backup.timer",
            },
            {
              p: "Le minuteur s'exécute tous les jours, rattrape les exécutions manquées et conserve jusqu'à 14 archives nommées `keyfold-YYYYMMDDTHHMMSSZ.tar` en UTC. Sur l'hôte, elles se trouvent dans `/var/lib/private/keyfold-backups`, accessible par le lien `/var/lib/keyfold-backups`. Dès qu'une archive existe, utilisez sudo pour l'afficher dans la liste et la copier. Lorsque `read` attend une saisie, entrez le nom de l'archive voulue. La copie appartient à votre compte et ses permissions sont de 0600.",
            },
            {
              code: 'sudo ls -1 /var/lib/private/keyfold-backups &&\nread -r timer_archive &&\nbackup_dir=$(mktemp -d "$HOME/keyfold-backup.XXXXXXXX") &&\nsudo install -m 600 -o "$(id -u)" -g "$(id -g)" "/var/lib/private/keyfold-backups/$timer_archive" "$backup_dir/vault.tar"',
            },
            {
              p: "Pour tester une restauration sur une machine équipée des binaires et de l'interface web, utilisez le dossier privé créé à l'une des étapes ci-dessus. Si vous avez transféré l'archive sur une autre machine, donnez à `backup_dir` le chemin du dossier privé contenant `vault.tar`. Lancez la restauration avec votre compte habituel. Le dossier `new` doit être absent ou vide.",
            },
            { code: 'keyfold-server -data "$backup_dir/new" -restore "$backup_dir/vault.tar"' },
            {
              p: "Démarrez la copie restaurée sur un autre port en boucle locale. Déverrouillez la copie isolée avec le mot de passe principal et l’application d’authentification d’origine. Lancez `kf verify` sur cette copie et comparez le nombre de fiches à un inventaire indépendant. Le code de sortie 3 indique une vérification incomplète. Arrêtez le serveur de test et supprimez la copie restaurée à la fin. La procédure complète est à l'adresse https://github.com/dev-toolings/keyfold/blob/main/docs/backup.md#restore-drill",
            },
          ],
        },
        {
          id: "mise-a-jour",
          title: "Comment mettre à jour ou revenir en arrière ?",
          blocks: [
            {
              list: [
                "Lisez `CHANGELOG.md` pour la version visée. Sauvegardez le coffre avant la mise à jour et gardez à disposition le tag de l'image précédente ou son archive de publication.",
                "Avec Compose, arrêtez la pile en gardant les volumes, remplacez le tag de l'image du coffre et relancez la pile. Avec systemd, remplacez les binaires et l'interface web par les fichiers de la même version, puis lancez `sudo systemctl restart keyfold.service`.",
                "Lancez `keyfold-server -version` sur l'hôte ou dans le conteneur `vault` pour vérifier le binaire du serveur. Lancez `kf version` sur chaque appareil mis à jour pour vérifier la CLI. Déverrouillez le coffre en HTTPS et vérifiez qu'il s'ouvre.",
                "Pour revenir en arrière, arrêtez le serveur mis à jour et repassez à la version précédente. Le dossier de données enregistre la version du format de stockage dans `version`. Un ancien serveur refuse d'ouvrir un dossier dont le format est plus récent. Si le format a changé, restaurez l'archive d'avant la mise à jour dans un nouveau dossier ou volume, utilisez ces données avec l'ancien serveur et gardez les données plus récentes à part. Le coffre revient à son état au moment de la sauvegarde.",
              ],
            },
          ],
        },
        {
          id: "limites",
          title: "Quelles limites faut-il connaître ?",
          blocks: [
            {
              list: [
                "Un utilisateur et un coffre. Keyfold propose une interface web et une ligne de commande. Il n'y a ni extension de navigateur ni application mobile.",
                "Le serveur fonctionne uniquement sous Unix et est testé sous Linux. Il répond en HTTP en clair au proxy HTTPS.",
                "Le secret TOTP est conservé en clair dans `keyfold.db` sur le disque et dans les sauvegardes. Protégez les deux.",
                "Les limites de requêtes à distance s'appliquent à l'adresse IP cliente complète, y compris en IPv6. Le proxy doit conserver `Host` et ajouter l'adresse IP du client à la fin de `X-Forwarded-For`. Keyfold utilise la dernière adresse de cet en-tête quand le proxy se connecte en boucle locale.",
              ],
            },
          ],
        },
      ],
    },
  },
};

/** Order of the navigation and of the sitemap. */
export const PAGES: DocPage[] = [security, cli, mcp, selfHosting];
