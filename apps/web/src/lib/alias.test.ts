import { expect, test } from "bun:test";
import { createAlias } from "./alias";

test("provider gets a deliberate minimal request without item data", async () => {
  for (const provider of ["simplelogin", "addy"] as const) {
    const email = "example@example.test";
    const result = await createAlias(provider, "fixture", "anonaddy.me", true, async (url, request) => {
      expect(new URL(url).hostname).toBe(provider === "addy" ? "app.addy.io" : "app.simplelogin.io");
      expect(request.body).toBe(provider === "addy" ? JSON.stringify({ domain: "anonaddy.me", format: "uuid" }) : "{}");
      expect(request.redirect).toBe("error");
      expect(request.credentials).toBe("omit");
      return Response.json(provider === "addy" ? { data: { email } } : { email }, { status: 201 });
    });
    expect(result).toBe(email);
  }
});
test("no offline calls and no automatic retries on ambiguous outcomes", async () => {
  let calls = 0;
  const send = async () => {
    calls++;
    return Response.json({}, { status: 201 });
  };
  await expect(createAlias("simplelogin", "fixture", "", false, send)).rejects.toThrow("offline");
  expect(calls).toBe(0);
  await expect(createAlias("simplelogin", "fixture", "", true, send)).rejects.toThrow("unknown");
  expect(calls).toBe(1);
  for (const status of [401, 403, 429])
    await expect(
      createAlias("simplelogin", "fixture", "", true, async () => new Response(null, { status })),
    ).rejects.toThrow(status === 429 ? "quota" : "denied");
});
