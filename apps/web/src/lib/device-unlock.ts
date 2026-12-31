import { fromBase64, type OfflineCopy, toBase64 } from "@keyfold/vault-core";

type Enrollment = {
  id: string;
  pin: boolean;
  failures: number;
  binding: string;
  iv: Uint8Array<ArrayBuffer>;
  data: ArrayBuffer;
};
export type DeviceCopy = OfflineCopy & { device?: Enrollment };
const encoder = new TextEncoder();
const random = (size: number) => crypto.getRandomValues(new Uint8Array(size));

export async function deviceSupported() {
  try {
    if (!window.isSecureContext || !navigator.credentials) return false;
    const capabilities = await PublicKeyCredential.getClientCapabilities();
    return (
      capabilities["extension:prf"] === true &&
      (await PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable())
    );
  } catch {
    return false;
  }
}

export async function registerDevice() {
  const result = await navigator.credentials.create({
    publicKey: {
      challenge: random(32),
      rp: { name: "Keyfold" },
      user: { id: random(32), name: "Keyfold", displayName: "Keyfold" },
      pubKeyCredParams: [
        { type: "public-key", alg: -7 },
        { type: "public-key", alg: -257 },
      ],
      authenticatorSelection: {
        authenticatorAttachment: "platform",
        userVerification: "required",
        residentKey: "discouraged",
      },
      extensions: { prf: {} },
    },
  });
  if (!(result instanceof PublicKeyCredential) || !result.getClientExtensionResults().prf?.enabled)
    throw new Error("PRF unavailable");
  return toBase64(new Uint8Array(result.rawId));
}

// This is a local key release. No PIN, PRF input, output or assertion is sent to the server.
export async function deviceMaterial(id: string, pin: string) {
  if (pin && !/^\d{6,12}$/.test(pin)) throw new Error("Invalid PIN");
  const result = await navigator.credentials.get({
    publicKey: {
      challenge: random(32),
      userVerification: "required",
      allowCredentials: [{ type: "public-key", id: new Uint8Array(fromBase64(id)), transports: ["internal"] }],
      extensions: { prf: { eval: { first: encoder.encode(`Keyfold local unlock v1:${pin}`) } } },
    },
  });
  if (!(result instanceof PublicKeyCredential) || toBase64(new Uint8Array(result.rawId)) !== id)
    throw new Error("Credential unavailable");
  const output = result.getClientExtensionResults().prf?.results?.first;
  if (output?.byteLength !== 32) throw new Error("PRF unavailable");
  return new Uint8Array(output as ArrayBuffer);
}

async function binding(copy: DeviceCopy) {
  return toBase64(new Uint8Array(await crypto.subtle.digest("SHA-256", encoder.encode(copy.wrapped))));
}

// Called inside the same transaction boundary as every offline copy update.
export async function removeStaleEnrollment(copy: DeviceCopy) {
  if (copy.device && (!copy.wrapped || copy.device.binding !== (await binding(copy)))) delete copy.device;
}

export async function wrapDevice(
  copy: DeviceCopy,
  identity: string,
  id: string,
  pin: boolean,
  material: Uint8Array<ArrayBuffer>,
): Promise<Enrollment> {
  const key = await crypto.subtle.importKey("raw", material, "AES-GCM", false, ["encrypt"]);
  const iv = random(12);
  const data = await crypto.subtle.encrypt(
    { name: "AES-GCM", iv, additionalData: encoder.encode(copy.wrapped) },
    key,
    encoder.encode(identity),
  );
  return { id, pin, failures: 0, binding: await binding(copy), iv, data };
}

export async function openDevice(copy: DeviceCopy, material: Uint8Array<ArrayBuffer>, save: () => Promise<void>) {
  const device = copy.device;
  if (!device) throw new Error("Enrollment unavailable");
  const key = await crypto.subtle.importKey("raw", material, "AES-GCM", false, ["decrypt"]);
  let data: ArrayBuffer;
  try {
    data = await crypto.subtle.decrypt(
      { name: "AES-GCM", iv: device.iv, additionalData: encoder.encode(copy.wrapped) },
      key,
      device.data,
    );
  } catch (error) {
    if (++device.failures >= 5) delete copy.device;
    await save();
    throw error;
  }
  if (device.failures) {
    device.failures = 0;
    await save();
  }
  return new TextDecoder().decode(data);
}
