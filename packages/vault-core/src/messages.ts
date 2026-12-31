// The error texts of this package, in English and French. The application
// picks the language with setLocale; English is the default. French is the
// source: the English catalog must have the same keys, or tsc fails.

export type Locale = "en" | "fr";

const fr = {
  nameTaken:
    "Un élément portant ce nom a été ajouté ou renommé ailleurs entre-temps : rechargez la page et recommencez.",
  sessionExpired: "session expirée",
  offlineReadOnly: "Le coffre est en lecture seule hors ligne.",
  offlineExpired: "Accès hors ligne expiré. Reconnectez-vous au serveur pour le renouveler.",
  pendingChanges: "Synchronisez les modifications locales avant de continuer.",
  passwordChangedOfflineSuspended:
    "Mot de passe modifié sur le serveur. Rechargez le coffre en ligne pour rétablir l’accès hors ligne.",
  offlineUnavailable: "Accès hors ligne indisponible sur cet appareil.",
  serverUnreachable: "Serveur du coffre injoignable. Vérifiez votre connexion, puis réessayez.",
  apiVersionUnknown: "Le serveur du coffre ne connaît pas cette version de l'API. Relancez-le (make dev).",
  itemChangedElsewhere: "Cet élément a été modifié ailleurs entre-temps : rechargez la page et recommencez.",
  attachmentTooLarge: "Pièce jointe trop volumineuse pour ce serveur (option -max-blob).",
  tooManyCodes: "Trop de codes incorrects : réessayez dans 15 minutes.",
  installTokenRefused:
    "Jeton d'installation manquant ou incorrect. Il figure dans le journal du serveur au premier démarrage.",
  wrongCode: "Code incorrect.",
  codeNoLongerValid: "Ce code n'est plus valable : demandez-en un nouveau.",
  emailCheckExpired: "La vérification par email a expiré : demandez un nouveau code.",
  wrongEmail: "Email incorrect.",
  totpCodeRequired: "Code de double authentification requis.",
  serverError: (status: number) => `erreur serveur ${status}`,
  masterPasswordTooShort: (min: number) => `Le mot de passe principal doit faire au moins ${min} caractères.`,
  wrongPassword: "Mot de passe incorrect.",
  identityMismatch: "L'identité ne correspond pas au coffre.",
  newPasswordTooShort: (min: number) => `Le nouveau mot de passe doit faire au moins ${min} caractères.`,
  wrongCurrentPassword: "Mot de passe actuel incorrect.",
  newIdentityMismatch: "Le nouveau fichier d'identité ne correspond pas au coffre : rien n'a été changé.",
  reloadBeforeItemChange: "Rechargez le coffre avant de modifier cet élément.",
  invalidProject: "Fiche projet invalide.",
  reloadBeforeProjectChange: "Rechargez le coffre avant de modifier ce projet.",
  reloadBeforeProjectDelete: "Rechargez le coffre avant de supprimer ce projet.",
  depositGone: "Ce dépôt n'existe plus : sa clé a été révoquée ou il a déjà été traité.",
  invalidAttachmentList: "L'inventaire des pièces jointes reçu du serveur est invalide.",
  attachmentAltered: (name: string) => `La pièce jointe « ${name} » est altérée.`,
  unknownEnvironment: (value: string, allowed: string) =>
    `Environnement inconnu : ${value}. Valeurs autorisées : ${allowed}.`,
  itemTooRecent: (v: number) => `Élément au format v${v}, plus récent que cette application.`,
  projectFormatReserved: "Le format v4 est réservé aux projets.",
  hibpStatus: (status: number) => `Have I Been Pwned a répondu ${status}.`,
  itemFormatRefused: (name: string, v: number, a: number, b: number, c: number, d: number) =>
    `Élément « ${name} » au format v${v}, attendu v${a}, v${b}, v${c} ou v${d}.`,
  unknownKind: (kind: string) => `Type inconnu : ${kind}.`,
  invalidTotpSecret: "Secret TOTP invalide.",
  invalidTotpUri: "URI TOTP invalide.",
};

type Messages = typeof fr;

const en: Messages = {
  nameTaken: "An item with this name was added or renamed elsewhere in the meantime: reload the page and try again.",
  sessionExpired: "session expired",
  offlineReadOnly: "The vault is read-only while offline.",
  offlineExpired: "Offline access expired. Reconnect to the server to renew it.",
  pendingChanges: "Sync local changes before continuing.",
  passwordChangedOfflineSuspended: "Password changed on the server. Reload the vault online to restore offline access.",
  offlineUnavailable: "Offline access is unavailable on this device.",
  serverUnreachable: "Vault server unreachable. Check your connection, then try again.",
  apiVersionUnknown: "The vault server does not know this version of the API. Restart it (make dev).",
  itemChangedElsewhere: "This item was changed elsewhere in the meantime: reload the page and try again.",
  attachmentTooLarge: "Attachment too large for this server (-max-blob option).",
  tooManyCodes: "Too many wrong codes: try again in 15 minutes.",
  installTokenRefused: "Install token missing or wrong. The server log shows it at the first start.",
  wrongCode: "Wrong code.",
  codeNoLongerValid: "This code is no longer valid: ask for a new one.",
  emailCheckExpired: "The email check has expired: ask for a new code.",
  wrongEmail: "Wrong email.",
  totpCodeRequired: "Two-factor code required.",
  serverError: (status) => `server error ${status}`,
  masterPasswordTooShort: (min) => `The master password must be at least ${min} characters long.`,
  wrongPassword: "Wrong password.",
  identityMismatch: "The identity does not match the vault.",
  newPasswordTooShort: (min) => `The new password must be at least ${min} characters long.`,
  wrongCurrentPassword: "Wrong current password.",
  newIdentityMismatch: "The new identity file does not match the vault: nothing was changed.",
  reloadBeforeItemChange: "Reload the vault before changing this item.",
  invalidProject: "Invalid project record.",
  reloadBeforeProjectChange: "Reload the vault before changing this project.",
  reloadBeforeProjectDelete: "Reload the vault before deleting this project.",
  depositGone: "This deposit no longer exists: its key was revoked or it was already handled.",
  invalidAttachmentList: "The attachment list received from the server is invalid.",
  attachmentAltered: (name) => `The attachment "${name}" has been altered.`,
  unknownEnvironment: (value, allowed) => `Unknown environment: ${value}. Allowed values: ${allowed}.`,
  itemTooRecent: (v) => `Item in format v${v}, newer than this application.`,
  projectFormatReserved: "Format v4 is reserved for projects.",
  hibpStatus: (status) => `Have I Been Pwned answered ${status}.`,
  itemFormatRefused: (name, v, a, b, c, d) => `Item "${name}" in format v${v}, expected v${a}, v${b}, v${c} or v${d}.`,
  unknownKind: (kind) => `Unknown type: ${kind}.`,
  invalidTotpSecret: "Invalid TOTP secret.",
  invalidTotpUri: "Invalid TOTP URI.",
};

let current: Messages = en;

/** Picks the language of the errors this package throws from now on. */
export function setLocale(locale: Locale): void {
  current = locale === "fr" ? fr : en;
}

/** The catalog of the current language, read at throw time. */
export function messages(): Messages {
  return current;
}
