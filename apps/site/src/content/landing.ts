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
      "Avec Keyfold, votre coffre auto-hébergé, autorisez un agent IA à demander l’écriture d’une clé API dans un .env existant via la CLI ou le MCP.",
    nav: { features: "Fonctions", security: "Sécurité", stack: "Technique" },
    open: "Ouvrir le coffre",
    getIt: "Héberger le vôtre",
    heroLine1: "Votre appli reçoit la clé.",
    heroLine2: "L’agent voit le résultat.",
    badge: "Coffre auto-hébergé",
    heroSub:
      "Avec kf init, choisissez une clé du coffre et un fichier .env ou .env.local existant. Quand l’agent isolé demande l’écriture via la CLI ou le MCP, Keyfold lui renvoie uniquement un statut.",
    seeFeatures: "Configurer un projet",
    command: "kf init",
    chipLabel: "Chiffrement",
    chipValue: "age",
    stackCaption: "Construit sur des briques ouvertes, sans service en ligne.",
    sectionLine1: "Quand un fichier de mots",
    sectionLine2: "de passe ne suffit plus.",
    seeVault: "Voir le coffre",
    features: [
      {
        id: "cli",
        title: "CLI et agent local",
        tags: ["Jusqu’à 20 variables", "Fichier existant", "20 minutes"],
        description:
          "Dans le dossier du projet, lancez kf init depuis votre terminal. Confirmez la variable, la clé du coffre et le fichier de destination. Vous pouvez fermer le terminal. L’agent a 20 minutes pour demander une écriture par variable.",
        link: { label: "Suivre le guide CLI", to: "/cli#dossier" },
      },
      {
        id: "mcp",
        title: "Passerelle MCP",
        tags: ["Session du dossier", "Usage unique", "Révocation"],
        description:
          "Lancez kf mcp -agent dans le même dossier. L’agent peut demander l’écriture avec kf.deliver. Le MCP et la CLI partagent une seule tentative par variable. Pour annuler les autorisations restantes, lancez kf agent revoke.",
        link: { label: "Connecter le client MCP", to: "/mcp#dossier" },
      },
      {
        id: "dashboard",
        title: "Tableau de bord",
        tags: ["Santé", "Indicateurs", "Graphiques"],
        description:
          "Voyez d'un coup d'œil les secrets à renouveler, les valeurs réutilisées et les mots de passe trop courts. Tout est calculé dans votre navigateur, à partir de vos seules données. L'interface existe en français et en anglais.",
        link: { label: "Voir le tableau de bord", to: "/personal/dashboard" },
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
        title: "Autoriser un agent à votre place",
        text: "Vous définissez les droits sur votre poste. Pour une opération sensible, l’agent doit attendre votre accord. Une autorisation vaut pour un seul appel.",
      },
    ],
    definition:
      "Keyfold est un coffre personnel auto-hébergé pour vos mots de passe, jetons d’API et clés SSH. Le navigateur ou la CLI chiffre chaque élément avant de l’envoyer au serveur.",
    faqTitle: "Questions fréquentes.",
    faq: [
      {
        question: "Le fichier .env doit-il déjà exister ?",
        answer:
          "Oui. Avec un coffre existant, kf init exige un fichier privé .env ou .env.* en mode 0600. Il peut être vide et s’appeler .env.local ou .env.development.local. Un modèle comme .env.example ne suffit pas. Si vous supprimez le fichier choisi, Keyfold refuse l’écriture sans le recréer ni changer de destination.",
      },
      {
        question: "L’agent peut-il lire la clé après l’écriture ?",
        answer:
          "Keyfold renvoie uniquement le statut de l’écriture. La clé reste en clair dans le fichier. Isolez le terminal et les outils de l’agent du fichier et de l’application qui le charge. Révoquer la session ne supprime pas une clé déjà écrite.",
      },
      {
        question: "Keyfold est-il open source et auto-hébergé ?",
        answer:
          "Oui. Keyfold est publié sous licence GNU AGPL v3. Vous hébergez le serveur et gardez la maîtrise du stockage.",
      },
      {
        question: "Comment installer Keyfold pour mon projet ?",
        answer:
          "Pour utiliser kf init dans un projet, compilez la CLI depuis la branche main à partir de la révision 26bfa37. Les archives v0.1.1 précèdent les sessions de dossier et la passerelle MCP. Le guide d’auto-hébergement décrit l’installation du serveur. Sur un serveur vierge, kf init crée d’abord le coffre.",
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
        question: "Dois-je déverrouiller le coffre à chaque appel MCP ?",
        answer:
          "Non. Vous déverrouillez le coffre une fois sur le poste propriétaire et ouvrez une session limitée. Keyfold utilise ensuite les clés pour les opérations autorisées. Isolez l’agent du compte propriétaire et partagez uniquement la connexion de session. Pour déposer un secret sans ouvrir le coffre, utilisez kf mcp -deposit.",
      },
      {
        question: "Comment importer depuis Bitwarden ou 1Password ?",
        answer:
          "Avec la CLI : kf import -format bitwarden-json pour un export JSON de Bitwarden, -format 1password-1pux pour un export .1pux de 1Password, ou -format csv pour les CSV de Chrome, Firefox, Bitwarden et 1Password. Un élément déjà présent est ignoré, et les cartes de paiement sont ignorées puis listées. La CLI exporte uniquement en JSON Keyfold ou Bitwarden. L'interface web ne propose pas l'import.",
      },
      {
        question: "Quelle différence avec 1Password ou Bitwarden ?",
        answer:
          "Keyfold vise un usage personnel et développeur. Il réunit un coffre auto-hébergé, une CLI et une passerelle MCP. Vous pouvez donner à un agent isolé le droit de lire l’état d’une pull request sans lui donner celui de la fusionner.",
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
      "Use Keyfold, a self-hosted vault, to let an AI agent request an API key in an existing .env file over the CLI or MCP. The agent gets only a status.",
    nav: { features: "Features", security: "Security", stack: "Stack" },
    open: "Open the vault",
    getIt: "Host your own",
    heroLine1: "Your app gets the key.",
    heroLine2: "Your agent sees the result.",
    badge: "Self-hosted vault",
    heroSub:
      "Use kf init to choose a vault key and an existing .env or .env.local file. When your isolated agent requests the write through the CLI or MCP, Keyfold returns only a status.",
    seeFeatures: "Set up a project",
    command: "kf init",
    chipLabel: "Encryption",
    chipValue: "age",
    stackCaption: "Built on open building blocks, with no online service.",
    sectionLine1: "When a password file",
    sectionLine2: "is no longer enough.",
    seeVault: "See the vault",
    features: [
      {
        id: "cli",
        title: "CLI and local agent",
        tags: ["Up to 20 variables", "Existing file", "20 minutes"],
        description:
          "Run kf init in your project folder from your own terminal. Confirm the variable, vault item and destination file. You can close the terminal. The agent has 20 minutes to request one write per variable.",
        link: { label: "Follow the CLI guide", to: "/en/cli#folder" },
      },
      {
        id: "mcp",
        title: "MCP gateway",
        tags: ["Folder session", "Single use", "Revocation"],
        description:
          "Start kf mcp -agent in the same folder. Your agent can request the write with kf.deliver. MCP and the CLI share one attempt per variable. Run kf agent revoke to cancel unused approvals.",
        link: { label: "Connect your MCP client", to: "/en/mcp#folder" },
      },
      {
        id: "dashboard",
        title: "Dashboard",
        tags: ["Health", "Indicators", "Charts"],
        description:
          "See at a glance which secrets need renewing, which values are reused and which passwords are too short. Everything is computed in your browser, from your own data only. The interface comes in English and French.",
        link: { label: "See the dashboard", to: "/personal/dashboard" },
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
        title: "Authorize an agent on your behalf",
        text: "You set permissions on your machine. For sensitive operations, the agent waits for your decision. Each approval grants one call.",
      },
    ],
    definition:
      "Keyfold is a self-hosted personal vault for passwords, API tokens and SSH keys. The browser or CLI encrypts each item before sending it to the server.",
    faqTitle: "Frequently asked questions.",
    faq: [
      {
        question: "Does the .env file have to exist already?",
        answer:
          "Yes. With an existing vault, kf init requires a private .env or .env.* file with mode 0600. The file can be empty and named .env.local or .env.development.local. A template like .env.example alone won’t work. If you delete the selected file, Keyfold refuses the write without recreating it or switching to another file.",
      },
      {
        question: "Can the agent read the key after the write?",
        answer:
          "Keyfold returns only the write status. The file holds the key in plain text. Isolate the agent’s shell and tools from the file and the application that loads it. Revoking the session leaves previously written keys in place.",
      },
      {
        question: "Is Keyfold open source and self-hosted?",
        answer: "Yes. Keyfold is available under the GNU AGPL v3 license. You run the server and control storage.",
      },
      {
        question: "How do I install Keyfold for my project?",
        answer:
          "To use kf init in a project, build the CLI from the main branch at revision 26bfa37 or later. The v0.1.1 archives predate folder sessions and the MCP gateway. Follow the self-hosting guide to set up the server. On an empty server, kf init creates the vault first.",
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
        question: "Do I have to unlock the vault for every MCP call?",
        answer:
          "No. Unlock the vault once on the owner machine and start a limited session. Keyfold then uses the keys for approved operations. Isolate the agent from the owner account and share only the session socket. Use kf mcp -deposit to deposit a secret while the vault stays locked.",
      },
      {
        question: "How do I import from Bitwarden or 1Password?",
        answer:
          "With the CLI: kf import -format bitwarden-json for a Bitwarden JSON export, -format 1password-1pux for a 1Password .1pux export, or -format csv for CSV files from Chrome, Firefox, Bitwarden and 1Password. An item already present is skipped, and payment cards are skipped and listed. The CLI exports only Keyfold JSON or Bitwarden JSON. The web UI does not offer import.",
      },
      {
        question: "How does it compare with 1Password or Bitwarden?",
        answer:
          "Keyfold is designed for individual developers. It combines a self-hosted vault, a CLI and an MCP gateway. For example, you can let an isolated agent check a pull request without granting permission to merge it.",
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
