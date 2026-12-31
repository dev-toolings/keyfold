import { expect, test } from "bun:test";
import { applyImport, parseBitwardenJSON, parseChromeCSV } from "./chrome";

test("Go CSV aliases, quoted lines, BOM, duplicate names and fallback labels", () => {
  const rows = parseChromeCSV(
    '\uFEFFtitle,url,user,password,note,fav\r\n"Site, A",a,me,"a""b","a\r\nb",yes\r\n\r\n,b,me,x\n,,me,y\n,b,me,z',
  );
  expect(rows[0].item).toMatchObject({ name: "Site, A", username: "me", value: 'a"b', note: "a\nb", favorite: true });
  expect(rows.map((r) => [r.position, r.item?.name, r.status])).toEqual([
    [1, "Site, A", "ready"],
    [2, "b", "ready"],
    [3, "import-3", "ready"],
    [4, undefined, "duplicate"],
  ]);
});
test("invalid files never include the row in an error", () => {
  for (const data of ["", "username,password\nx,y", 'url\n"broken', 'name\na"b'])
    expect(() => parseChromeCSV(data)).toThrow("Invalid CSV");
  expect(() => parseBitwardenJSON('{"encrypted":true,"items":[]}')).toThrow("Invalid JSON");
});
test("individual JSON accounts for partial, skipped, malformed, duplicate and safe records", () => {
  const rows = parseBitwardenJSON(
    JSON.stringify({
      folders: [{ id: "f", name: "Group" }],
      items: [
        {
          name: "A",
          type: 1,
          folderId: "f",
          login: { username: "test", uris: [{ uri: "https://example.test" }] },
          fields: [{ name: "key", value: "test", type: 1 }],
          attachments: [{}],
        },
        { name: "N", type: 2, notes: "text" },
        { name: "C", type: 99 },
        null,
        { name: "N", type: 2 },
      ],
    }),
  );
  expect(rows.map((r) => r.status)).toEqual(["partial", "ready", "unsupported", "invalid", "duplicate"]);
  expect(rows[0].item).toMatchObject({ folder: "Group", fields: [{ name: "key", value: "test", hidden: true }] });
  expect(rows[1].item).toMatchObject({ kind: "note", value: "text" });
});
test("import never overwrites an existing name, stops after unknown result and reconciles on rerun", async () => {
  const rows = parseChromeCSV("name,password\na,a\nb,b\nc,c\nd,d");
  const names = ["a"];
  const run = () =>
    applyImport(rows, new Set([1, 2, 3]), {
      async existing() {
        return names;
      },
      async create(item) {
        names.push(item.name);
        if (item.name === "b") throw Error();
        return "created";
      },
    });
  expect((await run()).map((x) => x.status)).toEqual(["duplicate", "failed", "pending", "skipped"]);
  expect((await run()).map((x) => x.status)).toEqual(["duplicate", "duplicate", "imported", "skipped"]);
  expect(names).toEqual(["a", "b", "c"]);
});

test("protected cards and explicit URI policies stay restricted", () => {
  const rows = parseBitwardenJSON(
    JSON.stringify({
      items: [
        { name: "Card", type: 3, card: { number: "1000", code: "000" }, reprompt: 1 },
        { name: "Login", type: 1, login: { uris: [{ uri: "https://site.test", match: 5 }] } },
      ],
    }),
  );
  expect(rows[0].item).toMatchObject({
    kind: "card",
    reprompt: true,
    fields: [
      { name: "number", hidden: true },
      { name: "code", hidden: true },
    ],
  });
  expect(rows[1]).toMatchObject({
    status: "ready",
    item: { urls: ["https://site.test"], fields: [{ name: "keyfold:uri-match:0", value: "5" }] },
  });
});
