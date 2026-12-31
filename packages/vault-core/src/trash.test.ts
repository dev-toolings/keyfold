import { expect, test } from "bun:test";
import { generateX25519Identity, identityToRecipient } from "age-encryption";
import { encryptItem, toBase64 } from "./crypto";
import { TrashClient } from "./trash";

test("trash checks names and sends the reviewed inventory and deletion version", async () => {
  const identity = await generateX25519Identity();
  const recipient = await identityToRecipient(identity);
  const id = "a".repeat(32);
  const version = "b".repeat(32);
  const ciphertext = toBase64(
    await encryptItem(
      {
        v: 2,
        name: "sample",
        kind: "login",
        value: "test",
        note: "",
        updated_at: "2026-01-01T00:00:00Z",
        attachments: [{ id: "f".repeat(32), name: "file", size: 1, sha256: "0".repeat(64) }],
      },
      recipient,
    ),
  );
  const deleted = { id, etag: "1".repeat(64), version, expires: "2027-01-01T00:00:00Z", ciphertext };
  let conflict = true;
  const writes: unknown[] = [];
  const trash = new TrashClient(
    async <T>(method: string, path: string, headers?: Record<string, string>) => {
      if (method === "GET") return (path === "/api/v1/trash" || conflict ? [deleted] : []) as T;
      writes.push({ method, path, headers });
      return undefined as T;
    },
    () => identity,
  );
  const [row] = await trash.list();
  expect(row.name).toBe("sample");
  expect(await trash.attachmentIds()).toEqual(["f".repeat(32)]);
  await expect(trash.restore(row)).rejects.toThrow();
  expect(writes).toHaveLength(0);
  conflict = false;
  await trash.restore(row);
  await trash.purge(row);
  expect(writes).toEqual([
    {
      method: "POST",
      path: `/api/v1/trash/${id}/restore`,
      headers: {
        "If-Match": version,
        "X-Keyfold-Inventory": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      },
    },
    { method: "DELETE", path: `/api/v1/trash/${id}`, headers: { "If-Match": version, "X-Keyfold-Confirm": "purge" } },
  ]);
});
