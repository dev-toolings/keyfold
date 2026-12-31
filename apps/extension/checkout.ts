import type { Field } from "../../packages/vault-core/src/item";

const mapping: Record<"card" | "identity", Record<string, [string, string]>> = {
  card: {
    cardholderName: ["cc-name", "Cardholder"],
    number: ["cc-number", "Card number"],
    expMonth: ["cc-exp-month", "Expiry month"],
    expYear: ["cc-exp-year", "Expiry year"],
    code: ["cc-csc", "Security code"],
  },
  identity: {
    firstName: ["given-name", "First name"],
    lastName: ["family-name", "Last name"],
    middleName: ["additional-name", "Middle name"],
    address1: ["address-line1", "Street address"],
    address2: ["address-line2", "Address line 2"],
    city: ["address-level2", "City"],
    state: ["address-level1", "State"],
    postalCode: ["postal-code", "Postal code"],
    country: ["country-name", "Country"],
    company: ["organization", "Company"],
    phone: ["tel", "Phone"],
    email: ["email", "Email"],
  },
};

export function checkout(kind: "card" | "identity", fields: Field[]) {
  const choices: { field: string; label: string; value: string }[] = [];
  for (const [key, [field, label]] of Object.entries(mapping[kind])) {
    const candidates = fields.filter((f) => f.name === key && f.value);
    if (candidates.length !== 1) continue;
    const value = candidates[0].value;
    const digits = value.replace(/[^0-9]/g, "");
    choices.push({
      field,
      value,
      label: field === "cc-number" && digits.length >= 8 ? `Card ending in ${digits.slice(-4)}` : label,
    });
  }
  return choices;
}
