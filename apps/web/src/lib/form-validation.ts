import { KINDS, type Kind, MIN_MASTER_PASSWORD_LENGTH } from "@keyfold/vault-core";
import { z } from "zod";
import { t } from "@/i18n";

// Each message is read when a check fails, so it is in the language shown at that time.

export const totpCodeSchema = z
  .string()
  .trim()
  .regex(/^[0-9]{6}$/, { error: () => t().validation.totpCode });

export const setupEmailSchema = z
  .string()
  .trim()
  .min(1, { error: () => t().validation.ownerEmail })
  .pipe(z.email({ error: () => t().validation.email }));

const masterPasswordSchema = z.string().min(1, { error: () => t().validation.masterPassword });

export const newMasterPasswordSchema = masterPasswordSchema.refine(
  (password) => !password || [...password].length >= MIN_MASTER_PASSWORD_LENGTH,
  { error: () => t().validation.passwordTooShort(MIN_MASTER_PASSWORD_LENGTH) },
);

export const createVaultSchema = z
  .object({
    password: newMasterPasswordSchema,
    confirm: z.string().min(1, { error: () => t().validation.confirmMasterPassword }),
    installToken: z.string().trim(),
  })
  .refine(({ password, confirm }) => !password || !confirm || password === confirm, {
    path: ["confirm"],
    error: () => t().validation.passwordMismatch,
  });

export const recoveryOrTotpSchema = z
  .string()
  .trim()
  .regex(/^(?:[0-9]{6}|[a-f0-9]{32})$/i, { error: () => t().validation.recoveryCode });
export const unlockVaultSchema = z.object({
  password: masterPasswordSchema,
  code: recoveryOrTotpSchema.optional(),
});

// These kinds can store their content in custom fields or in the SSH key.
export const OPTIONAL_VALUE_KINDS: Kind[] = ["identity", "card", "ssh-key"];

const itemAddressSchema = z
  .string()
  .trim()
  .pipe(z.union([z.literal(""), z.url()], { error: () => t().validation.url }));

export const itemFormSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, { error: () => t().validation.itemName }),
    kind: z.enum(KINDS),
    value: z.string(),
    urls: z.array(itemAddressSchema),
  })
  .refine(({ kind, value }) => value !== "" || OPTIONAL_VALUE_KINDS.includes(kind), {
    path: ["value"],
    error: () => t().validation.required,
  });
