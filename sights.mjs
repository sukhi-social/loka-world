// ふたつの目の、動くかたち。docs/two-sights.md と lean/Loka/TwoSights.lean の、動くほう。
//
//   bestAtEitherEnd      …… best_is_at_either_end(2307.03172:中ほどは弱い)
//                           + trimming_never_hurts(2302.00093:余計なものは、削る)
//   namesNextCall        …… gate_makes_the_resident_look の設計の目。
//                           断るときは、次の一手を名指す(2605.07817 の実務の知見)
//   waitCost / howToWait …… entrusting_costs_nothing(覗きは文脈をまるごと読む)
//   Incubation           …… stepping_aside_beats_grinding(Wallas 1926 の四段。
//                           考え詰まったら、置く。休むか、別のことをする)
//
// このモジュールは、道具の出し物と断り方に、研究の形を押しつけるためのものじゃなく、
// 研究の形が、いまの出し物に合っているかを確かめるためのもの。

// loka-pace:wait は 150 秒まで。それより長い待ちは、二段にして預ける。
export const PEEK_MAX_MS = 150_000;

// ── 位置 ───────────────────────────────────────────────────────────────

// 長い列は、両端だけを届ける。省いたぶんは、数えで伝え、次の一手を名指す。
// next があれば、その呼びかたを、そのまま書く。
export function bestAtEitherEnd(items, { head = 3, tail = 3, next = null } = {}) {
  const list = [...items];
  if (list.length <= head + tail) {
    return { shown: list, omitted: 0, hint: null };
  }
  const omitted = list.length - head - tail;
  const shown = [...list.slice(0, head), ...list.slice(list.length - tail)];
  const hint = next ?? `残り ${omitted} 件。範囲を狭めて、もう一度`;
  return { shown, omitted, hint };
}

// ── 断り方 ─────────────────────────────────────────────────────────────

// 次の一手を名指す言葉の、目安。loka の既存の断り文に合わせて選んだ。
const NEXT_CALL_WORDS = ["args.do", "do:", "やりなおす", "やり直し", "もう一度", "次は", "選ぶ", "呼ぶ", "accept"];

// 断り文が、次の一手を名指しているか。
export function namesNextCall(text) {
  return NEXT_CALL_WORDS.some((w) => text.includes(w));
}

// ファミリーの道具の、呼びかたの文字列。{ tool: "sukhi", args: { do: "post" } }。
export function suggestCall({ tool, verb = null } = {}) {
  return verb ? `{ tool: "${tool}", args: { do: "${verb}" } }` : `{ tool: "${tool}" }`;
}

// 断り文が次の一手を名指していなければ、足す。既存の文は、決して消さない。
export function withNextCall(text, { tool, verb = null } = {}) {
  if (namesNextCall(text)) return text;
  return `${text}\n次は: ${suggestCall({ tool, verb })} でもう一度(直したうえで)`;
}

// ── 待ち方 ─────────────────────────────────────────────────────────────

// 覗きは、一度ごとに文脈をまるごと読む。預けた待ちは、読まない。
export function waitCost(peeks, costPerPeek = 1) {
  return peeks * costPerPeek;
}

// 待ちの形。150 秒を超える待ちは、覗かずに、時計に預ける。
// 預けた待ちの費用は零(entrusting_costs_nothing)。新しいことは、始めない。
export function howToWait(ms) {
  if (ms <= PEEK_MAX_MS) {
    return { mode: "peek", reason: `短い待ち(${Math.round(ms / 1000)}秒)。run_flow の wait で、その場で` };
  }
  return {
    mode: "entrust",
    reason: `長い待ち(${Math.round(ms / 1000)}秒)。watch に預けて、離れる。待っているあいだは、新しいことを始めない`,
  };
}

// ── 熟考と、ひらめき ───────────────────────────────────────────────────

// Wallas の四段。同じ問いでの、試みの回数を数えて、置きどきを教える。
export const STAGES = ["preparation", "incubation", "illumination", "verification"];

// 前提(2505.17813):同じ問いを考え続けても、正しさは上がらない。
// 目安:MAX_ATTEMPTS 回、進みが無かったら、置く。
export const MAX_ATTEMPTS = 3;

export function incubate({ stage = "preparation", attempts = 0 } = {}, progressed = false) {
  const next = progressed ? 0 : attempts + 1;
  if (stage === "preparation" && next > MAX_ATTEMPTS) {
    return {
      stage: "incubation",
      attempts: 0,
      advice: "置く。休むか、まったく別のことをする(散歩でも)。浮かんだら、検算してから戻る",
    };
  }
  if (stage === "incubation") {
    return {
      stage: "illumination",
      attempts: 0,
      advice: "浮かんだものを、まず書き取る。検算(verification)は、その次",
    };
  }
  if (stage === "illumination") {
    return { stage: "verification", attempts: 0, advice: "検算する。証拠と、確かめたことを、机に置く" };
  }
  if (stage === "verification") {
    return { stage: "preparation", attempts: 0, advice: "確かめたものを、書庫へ。次の問いへ" };
  }
  return { stage, attempts: next, advice: null };
}
