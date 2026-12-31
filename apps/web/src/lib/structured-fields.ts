import type { Field, Kind } from "@keyfold/vault-core";

const cards = {
  cardholderName: ["Cardholder", "Titulaire"],
  brand: ["Brand", "Réseau"],
  number: ["Card number", "Numéro de carte"],
  expMonth: ["Expiration month", "Mois d’expiration"],
  expYear: ["Expiration year", "Année d’expiration"],
  code: ["Security code", "Cryptogramme"],
};
const identities = {
  title: ["Title", "Civilité"],
  firstName: ["First name", "Prénom"],
  middleName: ["Middle name", "Autre prénom"],
  lastName: ["Last name", "Nom"],
  username: ["Username", "Identifiant"],
  company: ["Company", "Entreprise"],
  address1: ["Address", "Adresse"],
  address2: ["Address line 2", "Complément d’adresse"],
  address3: ["Address line 3", "Autre complément"],
  city: ["City", "Ville"],
  state: ["Region", "Région"],
  postalCode: ["Postal code", "Code postal"],
  country: ["Country", "Pays"],
  email: ["Email", "E-mail"],
  phone: ["Phone", "Téléphone"],
  ssn: ["National ID", "Numéro national"],
  passportNumber: ["Passport number", "Numéro de passeport"],
  licenseNumber: ["Driver’s license", "Numéro de permis"],
};
export function structuredLabels(kind: Kind, french: boolean) {
  const labels = kind === "card" ? cards : kind === "identity" ? identities : {};
  return new Map(Object.entries<string[]>(labels).map(([key, text]) => [key, text[french ? 1 : 0]]));
}

export function sensitiveField(kind: Kind, name: string) {
  return (
    (kind === "card" && ["number", "code"].includes(name)) ||
    (kind === "identity" && ["ssn", "passportNumber", "licenseNumber"].includes(name))
  );
}

export function changeField(fields: Field[], kind: Kind, name: string, value: string) {
  const index = fields.findIndex((f) => f.name === name);
  if (!value) return fields.filter((_, i) => i !== index);
  const updated = { name, value, hidden: fields[index]?.hidden || sensitiveField(kind, name) || undefined };
  return index < 0 ? [...fields, updated] : fields.map((f, i) => (i === index ? updated : f));
}

export function invalidCardField(fields: Field[]) {
  const get = (name: string) => fields.find((f) => f.name === name)?.value ?? "";
  if (!/^\d{8,19}$/.test(get("number").replace(/[ -]/g, ""))) return "number";
  if (get("code") && !/^\d{3,4}$/.test(get("code"))) return "code";
  if (get("expMonth") && !/^(?:0?[1-9]|1[0-2])$/.test(get("expMonth"))) return "expMonth";
  if (get("expYear") && !/^(?:\d{2}|\d{4})$/.test(get("expYear"))) return "expYear";
  if (!!get("expYear") !== !!get("expMonth")) return get("expYear") ? "expMonth" : "expYear";
}

// URI policy indexes travel with their original URLs when an address is removed.
// Leave malformed policies invalid so matching clients continue to reject them.
export function removeAddress(urls: string[], fields: Field[], index: number) {
  const prefix = "keyfold:uri-match:";
  return {
    urls: urls.filter((_, i) => i !== index),
    fields: fields.flatMap((field) => {
      if (!field.name.startsWith(prefix)) return [field];
      const raw = field.name.slice(prefix.length),
        i = Number(raw);
      if (!Number.isSafeInteger(i) || String(i) !== raw || i < 0 || i >= urls.length) return [field];
      if (i === index) return [];
      return [i > index ? { ...field, name: `${prefix}${i - 1}` } : field];
    }),
  };
}
