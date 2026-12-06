// 門の針(hash)の、数立て。Node の hashOf(outgoing.mjs)が作るものを、そのまま記録して、
// Go の移植と比べる。byte で同じでなければ、門は渡せない。
//   node port/hash-vectors.mjs   … docs/port/hash-vectors.json を作り直す
import { writeFileSync } from "node:fs";
import { hashOf } from "../node/outgoing.mjs";

const samples = [
  { tool: "sukhi_post", args: { text: "こんにちは、世界。" } },
  { tool: "mac_exec", args: { cmd: "ls -la /tmp" } },
  { tool: "sukhi_reply", args: { text: "reply", in_reply_to_id: "123" } },
  { tool: "team_share", args: { item_path: "achievements/note.md", note: null } },
  { tool: "sukhi_post", args: { text: "skip", visibility: undefined } },
  { tool: "sukhi_post", args: { text: "nested", meta: { tags: ["a", "b"], n: 1, ok: true, deep: { x: [1, 2.5, -0] } } } },
  { tool: "sukhi_post", args: { text: "chars", symbols: "<>&\"'\\/\n\t日本語🎉" } },
  { tool: "sukhi_post", args: { text: "empty", list: [], obj: {} } },
  { tool: "sukhi_post", args: { text: "floats", a: 1, b: 1.5, c: 0.1, d: 1234567890123, e: 1e21 } },
  { tool: "sukhi_post", args: { text: "b", a: "顺序", z: "zzz", A: "upper" } },
  { tool: "sukhi_post", args: { text: "number-key", "2": "two", "10": "ten", b: 1 } },
];

const vectors = samples.map(({ tool, args }) => ({
  tool,
  args,
  canonicalNote: "canonical({ tool, args }) の sha256(hex)",
  hash: hashOf(tool, args),
}));

writeFileSync(new URL("../docs/port/hash-vectors.json", import.meta.url), JSON.stringify(vectors, null, 2) + "\n");
console.log(`vectors: ${vectors.length}`);
for (const v of vectors) console.log(`  ${v.hash.slice(0, 12)}…  ${v.tool}`);
