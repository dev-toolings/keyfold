// French text of the web UI. This object is the source of the catalog: its
// shape is the Messages type, and en.ts must have the same keys or tsc fails.
// A message with variables is a function of its arguments.
import type { Environment, Filter, Kind } from "@keyfold/vault-core";
import type { ClassificationField } from "@/lib/classification";

const numberFormat = new Intl.NumberFormat("fr-FR", { maximumFractionDigits: 1 });
const number = (n: number) => numberFormat.format(n);

/** "1 élément", "3 éléments": French counts 0 and 1 as singular. */
const plural = (n: number, one: string, many: string) => `${number(n)} ${n > 1 ? many : one}`;

export const fr = {
  /** Tag given to Intl for dates and relative times. */
  locale: "fr-FR",
  /** Year of a chart month: "mars 26". */
  monthYear: "2-digit" as "2-digit" | "numeric",
  number,
  languages: { en: "English", fr: "Français" },

  offline: {
    title: "Accès hors ligne",
    details:
      "Sur un appareil de confiance, la copie chiffrée permet de lire vos secrets et vos codes TOTP sans joindre le serveur. Le mot de passe principal suffit pour la déverrouiller.",
    risk: "Une copie volée permet de tester des mots de passe hors ligne. Une révocation à distance prend effet à la reconnexion. Effacer les données du navigateur supprime aussi les modifications en attente.",
    installed:
      "L’application installée conservera une copie chiffrée sur cet appareil après la synchronisation. Utilisez uniquement un appareil de confiance.",
    permanent: "Copie chiffrée disponible sans limite de durée sur cet appareil.",
    lock: "Verrouiller",
    serverLogin: "Se connecter au serveur",
    useLocal: "Ouvrir la copie locale",
    duration: "Durée de conservation après synchronisation",
    hours: (n: number): string => (n === 0 ? "Sans limite" : n === 168 ? "7 jours" : n === 1 ? "1 heure" : "24 heures"),
    until: (date: string) => `Accès hors ligne jusqu’au ${date}.`,
    enable: "Activer sur cet appareil",
    update: "Modifier la durée",
    disable: "Se déconnecter",
    remove: "Se déconnecter de cet appareil ?",
    removeDetail:
      "La copie locale sera supprimée. Le coffre du serveur restera intact. La prochaine connexion nécessitera le serveur.",
    enabled: "Copie chiffrée enregistrée sur cet appareil.",
    disabled: "Copie locale supprimée.",
    unsupported:
      "La copie hors ligne est indisponible. Vérifiez le stockage du navigateur et rechargez la page en ligne.",
    unlock:
      "Saisissez le mot de passe principal pour déverrouiller la copie sur cet appareil. Keyfold la synchronisera dès que le serveur répondra.",
    onlineOnly: "Cette action nécessite une connexion au serveur.",
    disconnected: "Copie locale en lecture seule. La synchronisation reprendra dès que le serveur sera joignable.",
    pending: (n: number) =>
      `${plural(n, "modification en attente", "modifications en attente")}. Gardez les données du navigateur jusqu’à la synchronisation.`,
    sync: "Synchroniser",
    conflict: (name: string) =>
      `Conflit sur « ${name} ». Le serveur garde sa version. Enregistrez votre modification sous un autre nom, sans les pièces jointes, ou abandonnez-la.`,
    newName: "Nouveau nom",
    keep: "Enregistrer une copie",
    discard: "Abandonner",
    discardTitle: "Abandonner la modification locale ?",
    discardDetail: "La version locale sera définitivement supprimée. Le serveur restera inchangé.",
  },

  common: {
    cancel: "Annuler",
    close: "Fermer",
    delete: "Supprimer",
    loading: "Chargement…",
    retry: "Réessayer",
    later: "Plus tard",
    open: "Ouvrir",
    name: "Nom",
    type: "Type",
    status: "État",
    note: "Note",
    username: "Identifiant",
    favorite: "Favori",
    environment: "Environnement",
    attachments: "Pièces jointes",
    items: "Éléments",
    newItem: "Nouvel élément",
    addItem: "Ajouter un élément",
    noProject: "Sans projet",
    noEnvironment: "Sans environnement",
    createProject: "Créer un projet",
    projectNameRequired: "Saisissez le nom du projet.",
    masterPassword: "Mot de passe principal",
    twoFactor: "Double authentification",
    twoFactorCode: "Code de double authentification",
    fixTwoFactorCode: "Corrigez le code de double authentification.",
    on: "Active",
    off: "Inactive",
    emptyVault: "Le coffre est vide",
    unknownError: "Erreur inconnue.",
    justNow: "à l'instant",
    showSecret: (label: string) => `Afficher ${label}`,
    hideSecret: (label: string) => `Masquer ${label}`,
    closeNotification: "Fermer la notification",
    decryptFailed: "Le déchiffrement du coffre a échoué. Réessayez.",
  },

  size: {
    bytes: (n: number) => `${n} o`,
    units: ["Ko", "Mo", "Go", "To"],
  },

  kinds: {
    login: "Identifiant",
    token: "Jeton d'API",
    note: "Note",
    identity: "Identité",
    "ssh-key": "Clé SSH",
    "ssh-passphrase": "Phrase de passe SSH",
  } satisfies Record<Kind, string>,

  kindPlurals: {
    login: "Identifiants",
    token: "Jetons d'API",
    note: "Notes",
    identity: "Identités",
    "ssh-key": "Clés SSH",
    "ssh-passphrase": "Phrases SSH",
  } satisfies Record<Kind, string>,

  /** Label of the main secret, by kind. */
  valueLabels: {
    login: "Mot de passe",
    token: "Jeton",
    note: "Contenu",
    identity: "Valeur",
    "ssh-key": "Valeur",
    "ssh-passphrase": "Phrase de passe",
  } satisfies Record<Kind, string>,

  filters: {
    stale: "À renouveler",
    reused: "Réutilisé",
    short: "Court",
    weak: "Faible",
    no2fa: "Sans 2FA",
  } satisfies Record<Filter, string>,

  classification: {
    project: "Projet",
    specialty: "Spécialité",
    languages: "Langages",
    tags: "Tags",
  } satisfies Record<ClassificationField, string>,

  environments: {
    prod: "Prod",
    preprod: "Préprod",
    local: "Local",
  } satisfies Record<Environment, string>,

  validation: {
    totpCode: "Saisissez le code à 6 chiffres.",
    ownerEmail: "Saisissez l'adresse email du propriétaire.",
    email: "Saisissez une adresse email valide.",
    masterPassword: "Saisissez le mot de passe principal.",
    passwordTooShort: (min: number) => `Le mot de passe doit faire au moins ${min} caractères.`,
    confirmMasterPassword: "Confirmez le mot de passe principal.",
    passwordMismatch: "Les mots de passe ne correspondent pas.",
    url: "Saisissez une adresse URL valide.",
    itemName: "Saisissez le nom de l'élément.",
    required: "Renseignez ce champ.",
  },

  theme: {
    label: "Thème",
    light: "Thème clair",
    dark: "Thème sombre",
  },

  /** Header title, browser tab title and description of each page in the shell. */
  pages: {
    dashboard: { title: "Tableau de bord", description: "Vue d’ensemble de votre coffre Keyfold." },
    vault: { title: "Coffre", description: "Les éléments chiffrés du coffre, par projet et par environnement." },
    ai: { title: "AI", description: "Connectez un agent IA au coffre avec le serveur MCP de Keyfold." },
    settings: {
      title: "Paramètres",
      description: "Mot de passe principal, double authentification et détection des fuites connues.",
    },
    health: { title: "État du système", description: "État du serveur Keyfold et des éléments du coffre." },
  },

  update: {
    short: "Mise à jour",
    ready: "Mise à jour prête",
    detail: "Keyfold se recharge sur la nouvelle version. Un coffre déverrouillé le reste.",
    textLost: "Le texte en cours de saisie sera perdu.",
    action: "Mettre à jour",
    running: "Mise à jour…",
  },
  shell: {
    itemTab: "Élément",
    personalVault: "Coffre personnel",
    searchVault: "Rechercher dans le coffre",
    search: "Rechercher…",
    mainNavigation: "Navigation principale",
    allItems: "Tous les éléments",
    vaultKinds: "Types d’éléments du coffre",
    projects: "Projets",
    environmentsOf: (name: string) => `Environnements de ${name}`,
    noProjectYet: "Aucun projet pour le moment.",
    encryptedNote: "Déchiffré dans ce navigateur",
    healthShort: "État",
    signOut: "Se déconnecter",
    unreadable: (n: number) =>
      `${plural(n, "élément ne peut pas être lu et reste masqué", "éléments ne peuvent pas être lus et restent masqués")}. Les autres restent consultables, mais le coffre est en lecture seule et les indicateurs ne comptent que les éléments lisibles.`,
    seeHealth: "Voir l'état du système",
    /** Followed by the command `kf migrate -apply` and a full stop. */
    oldFormat: (n: number) =>
      `${plural(n, "élément est stocké", "éléments sont stockés")} dans l'ancien format. Pour les réécrire, lancez`,
  },

  search: {
    description: "Recherchez un élément par nom, identifiant, projet, spécialité, langage ou tag.",
    label: "Recherche du coffre",
    placeholder: "Rechercher dans le coffre…",
    unavailable: "Le coffre est indisponible.",
    noItem: "Aucun élément trouvé.",
    empty: "Le coffre est vide.",
    allResults: "Voir tous les résultats",
    tabToType: "Tab pour saisir",
    navigate: "Naviguer",
    escToClose: "Échap pour fermer",
  },

  totp: {
    intro: "Une application comme Aegis, 2FAS ou Google Authenticator donnera un code à chaque déverrouillage.",
    showQr: "Afficher le QR code",
    enabled: "Double authentification activée.",
    qrAlt: "QR code à scanner avec l'application d'authentification",
    manualEntry: "Saisie manuelle",
    appCode: "Code affiché par l'application",
    enable: "Activer",
  },

  languageField: {
    projectLanguages: "Langages du projet",
    edit: "Modifier les langages",
    add: "Ajouter un langage",
    title: "Langages de programmation",
    description: "Sélectionnez les langages utilisés dans ce projet.",
    search: "Rechercher un langage",
    searchPlaceholder: "Rechercher un langage…",
    none: "Aucun langage trouvé.",
    selected: (n: number) => `${n} sélectionné${n > 1 ? "s" : ""}`,
    apply: "Valider",
  },

  /** A list of short texts (tags): singular is the name of one entry. */
  listField: {
    entry: (singular: string, n: number) => `${singular} ${n}`,
    remove: (singular: string, n: number) => `Retirer ${singular.toLowerCase()} ${n}`,
    add: (singular: string) => `Ajouter un ${singular.toLowerCase()}`,
  },

  projectDialog: {
    title: "Nouveau projet",
    description: "Renseignez le nom du projet et les informations qui vous aideront à le retrouver.",
    tag: "Tag",
    create: "Créer le projet",
  },

  unlock: {
    tunnelCommand: "ssh -N -L 127.0.0.1:18717:127.0.0.1:8717 utilisateur@serveur",
    steps: {
      verifyEmail: "Vérifier votre email",
      serverAccess: "Accéder au serveur",
      createVault: "Créer le coffre",
      protectAccess: "Protéger l’accès",
    },
    unlockVault: "Déverrouiller le coffre",
    metaDescription: "Créez ou déverrouillez votre coffre Keyfold. Le mot de passe reste dans ce navigateur.",
    step: (n: number, total: number) => `Étape ${n} sur ${total}`,
    protectTitle: "Protégez l’accès au coffre",
    protectText: "Activez la double authentification pour ouvrir le coffre depuis un autre appareil.",
    unavailable: "Coffre indisponible",
    loadingVault: "Chargement du coffre",
    passwordStays: "Votre mot de passe reste dans ce navigateur.",
    setupSteps: "Étapes de configuration",
    email: {
      title: "Vérifiez votre email",
      introCreate: "Un code envoyé à l’adresse du propriétaire autorise la création du coffre depuis cet appareil.",
      introTotp:
        "Un code envoyé à l’adresse du propriétaire autorise l’activation de la double authentification depuis cet appareil.",
      sent: (email: string) =>
        `Si ${email} est l’adresse du propriétaire, un code vient d’y être envoyé. Il expire dans 10 minutes.`,
      code: "Code reçu par email",
      checking: "Vérification…",
      checkCode: "Valider le code",
      changeAddress: "Changer d’adresse ou renvoyer un code",
      owner: "Email du propriétaire",
      sending: "Envoi…",
      getCode: "Recevoir un code",
    },
    server: {
      titleCreate: "Accédez au serveur",
      titleTotp: "Activez l’accès distant",
      introCreate: "Utilisez SSH pour configurer ce coffre.",
      introTotp: "Activez la double authentification sur une connexion locale.",
      tunnel: "Configurer avec un tunnel SSH",
      adapt: "Dans votre terminal, adaptez le compte et l’adresse du serveur.",
      keepOpenCreate: "Laissez le terminal ouvert, puis créez le coffre dans cet onglet local.",
      keepOpenTotp: "Laissez le terminal ouvert, puis ouvrez le coffre pour activer le second facteur.",
      openLocal: "Ouvrir Keyfold en local",
      notCreated: "Le coffre n’est pas encore créé.",
      totpStillOff: "La double authentification est encore désactivée.",
      setupDone: "J’ai terminé la configuration",
      checkActivation: "Vérifier l’activation",
      haveToken: "J’ai déjà un jeton",
    },
    form: {
      installTokenRequired: "Saisissez votre jeton d’installation.",
      titleCreate: "Créez votre coffre",
      titleUnlock: "Déverrouillez le coffre",
      introCreate: "Ce mot de passe est irrécupérable.",
      introCode: "Saisissez le code de votre application d’authentification.",
      introEmail: "Saisissez votre email et votre mot de passe principal.",
      introPassword: "Saisissez votre mot de passe principal.",
      installToken: "Jeton d’installation",
      installTokenHelp: "Utilisez le code temporaire fourni par l’administrateur.",
      email: "Email",
      /** Completes "Afficher" and "Masquer" on the button of a password field. */
      masterPasswordSecret: "le mot de passe principal",
      minLength: (n: number) => `${n} caractères minimum.`,
      confirm: "Confirmez le mot de passe",
      confirmSecret: "la confirmation du mot de passe",
      creating: "Création du coffre…",
      decrypting: "Déchiffrement…",
      next: "Continuer",
      unlock: "Déverrouiller",
      editCredentials: "Modifier l’email ou le mot de passe",
      backToLocal: "Revenir à l’accès local",
    },
  },

  settings: {
    currentRequired: "Saisissez le mot de passe actuel.",
    confirmNewRequired: "Confirmez le nouveau mot de passe.",
    newMismatch: "Les nouveaux mots de passe ne correspondent pas.",
    fixFields: "Corrigez les champs signalés.",
    passwordChanged: "Mot de passe principal changé.",
    passwordText:
      "Les éléments ne sont pas rechiffrés : seule l'identité du coffre l'est, avec le nouveau mot de passe. Une ancienne copie du dossier de données s'ouvre toujours avec l'ancien.",
    current: "Mot de passe actuel",
    currentSecret: "le mot de passe actuel",
    next: "Nouveau mot de passe",
    nextSecret: "le nouveau mot de passe",
    confirmation: "Confirmation",
    confirmationSecret: "la confirmation du nouveau mot de passe",
    minLength: (n: number) => `${n} caractères au moins.`,
    changePassword: "Changer le mot de passe",
    totpDisabled: "Double authentification désactivée.",
    totpText:
      "Un code à usage unique, en plus du mot de passe, pour ouvrir le coffre dans le navigateur et avec kf unlock. Téléphone perdu : keyfold-server -disable-totp sur la machine du serveur.",
    disable: "Désactiver",
    hibpTitle: "Fuites connues (Have I Been Pwned)",
    hibpText:
      "Le tableau de bord peut comparer vos mots de passe aux fuites publiées. Pour chacun, ce navigateur envoie à api.pwnedpasswords.com les 5 premiers caractères de son empreinte SHA-1, jamais le mot de passe : le service voit votre adresse IP et ces préfixes. Désactivé par défaut.",
    hibpOn: "Vérification des fuites activée.",
    hibpOff: "Vérification des fuites désactivée.",
    hibpSaveFailed: "Impossible d’enregistrer la préférence de vérification des fuites.",
    hibpAllow: "Autoriser la vérification des fuites connues",
    language: "Langue",
    languageText: "L'interface s'affiche en anglais ou en français. Le choix est gardé dans ce navigateur.",
    languageSaveFailed: "Impossible d’enregistrer la langue dans ce navigateur.",
  },

  rename: {
    cannotRemember: "Le navigateur ne permet pas de conserver la reprise du renommage dans cet onglet.",
    cannotForget: "Le navigateur ne permet pas d’effacer cette reprise.",
    unreadable: "Un élément du coffre est illisible. Consultez l’état du système.",
    changed: "Le projet ou ses éléments ont changé. Vérifiez leur affectation dans le coffre.",
    destinationTaken: (destination: string) =>
      `« ${destination} » contient un autre projet ou des éléments qui ne figuraient pas dans ce renommage. Choisissez un nom libre. Si un renommage a été interrompu, vérifiez les deux projets et réaffectez un par un les éléments dont vous connaissez le projet d’origine.`,
  },

  vaultErrors: {
    catalogNotUpdated: (detail: string) => `Catalogue des clés de dépôt non mis à jour : ${detail}`,
    depositsWaiting:
      "Des dépôts des agents attendent encore : un élément du coffre est illisible (voir l'état du système). Réglez-le, puis rouvrez le coffre pour les traiter.",
    depositsNotProcessed: (detail: string) => `Dépôts des agents non traités : ${detail}`,
    readOnly: "Coffre en lecture seule tant qu'un élément est illisible. Le détail est dans l'état du système.",
    nameInOtherView: "Ce nom existe déjà dans une autre vue du coffre. Choisissez un autre nom.",
    changedSinceSend:
      "Le coffre a changé depuis cet envoi. Impossible de confirmer l'enregistrement. Les pièces jointes sont conservées.",
    cannotConfirmSave: "Impossible de confirmer l'enregistrement. Les pièces jointes sont conservées.",
    oldCopyNotDeleted: (detail: string) => `L'ancienne copie n'a pas pu être supprimée. ${detail}`,
    refreshIncomplete: (detail: string) => `Impossible d'actualiser complètement le coffre. ${detail}`,
    saveConfirmed: (warnings: string) => `Enregistrement confirmé. ${warnings}`,
    projectNameTaken: "Un projet porte déjà ce nom.",
    projectChanged: "Ce projet a changé. Vérifiez son contenu avant de réessayer.",
    itemsDetached: (n: number, detail: string) =>
      `Éléments déplacés dans « Sans projet » : ${n}. Réessayez pour terminer. ${detail}`,
    projectChangedDuringDelete: "Le projet a changé pendant la suppression. Vérifiez son contenu avant de réessayer.",
    resumeRenameFirst: "Reprenez d’abord le renommage en cours ou oubliez sa reprise.",
    renameUnverified: (detail: string) => `Impossible de vérifier l’état du renommage. ${detail}`,
    renameInterrupted: "Une modification simultanée a interrompu le renommage. Vérifiez le projet avant de reprendre.",
    renameIncomplete: "Le renommage est incomplet. Vérifiez le projet avant de reprendre.",
    projectRenamed: (detail: string) => `Projet renommé. ${detail}`,
  },

  vault: {
    moveProgress: (moved: number, total: number) => `${moved} sur ${total} déplacements ont été confirmés.`,
    renameProgress: (moved: number, total: number) => `${moved} sur ${total} éléments portent déjà le nouveau nom.`,
    projectRecordOldName: "La fiche du projet porte encore l’ancien nom.",
    renameProject: "Renommer le projet",
    renameTitle: (name: string) => `Renommer « ${name} »`,
    renameText: "Le projet et tous ses éléments, dans tous ses environnements, prennent le nouveau nom.",
    newName: "Nouveau nom",
    forgetHint:
      "Si vous oubliez cette reprise, les éléments resteront dans leurs projets actuels. Vous pourrez les réaffecter un par un depuis leurs fiches.",
    forget: "Oublier la reprise",
    renaming: "Renommage en cours…",
    resume: "Reprendre",
    rename: "Renommer",
    encryptedItems: (n: number) => plural(n, "élément chiffré", "éléments chiffrés"),
    projectRenamed: "Projet renommé.",
    deleteProject: "Supprimer le projet",
    deleteProjectTitle: (name: string) => `Supprimer définitivement « ${name} » ?`,
    deleteProjectText:
      "Le projet est supprimé dans tous ses environnements. Ses éléments seront conservés dans « Sans projet ».",
    projectDeleted: "Projet supprimé.",
    /** Sentences cut around the code and the names of Chrome's buttons they hold. */
    googleImport: {
      summary: "Comment importer mes mots de passe Google ?",
      openProfile: "Sur ordinateur, ouvrez le profil Chrome qui contient vos comptes. Saisissez",
      addressBar: "dans la barre d’adresse. Sous",
      exportPasswords: "Exporter les mots de passe",
      click: ", cliquez sur",
      downloadFile: "Télécharger le fichier",
      chooseFolder:
        ". Choisissez un dossier local non partagé, car le fichier CSV contient vos mots de passe en clair.",
      useCommand: "Dans le terminal, utilisez la commande Keyfold (",
      replacePath:
        ") configurée pour ce coffre. Remplacez le chemin par celui du fichier téléchargé et gardez les guillemets.",
      command: 'kf import -format csv "/chemin/vers/Chrome Passwords.csv"',
      imported:
        "Le terminal indique combien de comptes ont été importés ou étaient déjà présents. Actualisez le coffre et recherchez un site importé. Sa fiche reprend le site, le mot de passe, la note éventuelle et votre adresse e-mail ou nom d’utilisateur dans le champ",
      importedField: "Identifiant",
      importedEnd: ".",
      cleanUp: "Après avoir vérifié vos comptes, supprimez le fichier CSV et videz la corbeille.",
    },
    searchItems: "Rechercher dans les éléments du coffre",
    searchPlaceholder: "Nom, identifiant, projet, tag…",
    filterByKind: "Filtrer par type",
    allKinds: "Tous les types",
    filterByStatus: "Filtrer par état",
    allStatuses: "Tous les états",
    allEnvironments: "Tous les environnements",
    allValues: "Toutes les valeurs",
    clearFilters: "Effacer les filtres",
    results: (n: number) => plural(n, "résultat", "résultats"),
    emptyView: "Aucun élément dans cette vue",
    emptyVaultText:
      "Ajoutez un identifiant, un jeton d'API, une note, une clé SSH ou importez un export avec kf import.",
    emptyViewText: "Ajoutez un élément ou choisissez une autre vue dans la barre latérale.",
    noResult: "Aucun résultat",
    noMatch: "Aucun élément ne correspond à ces filtres.",
    noItemOfKind: "Le coffre ne contient aucun élément de ce type.",
    seeWholeVault: "Voir tout le coffre",
    modified: "Modifié",
    actions: "Actions",
    sortBy: (column: string) => `Trier par ${column}`,
    copyValue: "Copier la valeur",
    copiedCleared: (seconds: number) => `Copié, effacé dans ${seconds} s`,
  },

  item: {
    notFound: "Élément introuvable",
    readingVault: "Lecture du coffre.",
    maybeDeleted: "Il a peut-être été supprimé.",
    reasons: {
      stale: (days: number, limit: number) => `Non modifié depuis ${plural(days, "jour", "jours")} (plus de ${limit}).`,
      reused: (names: string) => `Même valeur que : ${names}.`,
      short: (length: number, limit: number) => `${plural(length, "caractère", "caractères")}, moins de ${limit}.`,
      weak: (bits: number, limit: number) => `Force estimée : ${bits} bits, moins de ${limit}.`,
      no2fa: "Ce site a une adresse mais aucun secret de double authentification n'est enregistré.",
    },
    modifiedOn: (date: string) => `Modifié le ${date}`,
    classification: "Classement",
    addresses: "Adresses",
    address: "Adresse",
    sshPublicKey: "Clé publique SSH",
    fingerprint: "Empreinte",
    sshPrivateKey: "Clé privée SSH",
    download: (name: string) => `Télécharger ${name}`,
    previousValues: "Valeurs précédentes",
    replacedOn: (date: string) => `Remplacée le ${date}`,
    copyThisValue: "Copier cette valeur",
    restore: "Restaurer",
    created: "Créé le",
    modified: "Modifié le",
    deleteTitle: (name: string) => `Supprimer « ${name} » ?`,
    deleteText: "L'élément et ses pièces jointes sont effacés du coffre. Cette action ne peut pas être annulée.",
    edit: "Modifier",
    hide: (label: string) => `Masquer : ${label}`,
    show: (label: string) => `Afficher : ${label}`,
    copy: (label: string) => `Copier : ${label}`,
    /** clearSeconds: set for a secret, which leaves the clipboard after that delay. */
    copied: (clearSeconds: number | null) =>
      `Copié dans le presse-papiers${clearSeconds === null ? "" : `, effacé dans ${clearSeconds} s`}.`,
    totpInvalid: "Le secret TOTP enregistré est invalide.",
    copyCode: "Copier le code",
    editTitle: "Modifier l'élément",
    formText: "Tout est chiffré dans ce navigateur avant l'envoi.",
    content: "Contenu",
    nameTaken: "Ce nom est déjà pris dans le coffre. Choisissez un autre nom.",
    willReplace: (name: string) => `« ${name} » existe déjà : l'enregistrement remplacera cet élément.`,
    hideValue: "Masquer la valeur",
    showValue: "Afficher la valeur",
    generate: "Générer une valeur",
    generatePassword: "Mot de passe (24 caractères)",
    generatePassphrase: "Phrase de passe (6 mots)",
    /** weakLimit: set when the value will be flagged as weak. */
    strength: (length: number, bits: number, weakLimit: number | null) =>
      `${plural(length, "caractère", "caractères")}, force estimée ${bits} bits${weakLimit === null ? "" : ` : sera signalé comme faible (moins de ${weakLimit})`}`,
    addressNumber: (n: number) => `Adresse ${n}`,
    removeAddress: (n: number) => `Retirer l'adresse ${n}`,
    addAddress: "Ajouter une adresse",
    totpField: "Double authentification (TOTP)",
    totpPlaceholder: "otpauth://totp/… ou secret base32",
    organization: "Organisation",
    customFields: "Champs personnalisés",
    fieldName: (n: number) => `Nom du champ ${n}`,
    fieldValue: (n: number) => `Valeur du champ ${n}`,
    value: "Valeur",
    fieldHidden: (n: number) => `Champ ${n} masqué : le rendre visible`,
    hideField: (n: number) => `Masquer le champ ${n}`,
    removeField: (n: number) => `Retirer le champ ${n}`,
    addField: "Ajouter un champ",
    folder: "Dossier",
    remove: (name: string) => `Retirer ${name}`,
    uploading: "Chiffrement et envoi…",
    attach: "Joindre un fichier",
    unconfirmed:
      "Vous pouvez vérifier le dernier envoi ou fermer ce formulaire. Les pièces jointes de cet envoi sont conservées.",
    checkAndRetry: "Vérifier et réessayer",
    save: "Enregistrer",
    discardTitle: "Abandonner les modifications ?",
    discardText: "Les modifications non enregistrées seront perdues.",
    keepEditing: "Continuer la saisie",
    discard: "Abandonner",
  },

  dashboard: {
    tabs: { health: "Santé", security: "Sécurité", content: "Contenu" },
    subtitle: "État du coffre, calculé dans ce navigateur.",
    emptyText: "Les indicateurs apparaîtront dès que vous aurez enregistré un premier élément.",
    oldest: (name: string, days: number) => `Le plus ancien : « ${name} », ${plural(days, "jour", "jours")}`,
    nothingStale: (days: number) => `Rien n'a plus de ${days} jours`,
    reused: "Valeurs réutilisées",
    reusedGroups: (n: number) => `${plural(n, "groupe", "groupes")} de valeurs identiques`,
    allUnique: "Chaque secret a une valeur unique",
    short: "Mots de passe courts",
    shortHelper: (limit: number, passwords: number) =>
      `Moins de ${limit} caractères, sur ${plural(passwords, "mot de passe ou phrase de passe", "mots de passe et phrases de passe")}`,
    weak: "Mots de passe faibles",
    weakHelper: (bits: number, passwords: number) =>
      `Force estimée sous ${bits} bits, sur ${plural(passwords, "mot de passe ou phrase de passe", "mots de passe et phrases de passe")}`,
    no2fa: "Sites sans double authentification",
    no2faHelper: (sites: number) =>
      `Identifiants avec une adresse et sans secret TOTP, sur ${plural(sites, "site", "sites")}`,
    breaches: "Fuites connues",
    breachesText:
      "Compare vos mots de passe aux fuites publiées sur Have I Been Pwned. Seuls les 5 premiers caractères de l'empreinte SHA-1 de chaque mot de passe quittent ce navigateur.",
    /** Three parts of one sentence: the second is the link to the settings. */
    breachesOff: "Désactivé.",
    breachesEnable: "Activez-le dans les paramètres",
    breachesToCheck: "pour lancer une vérification.",
    checkAgain: "Vérifier à nouveau",
    checkNow: "Vérifier maintenant",
    noneFound: (checked: number) =>
      `Aucun des ${plural(checked, "mot de passe vérifié", "mots de passe vérifiés")} n'apparaît dans une fuite connue.`,
    seen: (count: number) => `vu ${number(count)} fois`,
    recentlyModified: (n: number, days: number) => `${plural(n, "modifié", "modifiés")} ces ${days} derniers jours`,
    hideGrowth: "Masquer la croissance",
    showGrowth: "Voir la croissance",
    byKind: "Répartition par type",
    byKindText: "Nombre d'éléments par type.",
    growth: "Croissance du coffre",
    growthText: "Nombre total d'éléments à la fin de chaque mois, d'après leur date de création.",
    updates: "Modifications par mois",
    updatesText: "Éléments dont la dernière modification tombe dans le mois.",
    seeItems: "Voir les éléments",
    toHandle: "À traiter",
    nothingToReport: "Rien à signaler",
    notEnoughHistory: (months: number, min: number) =>
      `Pas encore assez d'historique pour un graphique : ${plural(months, "mois", "mois")} de données, il en faut au moins ${min}.`,
    itemCount: (n: number) => plural(n, "élément", "éléments"),
    monthlyAverage: (average: number) => `${number(average)} par mois en moyenne`,
    average: (average: number) => `Moyenne : ${number(average)}`,
  },

  health: {
    /** What each indicator checks, as kf.vaultHealth (MCP) documents it. */
    rules: {
      stale: (days: number) => `Non modifiés depuis plus de ${days} jours`,
      reused: "Même secret qu'un autre élément",
      short: (length: number) => `Mots de passe de moins de ${length} caractères`,
      weak: (bits: number) => `Force estimée sous ${bits} bits`,
      no2fa: "Sites sans secret de double authentification",
    },
    subtitle: "Serveur, données chiffrées et indicateurs du coffre.",
    lastAnswer: (when: string) => `Dernière réponse du serveur ${when}.`,
    recheck: "Revérifier",
    serverError: "Serveur injoignable ou en erreur",
    unreadableItems: (n: number) => plural(n, "élément illisible", "éléments illisibles"),
    unreadableText:
      "Fichier abîmé, ou format plus récent que cette application. Mettez d'abord Keyfold à jour : un format plus récent redevient lisible. Sinon, restaurez une sauvegarde. Supprimer le fichier sur le serveur efface l'élément pour de bon. En attendant, le coffre est en lecture seule.",
    server: "Serveur",
    online: (since: string) => `En ligne, démarré ${since}`,
    encryptedFiles: "Fichiers chiffrés du coffre",
    decryptedWithUnreadable: (decrypted: number, unreadable: number) =>
      `${number(decrypted)} déchiffrés ici, ${plural(unreadable, "illisible", "illisibles")}. Le détail est en haut de cette page.`,
    decryptedHere: (items: number, projects: number) =>
      `${plural(items, "élément", "éléments")} et ${plural(projects, "fiche projet", "fiches projet")} déchiffrés dans ce navigateur`,
    totalDiffers: "Le total du serveur diffère de l'inventaire. Revérifiez.",
    readingInventory: "Lecture de l'inventaire en cours…",
    inventoryUnreadable: "Impossible de lire l'inventaire des éléments. Revérifiez.",
    attachmentSizes: (total: string, max: string) => `${total} au total, ${max} au plus par fichier.`,
    checking: "Vérification en cours…",
    checkIncomplete:
      "Vérification incomplète. Les inventaires doivent être lisibles et correspondre aux totaux du serveur.",
    attachmentGaps: (missing: number, unreferenced: number) =>
      `${plural(missing, "pièce jointe manquante", "pièces jointes manquantes")}, ${plural(unreferenced, "fichier sans référence", "fichiers sans référence")}.`,
    attachmentsOk: "Toutes les pièces jointes référencées sont présentes. Le contenu est vérifié au téléchargement.",
    freeSpace: "Espace disque libre",
    onDataDisk: "Sur le disque du répertoire de données",
    lessThanMaxBlob: "Moins que la taille maximale d'une pièce jointe",
    codeRequired: "Un code est demandé pour télécharger l'identité",
    noCode: "L'identité chiffrée se télécharge sans code.",
    enableIt: "L'activer",
    sessions: "Sessions ouvertes",
    sessionsHelper: "Navigateurs et CLI déverrouillés, celle-ci comprise",
    indicators: "Indicateurs du coffre",
    readableOnly: (n: number) =>
      `Calculés sur les éléments lisibles seulement : ${plural(n, "élément illisible n'est pas compté", "éléments illisibles ne sont pas comptés")}.`,
    toCheck: "À voir",
  },

  ai: {
    localProject: {
      title: "Relier un projet local",
      intro:
        "Ouvrez le dossier dans votre terminal de confiance. Il doit déjà contenir un fichier privé .env ou .env.local, par exemple, en mode 0600. Si plusieurs fichiers conviennent, choisissez la destination dans kf init. Un modèle .env.example seul ne suffit pas.",
      folder:
        "Vous pouvez fermer le terminal. L’agent dispose de 20 minutes pour écrire chaque variable une fois via le MCP ou kf agent deliver. Pour annuler les autorisations restantes de ce dossier, lancez kf agent revoke.",
      options: "Configurer le serveur ou choisir les associations dans le navigateur",
      server: "Si votre CLI ne connaît pas encore ce serveur, définissez son adresse avant de lancer kf init.",
      browser: "Pour choisir les associations ici, ouvrez le lien produit par cette autre commande.",
      privacy:
        "Le lien contient le nom du projet, les variables détectées et les chemins relatifs. Gardez-le privé. Aucune valeur du coffre ou des fichiers .env n’y figure.",
      invalid: "Lien de projet invalide. Relancez la détection depuis le bon dossier.",
      detected: (name: string, count: number) =>
        `${name} · ${plural(count, "variable détectée", "variables détectées")}`,
      review:
        "Vérifiez le projet et chaque destination. Seuls les jetons, identifiants et phrases secrètes SSH locaux ou sans environnement sont proposés.",
      missing: "Aucun élément compatible. Ajoutez un jeton local dans le coffre, puis rouvrez le lien.",
      unavailable:
        "Le coffre est incomplet. Rechargez la page après avoir vérifié que tous les éléments sont lisibles.",
      chooseVariable: "Choisir une variable",
      variable: "Variable à écrire",
      usedBy: "Reçue par l’application sous le nom",
      destination: "Fichier de destination",
      chooseItem: "Choisir un élément",
      item: "Élément du coffre",
      suggested: "Suggestion",
      add: "Ajouter à la sélection",
      remove: (key: string) => `Retirer ${key} de la sélection`,
      selected: (n: number) => plural(n, "association à valider", "associations à valider"),
      apply:
        "Dans le même dossier, déverrouillez la CLI si nécessaire, puis exécutez la commande d’association. Elle enregistre le profil privé sans écrire de secret.",
      session:
        "Démarrez ensuite la console propriétaire. Partagez uniquement le socket de session avec un agent isolé. Dans la console, tapez refresh, vérifiez la destination et approuvez chaque écriture. L’agent répète sa demande après votre accord.",
      isolation:
        "Gardez le fichier, le coffre et l’application qui utilise la clé hors de portée de l’agent. Un terminal non isolé peut relire le fichier.",
      copyFailed: "Copie impossible. Sélectionnez la commande et copiez-la manuellement.",
      reset: "Fermer le projet",
    },
    integrations: {
      title: "Intégrations",
      intro:
        "Sur le poste propriétaire, remplacez FILE par le chemin du profil et créez un rapport avant de lancer une session MCP. Ouvrez uniquement votre propre rapport. Le navigateur le lit localement.",
      file: "Rapport JSON local (2 Mio maximum)",
      loading: "Lecture du rapport…",
      failed: "Lecture impossible. Générez un nouveau rapport JSON de 2 Mio maximum et sélectionnez-le.",
      revision: "Empreinte SHA-256",
      empty: "Aucun service dans ce rapport.",
      filter: "Filtrer par service ou par nom d’outil",
      noMatch: "Aucun résultat. Effacez le filtre pour revoir tous les services.",
      version: "Version",
      protocol: "Protocole",
      unknown: "Inconnu",
      ready: "Prêt",
      pending: "En attente d’approbation",
      unavailable: "Indisponible",
      added: "Ajouts",
      removed: "Retraits",
      changed: "Modifications",
      blocked: "Accès bloqués",
      retry: "Un service est indisponible. Vérifiez la connexion et générez un nouveau rapport.",
      review:
        "Vérifiez tous les changements et comparez l’empreinte à celle de la CLI. Pour approuver cette révision complète, remplacez FILE par le même profil et exécutez la commande dans votre terminal.",
    },
    agentProfile: {
      title: "Profil d’accès limité",
      intro:
        "Autorisez des requêtes GET et des appels MCP précis sur des services de confiance. Le navigateur prépare le fichier localement. Indiquez uniquement le nom de l’élément du coffre qui contient le jeton Bearer. Ne saisissez jamais sa valeur.",
      profile: "Nom du profil",
      ttl: "Durée (secondes)",
      calls: "Nombre maximal d’appels",
      rule: "Règle",
      kind: "Type de requête",
      endpoint: "URL HTTPS complète du serveur MCP",
      tool: "Nom exact de l’outil",
      arguments: "Arguments fixes (objet JSON)",
      public:
        "Ces arguments seront visibles par le client. Utilisez {} pour un appel sans arguments. Avant de lancer la session, vérifiez le rapport dans Intégrations.",
      invalidMcp: "Vérifiez l’URL HTTPS sans paramètres, le nom de l’élément et les champs à renvoyer.",
      invalidArgs:
        "Indiquez le nom de l’outil et un objet JSON valide contenant des arguments publics. Utilisez des chaînes pour les grands identifiants.",
      duplicate:
        "Utilisez un nom unique par opération. Dans un même service, chaque chemin GET et chaque combinaison d’outil et d’arguments doivent être uniques.",
      name: "Nom de l’opération",
      service: "Service",
      origin: "Origine HTTPS",
      path: "Chemin exact",
      item: "Nom de l’élément du coffre",
      fields: "Champs publics, séparés par des virgules",
      approval: "Exiger mon accord avant chaque appel",
      add: "Ajouter une règle",
      remove: "Retirer la règle",
      confirm: "Retirer cette règle du profil ?",
      download: "Télécharger le profil JSON",
      invalid:
        "Vérifiez l’origine HTTPS sans chemin, le chemin sans paramètres, le nom de l’élément et les champs à renvoyer.",

      identifier:
        "Commencez par une lettre ou un chiffre. Utilisez des lettres sans accent, des chiffres, des points, des tirets ou des tirets bas.",
      local:
        "Sur le poste propriétaire, déverrouillez le coffre et ouvrez un terminal dans le dossier du fichier téléchargé.",
      boundary:
        "Gardez ce fichier sur le poste propriétaire. Partagez uniquement le socket de session avec le client isolé. Pour examiner les demandes, les accepter, les refuser ou révoquer la session, remplacez ID par son identifiant.",
      started: "Téléchargement demandé.",
      failed: "Impossible de préparer le fichier. Réessayez.",
    },
    fullAccess: "Accès complet (coffre déverrouillé)",
    /** Three parts of one sentence, around `kf.vaultHealth` and the unlock command. */
    fullAccessAdds: "Ce mode ajoute la fonction",
    fullAccessReads: "et vérifie les doublons de valeur à l'import, mais il lit le coffre : déverrouillez-le avec",
    fullAccessBefore: "avant chaque session.",
    deposits: "Dépôts des agents",
    depositsAdded: (names: string) => `Ajoutés à l'ouverture du coffre : ${names}.`,
    conflictsText:
      "Ces dépôts portent le nom d'un élément qui a une autre valeur. Un agent ou une clé volée peut tenter de remplacer un vrai secret : vérifiez avant de remplacer.",
    depositedBy: (key: string, date: string) => `Déposé par la clé « ${key} », le ${date}`,
    replace: "Remplacer",
    replaceTitle: (name: string) => `Remplacer « ${name} » ?`,
    replaceText: (key: string) =>
      `Ce que « ${key} » a déposé remplace la valeur et les champs qu'il renseigne (note, identifiant, projet, adresses, champs, clé SSH). L'ancienne valeur reste dans l'historique de l'élément.`,
    keepBoth: "Garder les deux",
    reject: "Refuser",
    keyNameRequired: "Donnez un nom à la clé, par exemple « Claude Code PC ».",
    keyRevoked: (name: string) => `Clé « ${name} » révoquée.`,
    depositKeys: "Clés de dépôt",
    /** Two parts of one text, around the command `kf mcp -deposit`. */
    depositKeysAgent: "Une clé de dépôt laisse un agent IA (",
    depositKeysText:
      ") ajouter des secrets et lister les noms, sans déverrouiller le coffre. Elle ne peut lire aucune valeur. Ses dépôts entrent dans le coffre à votre prochaine ouverture : un nouveau nom est ajouté, un nom déjà pris attend votre choix ci-dessus.",
    keyCreated: (name: string) => `Clé « ${name} » créée. Copiez-la maintenant : elle ne sera plus affichée.`,
    /** Three parts of one text, after `kf`, after `PATH` and after `-e SSL_CERT_DIR=`. */
    pathMustHold: "doit être dans le",
    pathPrivateCertificate: ". Si ce serveur utilise un certificat privé, ajoutez",
    pathCertificateFolder: "suivi du dossier qui contient son certificat racine.",
    commandCopied: "Commande copiée.",
    copyCommand: "Copier la commande",
    keyCopied: "J'ai copié la clé",
    noKey: "Aucune clé de dépôt.",
    createdOn: (date: string) => `Créée le ${date}`,
    revokeKey: (name: string) => `Révoquer la clé ${name}`,
    revoke: "Révoquer",
    revokeTitle: (name: string) => `Révoquer « ${name} » ?`,
    revokeText: "L'agent qui l'utilise ne peut plus déposer ni lister. Ses dépôts en attente sont supprimés.",
    newKeyName: "Nom de la nouvelle clé",
    createKey: "Créer la clé",
  },
};

export type Messages = typeof fr;
