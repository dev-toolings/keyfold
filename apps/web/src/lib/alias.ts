import { z } from "zod";

export type AliasProvider = "simplelogin" | "addy";
type Send = (url: string, request: RequestInit) => Promise<Response>;
export async function createAlias(
  provider: AliasProvider,
  token: string,
  domain: string,
  online: boolean,
  send: Send = fetch,
) {
  if (!online) throw new Error("offline");
  const addy = provider === "addy";
  if (!token.trim() || (addy && !z.hostname().safeParse(domain).success)) throw new Error("invalid");
  let response: Response;
  try {
    response = await send(
      addy ? "https://app.addy.io/api/v1/aliases" : "https://app.simplelogin.io/api/alias/random/new",
      {
        method: "POST",
        cache: "no-store",
        credentials: "omit",
        referrerPolicy: "no-referrer",
        redirect: "error",
        signal: AbortSignal.timeout(15000),
        headers: {
          "Content-Type": "application/json",
          Accept: "application/json",
          ...(addy
            ? { Authorization: `Bearer ${token.trim()}`, "X-Requested-With": "XMLHttpRequest" }
            : { Authentication: token.trim() }),
        },
        body: JSON.stringify(addy ? { domain, format: "uuid" } : {}),
      },
    );
  } catch {
    throw new Error("unknown");
  }
  if ([401, 403].includes(response.status)) throw new Error("denied");
  if (response.status === 429) throw new Error("quota");
  if (!response.ok) throw new Error("unknown");
  const data = await response.json().catch(() => null);
  const email = z.email().safeParse(addy ? data?.data?.email : data?.email);
  if (!email.success) throw new Error("unknown");
  return email.data;
}
