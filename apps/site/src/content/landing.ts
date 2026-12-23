// Copy of the product landing page, in French (default, "/") and English ("/en").

export type Lang = "fr" | "en";

export type Feature = {
  id: "dashboard" | "cli" | "mcp" | "crypto";
  title: string;
  tags: [string, string, string];
  description: string;
  link: { label: string; to: string };
};

export type Content = {
  title: string;
  /** Meta and Open Graph description, under 160 characters. */
  description: string;
  nav: { features: string; security: string; stack: string };
  open: string;
  /** Primary call to action on the public site, which has no vault: the source to self-host. */
  getIt: string;
  heroLine1: string;
  heroLine2: string;
  badge: string;
  heroSub: string;
  seeFeatures: string;
  command: string;
  chipLabel: string;
  chipValue: string;
  stackCaption: string;
  sectionLine1: string;
  sectionLine2: string;
  seeVault: string;
  features: Feature[];
  securityTitle: string;
  security: { title: string; text: string }[];
  /** One plain sentence saying what the product is, easy to quote. */
  definition: string;
  faqTitle: string;
  /** Rendered as the FAQ section and as its FAQPage JSON-LD. */
  faq: { question: string; answer: string }[];
  footer: string;
  otherLang: { label: string; to: string };
};

export const STACK = ["age", "Go", "React", "Tailwind CSS", "shadcn/ui", "MCP"] as const;

export const CONTENT: Record<Lang, Content> = {
  fr: {
    title: "Keyfold, votre coffre de secrets auto-hébergé",
    description:
      "Coffre de secrets auto-hébergé pour développeurs : mots de passe, jetons d'API et clés SSH chiffrés avec age. Un agent IA peut y déposer, jamais y lire.",
    nav: { features: "Fonctions", security: "Sécurité", stack: "Technique" },
    open: "Ouvrir le coffre",
    getIt: "Héberger le vôtre",
    heroLine1: "Vos secrets chez vous,",
    heroLine2: "lisibles par vous seul.",
    badge: "& auto-hébergé",
    heroSub:
      "Un coffre pour vos mots de passe, jetons d'API et clés SSH, que vous hébergez vous-même. Tout est chiffré avant de quitter votre machine : le serveur ne voit jamais un secret. Un agent IA peut y déposer un secret sans pouvoir en lire un seul.",
    seeFeatures: "Voir les fonctions",
    command: "kf unlock && kf get ssh/prod-web-01",
    chipLabel: "Chiffrement",
    chipValue: "age",
    stackCaption: "Construit sur des briques ouvertes, sans service en ligne.",
    sectionLine1: "Quand un fichier de mots",
    sectionLine2: "de passe ne suffit plus.",
    seeVault: "Voir le coffre",
    features: [
      {
        id: "dashboard",
        title: "Tableau de bord",
        tags: ["Santé", "Indicateurs", "Graphiques"],
        description:
          "Voyez d'un coup d'œil les secrets à renouveler, les valeurs réutilisées et les mots de passe trop courts. Tout est calculé dans votre navigateur, à partir de vos seules données. L'interface existe en français et en anglais.",
        link: { label: "Voir le tableau de bord", to: "/personal/dashboard" },
      },
      {
        id: "cli",
        title: "CLI et agent local",
        tags: ["SSH", "Scripts", "Sans affichage"],
        description:
          "kf run place un secret dans l'environnement d'une commande, sans fichier .env. kf ssh-agent sert à ssh les clés SSH que vous autorisez, et kf git-credential répond à git. Un agent local garde le coffre ouvert pour une durée limitée.",
        link: { label: "Lire la référence de kf", to: "/cli" },
      },
      {
        id: "mcp",
        title: "MCP pour agents IA",
        tags: ["Claude Code", "Sans valeur", "Génération"],
        description:
          "Avec une clé de dépôt, un agent IA ajoute des secrets et liste des noms sans déverrouiller le coffre. Cette clé ne déchiffre aucun élément : aucune valeur ni note ne lui revient.",
        link: { label: "Voir les outils MCP", to: "/mcp" },
      },
      {
        id: "crypto",
        title: "Chiffrement côté client",
        tags: ["age", "ML-KEM-768", "scrypt"],
        description:
          "Les éléments et les pièces jointes sont stockés chiffrés. Votre mot de passe principal protège l'identité du coffre et reste sur votre appareil.",
        link: { label: "Lire le modèle de sécurité", to: "/securite" },
      },
    ],
    securityTitle: "Ce que le serveur ne peut pas faire.",
    security: [
      {
        title: "Lire un secret",
        text: "Les éléments et les pièces jointes lui parviennent chiffrés avec age. La clé de déchiffrement reste côté client.",
      },
      {
        title: "Connaître votre mot de passe",
        text: "Le mot de passe principal déchiffre votre identité sur votre poste. Il n'est jamais envoyé.",
      },
      {
        title: "Garder une session",
        text: "Les sessions sont gardées dans la base du serveur, sous l'empreinte de leur jeton. Celle de l'interface web dure 7 jours dans un cookie HttpOnly, celle de la CLI expire après 15 minutes d'inactivité ou 12 heures. Elles survivent à un redémarrage.",
      },
    ],
    definition:
      "Keyfold est un coffre de secrets auto-hébergé pour une seule personne : mots de passe, jetons d'API et clés SSH chiffrés avec age, depuis le web, la CLI kf ou un agent IA, qui peut y déposer un secret sans pouvoir en lire.",
    faqTitle: "Questions fréquentes.",
    faq: [
      {
        question: "Keyfold est-il open source et auto-hébergé ?",
        answer:
          "Vous lancez vous-même le serveur Go (keyfold-server), réservé à Unix et testé sur Linux. Il garde les éléments et pièces jointes chiffrés dans un dossier de données local. Le code source est public sur GitHub (dev-toolings/keyfold) sous licence GNU AGPL version 3. Il n'y a ni service en ligne ni compte à créer. La version 0.1.0 est publiée sur GitHub : des archives pour Linux et macOS, avec leurs sommes de contrôle et une attestation de provenance signée.",
      },
      {
        question: "Comment l'installer ?",
        answer:
          "Téléchargez l'archive de votre plateforme sur la page des versions du dépôt GitHub, vérifiez-la avec sha256sum -c --ignore-missing checksums.txt, puis extrayez-la. Les archives Linux contiennent kf, keyfold-server, l'interface web et le kit de déploiement ; celles pour macOS contiennent kf seul. Vous pouvez aussi compiler depuis les sources avec Go. Le guide d'auto-hébergement décrit la suite.",
      },
      {
        question: "Que peut-on y ranger ?",
        answer:
          "Des identifiants, des jetons d'API, des notes, des identités, des clés SSH et des phrases de passe SSH. Chaque élément peut porter des adresses web, un secret TOTP, des champs personnalisés, un dossier, des pièces jointes chiffrées et ses 20 valeurs précédentes.",
      },
      {
        question: "Comment mes secrets sont-ils chiffrés ?",
        answer:
          "Avec age, dans votre navigateur ou dans la CLI kf, avant d'atteindre le serveur. L'identité du coffre est une clé age hybride post-quantique, basée sur ML-KEM-768, elle-même chiffrée par votre mot de passe principal avec le destinataire scrypt de age. Chaque élément, nom compris, est un fichier age distinct chiffré pour cette identité.",
      },
      {
        question: "Le serveur peut-il lire mes mots de passe ?",
        answer:
          "Les mots de passe sont chiffrés côté client. Le serveur ne reçoit ni le mot de passe principal ni l'identité déchiffrée. Une copie de l'identité chiffrée permet d'essayer des mots de passe hors ligne, d'où le minimum de 16 caractères à la création. Le TOTP doit être activé pour télécharger cette identité à distance. Une fois activé, il faut un code valide ou une session active.",
      },
      {
        question: "Un agent IA peut-il l'utiliser sans risque ?",
        answer:
          "Oui, dans des limites fixées par conception. kf mcp est un serveur MCP à deux outils, search et execute : le JavaScript de l'agent appelle des fonctions dont aucune ne renvoie une valeur ou une note, ni ne modifie ou supprime un élément. Pour donner un secret à un programme, kf run -env VAR=kf://nom/champ -- commande le place dans l'environnement de la commande, jamais dans ses arguments ni sur disque. Avec une clé de dépôt, kf mcp -deposit ajoute des secrets sans déverrouiller le coffre, et cette clé ne déchiffre aucun élément. kf proxy ajoute l'identifiant aux appels d'API d'un programme qui ne détient qu'un jeton jetable. Sur une machine où le coffre est déverrouillé, un agent qui lance des commandes peut toutefois exécuter kf get comme vous.",
      },
      {
        question: "Comment importer depuis Bitwarden ou 1Password ?",
        answer:
          "Avec la CLI : kf import -format bitwarden-json pour un export JSON de Bitwarden, -format 1password-1pux pour un export .1pux de 1Password, ou -format csv pour les CSV de Chrome, Firefox, Bitwarden et 1Password. Un élément déjà présent est ignoré, et les cartes de paiement sont ignorées puis listées. La CLI exporte uniquement en JSON Keyfold ou Bitwarden. L'interface web ne propose pas l'import.",
      },
      {
        question: "Quelle différence avec 1Password ou Bitwarden ?",
        answer:
          "Le périmètre est plus petit : une seule personne, un coffre auto-hébergé, une interface web, une CLI et un serveur MCP. Le dépôt ne contient ni extension de navigateur, ni application mobile, ni partage entre utilisateurs. Keyfold se place à côté d'un gestionnaire de mots de passe, il ne le remplace pas. Il vise l'usage développeur : kf run, kf inject, kf ssh-agent pour vos clés SSH, kf git-credential pour git et des outils MCP qui ne renvoient jamais une valeur.",
      },
      {
        question: "Comment accéder au coffre depuis un autre appareil ?",
        answer:
          "Le serveur parle HTTP en clair et écoute en boucle locale par défaut. Pour les autres appareils, utilisez un proxy inverse TLS sur la même machine. Déclarez son nom d'hôte avec -allowed-hosts. Le proxy doit conserver Host et ajouter l'adresse IP du client à X-Forwarded-For. packaging/ fournit un conteneur, un exemple Compose avec Caddy et une unité systemd. Son minuteur de sauvegarde conserve des archives locales, pièces jointes comprises.",
      },
    ],
    footer: "Logiciel auto-hébergé, sans service en ligne.",
    otherLang: { label: "English", to: "/en" },
  },
  en: {
    title: "Keyfold, your self-hosted secrets vault",
    description:
      "Self-hosted secrets vault for developers: passwords, API tokens and SSH keys encrypted with age. An AI agent can add secrets and cannot read one.",
    nav: { features: "Features", security: "Security", stack: "Stack" },
    open: "Open the vault",
    getIt: "Host your own",
    heroLine1: "Your secrets at home,",
    heroLine2: "readable by you alone.",
    badge: "& self-hosted",
    heroSub:
      "A vault for your passwords, API tokens and SSH keys that you host yourself. Everything is encrypted before it leaves your machine: the server never sees a secret. An AI agent can add a secret and cannot read one back.",
    seeFeatures: "See the features",
    command: "kf unlock && kf get ssh/prod-web-01",
    chipLabel: "Encryption",
    chipValue: "age",
    stackCaption: "Built on open building blocks, with no online service.",
    sectionLine1: "When a password file",
    sectionLine2: "is no longer enough.",
    seeVault: "See the vault",
    features: [
      {
        id: "dashboard",
        title: "Dashboard",
        tags: ["Health", "Indicators", "Charts"],
        description:
          "See at a glance which secrets need renewing, which values are reused and which passwords are too short. Everything is computed in your browser, from your own data only. The interface comes in English and French.",
        link: { label: "See the dashboard", to: "/personal/dashboard" },
      },
      {
        id: "cli",
        title: "CLI and local agent",
        tags: ["SSH", "Scripts", "Never printed"],
        description:
          "kf run puts a secret in a command's environment, with no .env file. kf ssh-agent serves the SSH keys you allow to ssh, and kf git-credential answers git. A local agent keeps the vault open for a limited time.",
        link: { label: "Read the kf reference", to: "/en/cli" },
      },
      {
        id: "mcp",
        title: "MCP for AI agents",
        tags: ["Claude Code", "No values", "Generation"],
        description:
          "With a deposit key, an AI agent adds secrets and lists names without unlocking the vault. That key decrypts no item: no value and no note ever comes back to it.",
        link: { label: "See the MCP tools", to: "/en/mcp" },
      },
      {
        id: "crypto",
        title: "Client-side encryption",
        tags: ["age", "ML-KEM-768", "scrypt"],
        description:
          "Items and attachments are stored encrypted. Your master password protects the vault identity and stays on your device.",
        link: { label: "Read the security model", to: "/en/security" },
      },
    ],
    securityTitle: "What the server cannot do.",
    security: [
      {
        title: "Read a secret",
        text: "Items and attachments reach the server encrypted with age. The decryption key stays on the client.",
      },
      {
        title: "Know your password",
        text: "The master password decrypts your identity on your computer. It is never sent.",
      },
      {
        title: "Keep a session",
        text: "Sessions live in the server database, under the hash of their token. The web UI's lasts 7 days in an HttpOnly cookie, the CLI's expires after 15 minutes of inactivity or 12 hours. They survive a restart.",
      },
    ],
    definition:
      "Keyfold is a self-hosted secrets vault for one person: passwords, API tokens and SSH keys encrypted with age, from the web, the kf CLI or an AI agent, which can add a secret and cannot read one.",
    faqTitle: "Frequently asked questions.",
    faq: [
      {
        question: "Is Keyfold open source and self-hosted?",
        answer:
          "You run the Go server (keyfold-server) yourself. It is Unix-only and tested on Linux. It keeps encrypted items and attachments in a local data directory. The source code is public on GitHub (dev-toolings/keyfold) under the GNU AGPL version 3. There is no online service and no account to create. Version 0.1.0 is published on GitHub: archives for Linux and macOS, with their checksums and a signed build provenance attestation.",
      },
      {
        question: "How do I install it?",
        answer:
          "Download the archive for your platform from the releases page of the GitHub repository, check it with sha256sum -c --ignore-missing checksums.txt, then extract it. The Linux archives hold kf, keyfold-server, the web UI and the deployment kit; the macOS ones hold kf alone. You can also build from source with Go. The self-hosting guide covers the rest.",
      },
      {
        question: "What can I store in it?",
        answer:
          "Logins, API tokens, notes, identities, SSH keys and SSH passphrases. Each item can hold web addresses, a TOTP secret, custom fields, a folder, encrypted attachments and its 20 previous values.",
      },
      {
        question: "How are my secrets encrypted?",
        answer:
          "With age, in your browser or in the kf CLI, before anything reaches the server. The vault identity is a hybrid post-quantum age key built on ML-KEM-768, itself encrypted with your master password through the age scrypt recipient. Each item, its name included, is a separate age file encrypted to that identity.",
      },
      {
        question: "Can the server read my passwords?",
        answer:
          "Passwords are encrypted on the client. The server never receives the master password or the decrypted identity. A copy of the encrypted identity lets someone try passwords offline, which is why a new vault needs a master password of at least 16 characters. TOTP must be enabled to download that identity remotely. Once enabled, a valid code or a live session is required.",
      },
      {
        question: "Can AI agents use it safely?",
        answer:
          "Yes, within limits set by design. kf mcp is an MCP server with two tools, search and execute: the agent's JavaScript calls functions that never return a value or a note, and never edit or delete an item. To hand a secret to a program, kf run -env VAR=kf://name/field -- command puts it in that command's environment, never in its arguments or on disk. With a deposit key, kf mcp -deposit adds secrets without unlocking the vault, and that key decrypts no item. kf proxy adds the credential to the API calls of a program that only holds a throwaway token. On a machine where the vault is unlocked, an agent that runs commands can still run kf get as you can.",
      },
      {
        question: "How do I import from Bitwarden or 1Password?",
        answer:
          "With the CLI: kf import -format bitwarden-json for a Bitwarden JSON export, -format 1password-1pux for a 1Password .1pux export, or -format csv for CSV files from Chrome, Firefox, Bitwarden and 1Password. An item already present is skipped, and payment cards are skipped and listed. The CLI exports only Keyfold JSON or Bitwarden JSON. The web UI does not offer import.",
      },
      {
        question: "How does it compare with 1Password or Bitwarden?",
        answer:
          "Its scope is smaller: one person, one self-hosted vault, a web UI, a CLI and an MCP server. The repository has no browser extension, no mobile app and no sharing between users. Keyfold works next to a password manager and does not replace it. It targets developer use: kf run, kf inject, kf ssh-agent for your SSH keys, kf git-credential for git and MCP tools that never return a value.",
      },
      {
        question: "How do I reach the vault from another device?",
        answer:
          "The server speaks plain HTTP and listens on loopback by default. For other devices, use a TLS reverse proxy on the same machine. Declare its host with -allowed-hosts and have the proxy preserve Host and append the client IP to X-Forwarded-For. packaging/ includes a container, a Compose example with Caddy and a systemd unit. Its backup timer keeps local archives, including attachments.",
      },
    ],
    footer: "Self-hosted software, with no online service.",
    otherLang: { label: "Français", to: "/" },
  },
};
