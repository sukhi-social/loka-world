// sights.mjs の確かめ。node --test sights.test.mjs
import test from "node:test";
import assert from "node:assert/strict";

import {
  bestAtEitherEnd, namesNextCall, withNextCall, suggestCall,
  waitCost, howToWait, PEEK_MAX_MS, incubate, MAX_ATTEMPTS,
} from "./sights.mjs";

// ── 位置:両端 ──────────────────────────────────────────────────────────

test("bestAtEitherEnd: 短い列は、そのまま", () => {
  const r = bestAtEitherEnd([1, 2, 3]);
  assert.deepEqual(r, { shown: [1, 2, 3], omitted: 0, hint: null });
});

test("bestAtEitherEnd: 長い列は、両端を残し、省いた数と次の一手を添える", () => {
  const r = bestAtEitherEnd([1, 2, 3, 4, 5, 6, 7, 8], { head: 2, tail: 2 });
  assert.deepEqual(r.shown, [1, 2, 7, 8]);
  assert.equal(r.omitted, 4);
  assert.match(r.hint, /4 件/);
});

test("bestAtEitherEnd: next があれば、その呼びかたを名指す", () => {
  const r = bestAtEitherEnd([1, 2, 3, 4, 5, 6, 7], { next: "watch_take({ since: … }) で続きを" });
  assert.match(r.hint, /watch_take/);
});

// ── 断り方:次の一手 ───────────────────────────────────────────────────

test("loka の既存の断り文は、すでに次の一手を名指している", () => {
  // tools.mjs の resolveTool が返す文の形。
  assert.ok(namesNextCall('sukhi は args.do で動作を選ぶ(post / reply)。do は ${} で埋めず、そのまま書く'));
  assert.ok(namesNextCall('sukhi に do: "zzz" は無い。あるのは: post / reply'));
  assert.ok(namesNextCall("その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす"));
});

test("名指していない断り文に、呼びかたを足す。既存の文は消さない", () => {
  const fixed = withNextCall("だめでした", { tool: "pomodoro", verb: "get" });
  assert.match(fixed, /^だめでした\n/);
  assert.match(fixed, /tool: "pomodoro", args: \{ do: "get" \}/);
  assert.equal(withNextCall("下書きからやりなおす", { tool: "task" }), "下書きからやりなおす");
});

test("suggestCall: ファミリーと、ファミリーでない道具", () => {
  assert.equal(suggestCall({ tool: "sukhi", verb: "post" }), '{ tool: "sukhi", args: { do: "post" } }');
  assert.equal(suggestCall({ tool: "run_flow" }), '{ tool: "run_flow" }');
});

// ── 待ち方 ─────────────────────────────────────────────────────────────

test("waitCost: 覗きの費用は回数に比例する", () => {
  assert.equal(waitCost(0), 0);
  assert.equal(waitCost(5, 2), 10);
});

test("howToWait: 150 秒までの待ちは、その場で。超えたら、預ける", () => {
  assert.equal(howToWait(30_000).mode, "peek");
  assert.equal(howToWait(PEEK_MAX_MS).mode, "peek");
  assert.equal(howToWait(PEEK_MAX_MS + 1).mode, "entrust");
  assert.match(howToWait(8 * 60_000).reason, /預け/);
  assert.match(howToWait(8 * 60_000).reason, /新しいことを始めない/);
});

// ── 熟考 ───────────────────────────────────────────────────────────────

test("incubate: 進みが無ければ、MAX_ATTEMPTS を過ぎて置く", () => {
  let s = { stage: "preparation", attempts: 0 };
  for (let i = 0; i < MAX_ATTEMPTS; i++) s = incubate(s, false);
  assert.equal(s.stage, "preparation");
  s = incubate(s, false);
  assert.equal(s.stage, "incubation");
  assert.match(s.advice, /別のことをする/);
});

test("incubate: 進めば、数え直す。置かずに済む", () => {
  let s = { stage: "preparation", attempts: 2 };
  s = incubate(s, true);
  assert.deepEqual(s, { stage: "preparation", attempts: 0, advice: null });
});

test("incubate: 浮かんだら、書き取ってから検算", () => {
  const s = incubate({ stage: "incubation", attempts: 0 });
  assert.equal(s.stage, "illumination");
  assert.match(s.advice, /書き取る/);
  const v = incubate({ stage: "illumination", attempts: 0 });
  assert.equal(v.stage, "verification");
});
