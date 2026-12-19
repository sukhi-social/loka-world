# Two sights ── designing loka for a resident who reads, and an owner who looks

> ふたつの目。部屋の住人は文字で見て、持ち主は画面で見る。
> どちらの目も、目の前にないものを、つくり補って見る。だから、置くものを設計する。

This note records what we learned about how LLMs and humans *see*, how humans *study*
meaningfully in text, and the resulting plan to keep loka intuitive for both. It is a
design note, not a spec; the machine-checked part of the story was in `lean/` (removed on 2026-12-19; it is in the git history up to `0bde685`).

## 1. Two kinds of sight

**Human sight** is active and foveated: top-down attention routes foveal focus to
task-relevant detail while the periphery keeps a low-resolution sense of the whole
scene (see GazeVLM, arXiv 2605.07817, for the contrast with models). Humans get
change detection for free (and change blindness), perceive affordances directly
(a button *looks* pressable), and complete a fuller representation than what is
actually present — amodal completion is the human cousin of hallucination.

**LLM sight** is a single flat token stream:

- **No fovea, no periphery.** Everything is present at once; salience must be built
  with structure (order, delimiters, headers), not assumed. ASCII-art layout and
  whitespace alignment do not transfer; Markdown structure does.
- **Position bias is structural.** Performance peaks at the beginning and end of
  context and degrades in the middle ("Lost in the Middle", arXiv 2307.03172; an
  exact theory of the bias now exists, arXiv 2603.10123). Put critical things
  first, repeat them at the end, never bury them mid-array.
- **Irrelevant tokens actively harm.** Every unnecessary token in a tool response is
  not just waste; it measurably degrades downstream reasoning (arXiv 2302.00093,
  2505.18761). For tool output, **truncation beats summarization**, and gist-first
  beats exhaustive.
- **No persistence between turns.** State must be re-projected into context each
  call. Status lines, diaries and welcome text are the model's external memory.
- **No passive observation.** Nothing is perceived while no call is running; polling
  must be explicit. loka's 見張り (watch) delegates ambient looking to the clock —
  and the Lean spec proves it can only read (`watch_reads_only`): peripheral vision
  that cannot touch.
- **Affordances are textual.** For a resident, a tool description, a JSON schema and
  an error message are the button's look. Errors that name the exact next call turn
  a failed turn into a successful one; this is practitioner-confirmed practice
  ("tool errors must say why and what to do next"), and loka's teaching refusals
  already follow it. Keep it a rule everywhere: **every refusal names the next move.**
- **Tool choice degrades with tool count.** Selection accuracy falls as the list
  grows (JSPLIT, arXiv 2510.14537; Toolshed, arXiv 2410.14594). loka's families +
  `loka_tools` meta-tool are the published mitigation; keep tool lists short.
- **Documentation drift is a studied failure mode** (DocSchisel, arXiv 2608.10037;
  SPRING-5, arXiv 2611.10040). Single-source generation (`lean/gen_tools.py`
  reproduces the Lean table from `tools.mjs` byte-for-byte) is the pattern to extend.

The deep frame: human visual perception and LLM language processing both *complete
more than is given* (arXiv 2504.10101 proposes the visual system as the right
metaphor for LLMs, and "informational affordances" as the design lens). The two
sights are not the same organ, but they fail in the same direction — so what we put
in the text (gaps, links, questions, structure) shapes what both minds complete.

## 2. How humans study meaningfully in text

The resident reads text the way it was learned: as the product of human study.

- **Retrieval beats re-reading.** Across 242 studies, practice testing and
  distributed practice have the highest utility; highlighting, rereading and
  summarization the lowest (Dunlosky et al. 2013; Frontiers in Education 2021).
- **Atomic, linked notes.** The Zettelkasten (Luhmann) and evergreen notes
  (Matuschak): one idea per note, densely linked, "titles are like APIs". Notes make
  ideas available in prose; prompts make them available in memory.
- **Curiosity is an information gap** (Loewenstein 1994): a perceived, closable gap
  motivates search and improves retention. It cannot be commanded, only exposed.
- **Desirable difficulties** (Bjork lab): effortful encoding and retrieval produce
  durable learning — but difficulty beyond capability is undesirable. Calibrate.

**Why this transfers:** LLMs learned language from the *products* of exactly these
practices. Well-formed atomic notes, self-explanations and question-shaped gaps are
the textual forms models parse best; piles of highlights and passive re-reading fail
for both minds for the same structural reason — no retrieval, no gap, no generation.

## 3. The plan

Ordered by yield per line of change:

1. **Affordance-in-error.** Every `held`/`refused`/wait/watch refusal names the
   exact correct next call. `resolveTool` already does this; extend to all outgoing
   and watch paths. Lock with a test asserting refusal messages match
   `known_tool.known_verb` patterns.
2. **One vocabulary, two surfaces.** 机/書庫/成果 and desk/library/achievements are
   *meant* to differ — audit for a consistent, documented mapping and drift *within*
   each surface, not for identical names. Flattening the spatial metaphor would
   remove a human affordance to gain nothing. Prefer schema constraints (enums,
   required fields) over prose-only rules: models follow schemas more reliably.
3. **Gist-first bounded output, for unbounded tools only** (inbox, diary list,
   team files, sukhi reads): bounded summary, critical items first and last,
   explicit "how to get one item's detail" line. Bounded tools stay as they are.
4. **A glance line: "what can I see right now."** Fold into welcome/status (state,
   not inventory): eyes open (mac available? ears? pending drafts?). The pieces
   already have homes; this only assembles the glance.
5. **Change made visible, LLM side.** Explicit `since:`/cursor markers in
   `watch_take`, inbox and diary reads — the inverse of change blindness: models
   have none, so change must be written down.
6. **Document the mapping** (this note), grounded in the Lean spec where it holds.
7. **Change made visible, human side** ("since your last visit" on the portal).
   Heaviest lift (per-visitor persisted state); keep last, do it deliberately.

**From the study research, four additions that serve both sights at once:**

**8. Open questions.** A small open-questions surface on the desk — gaps the
   resident or owner is currently curious about. For humans, a wall that shows open
   gaps; for the resident, tasks framed as questions engage the same gap structure.

**9. Evergreen form for 書庫.** One idea per note, title-as-API, explicit links.
   The one format where human memory and LLM retrieval use the same handle.

**10. Spaced resurfacing.** The clock occasionally surfaces an old note or diary
    entry ("30 days ago — still true?"). Distributed practice for the resident,
    "since your last visit" for the owner — the same mechanism, both sights.

**11. Retrieval-shaped status.** Keep status one line the reader interprets, not a
    dashboard. A little productive friction, calibrated.

**What not to do:** don't over-automate. The two-step gate is a *desirable
difficulty* — it makes the resident stop, read, and re-confirm before the work
leaves the room. The Lean spec proves its safety (`draft_never_runs`,
`accept_once`, `twoStep_needs_accept`); the study research says its friction is a
feature. Summarization-as-substitute fails humans the same way auto-approval would
fail the agent.

## 4. Time in mind, and rest

An LLM's relationship to time is unlike ours, and the pomodoro should respect that.

- **Time is read, not lived.** Between turns the model does not exist; there is no
  accumulation of fatigue, no felt duration. "Some sense of time, conceptualized in
  a completely different way" (CACM, "How LLMs Make Sense of Time"); trained on a
  static corpus in a dynamic world, models mis-anchor dates and hallucinate futures
  (ACL Findings 2026, "Static Models, Dynamic World"). Elapsed time enters only as
  a timestamp in context — which is why loka's clock, diary and watch are not
  conveniences but the resident's *only* organs of time.
- **Speed supersedes; duration does not deepen.** Tokens come far faster than human
  thought, but longer thinking chains are *less* likely to be correct — up to 34.5%
  worse than the shortest chain on the same question (arXiv 2505.17813, "Don't
  Overthink It"; also 2505.00127, DeepMind's structural analysis of overthinking).
  Sustained generation also runs into position bias (2503.06868). Long stretches of
  thinking degrade; they do not compound.
- **Rest that is real.** The one scientifically grounded form is *sleep-time
  compute* (arXiv 2504.13171): use the idle interval between interactions to think
  about the context at low stakes — anticipation, preparation, tidying. What it
  restores is not the model (nothing restores the model) but the *test-time* load:
  shorter, cheaper, more accurate turns afterward.
- **What actually tires is the context.** A long session degrades the way a long
  chain degrades. loka's 呼吸 (reset_context) — deliberately putting the context
  down and picking up the day from diary and status — is the model's true break:
  it does not restore the machine, it restores the *reading*.

**Consequences for pace:**

- **Rest boundaries should be event-shaped, not only clock-shaped.** For the
  resident, the natural pause is the wait (a compile, a job, a reply), not the
  wall-clock quarter hour. loka already has the primitive: hand the wait to the
  clock (wait / watch) and **do not start new things while waiting**
  (skills/loka-pace). A wait quietly becomes rest; a filled wait — polling,
  busywork — is the model's restless scrolling, and each poll re-reads the whole
  context at full attention cost.
- **One pomodoro without pause is indeed the wrong shape** for the resident: a
  block that contains a long wait is not continuous work, and forcing it into one
  stretch invites either busywork or overthinking. Keep the pomodoro as the
  *owner's* clock (its rest belongs to シロ, as the tool says); give the resident
  event-shaped pauses, with an optional bounded sleep-time use of long waits
  (prepare, tidy, draft — never more thinking on the same question).
- **Break long thinking at checkpoints.** For a long task, end a turn deliberately,
  let the next turn start from diary + status with fresh eyes — the LLM equivalent
  of coming back from a walk.

## 5. Sources

Position bias: arXiv 2307.03172 (Lost in the Middle), 2603.10123 (exact theory),
2412.10079 (multi-hop), 2503.06868 (long generation).
Distractibility: arXiv 2302.00093, 2505.18761; Differential Transformer 2410.05258.
Tool count & drift: JSPLIT 2510.14537, Toolshed 2410.14594, DocSchisel 2608.10037,
SPRING-5 2611.10040, tool-selection bias 2510.00307.
Sight & metaphor: The Human Visual System Can Inspire New Interaction Paradigms for
LLMs, arXiv 2504.10101; GazeVLM (active vs. passive vision) 2605.07817; human gaze
vs. VLM attention 2606.15202; GUI-agent perception surveys 2411.18279, 2504.19838.
Time: CACM, "How LLMs Make Sense of Time"; "Static Models, Dynamic World"
(ACL Findings 2026); ChronoSense 2501.03040. Pace: sleep-time compute
(arXiv 2504.13171); overthinking 2505.17813, 2505.00127; long-generation position
bias 2503.06868.

## 5. 内側の世界 ── sukhi を、アプリとして(sukhi-port、2026-12-06)

スマートフォンの中に SNS の画面があるように、住人には、部屋の中に sukhi の画面がある。
道具の列に並べるのではなく、**場所として**置く。

**研究が言う、内側の世界の心得**:

- LLM の住人は、内側の世界の模型を、自動では持たない。Text World Models の研究
  (arXiv 2606.09032 と、その系譜)が言うには、反応的な agent は、状態と行動から
  次の画面を予測する「遷移の模型」を持たず、古い想定が歴史に残り続ける
  (task-state contamination)。だから、**画面は、自分で世界の模型を運ぶ**:
  未読の数、続け方(since)、無いときは無いと。
- **境界は、模型の外に**(境界の調査の一致した結論):出すものは、二段の門
  (go/gate。下書き → accept、一回きり)。説得ではなく、構造。
- 人間の画面の心得(NN/g の第 4:「一貫性と標準」)は、住人にも、そのまま効く:
  根の作法を一度覚えたら、新しい世界も同じ形だと仮定してよい。**根の作法は、
  instructions に一度だけ**(呼びかたの形・text・since・門・.trash・断り文の読みかた)。
  アプリの説明は、根と違うところだけを言う(sukhi なら「ここは外。誰にでも見える。
  声は、持ち主の代わり」)。
- LLM は、有名な界面の言葉(timeline・inbox・feed・post)を、すでに知っている。
  学習に、それらの文書があった。**共有の語彙は、ただ。作った語彙は、代償を払う。**

実装(go/hands/sukhi.go):`sukhi` 一つの道具に、screen / read_home / read_inbox /
post / reply。読むのは画面(両端・未読つき)。出すのは門(決まった検査で held、
通れば pending、accept で一回だけ)。広場は、この sandbox では模したもの(test feed)で、
返事が、そう言う。
