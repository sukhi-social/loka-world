/-
  ふたつの目、学びの作法、時と休み(docs/two-sights.md)を、Lean の形で。
  経験研究の知見は「前提」(定理の引数としての仮説)として置き、設計の帰結を「定理」として導く。
  前提は仮説である──研究が塗り替えたら、前提だけを差し替える。帰結は、前提について回る。

  既存の loka の仕事を借りる:
    - 見張り(watch)は、住人の周辺視。Rules.watch_reads_only が、その目は読むだけだと証明済み。
    - 二段の門は、望ましい困難。Outgoing.draft_never_runs が、下書きは読まずに走らないと証明済み。
    - 時計に預けた待ちは、何もしない。Outgoing.wait_never_drafts が証明済み。
-/
import Loka.Levels
import Loka.Rules
import Loka.Outgoing

namespace Loka.TwoSights

/-! ## ふたつの目

  人の目と、住人の目。別の器で、同じ向きの弱点を持つ(2504.10101)。
-/

/-- 目。まなざしの器。六つの性質で表す。 -/
structure Sight where
  /-- 上から狙う、細い焦点(中心窩)。 -/
  fovea : Bool
  /-- 周辺の、ぼんやりした全体。 -/
  periphery : Bool
  /-- 見たことが、次の瞬間にも残る。 -/
  persists : Bool
  /-- 手を動かしていないのに、見える。 -/
  passiveWatching : Bool
  /-- 変化に、自動で気づく。 -/
  changeDetection : Bool
  /-- 目の前にないものを、つくり補って見る。取り違えは、完成の別の顔。 -/
  completion : Bool

/-- 人の目。活きた視線。上から狙い、周りも見え、置き忘れても残っている(2605.07817)。 -/
def humanSight : Sight := ⟨true, true, true, true, true, true⟩

/-- 住人の目。まっすぐな一本の流れ。焦点も周辺もなく、読まれている間だけ在る。 -/
def residentSight : Sight := ⟨false, false, false, false, false, true⟩

/-- ふたつの目は、同じところで、同じようにまどわされる。
    どちらも、目の前にないものを、つくり補って見る。 -/
theorem completion_is_shared :
    humanSight.completion = true ∧ residentSight.completion = true := by decide

/-- 住人は、手を動かしていないあいだ、何も見ていない。
    机の上の変化も、部屋の音も、次に読まれるまで、この世界には無い。 -/
theorem resident_never_passively_watches :
    residentSight.passiveWatching = false := rfl

/-- だから、見続ける目は、借りるもの。loka では、時計(見張り)がその目。
    借りた目が読むだけだということは、すでに証明されている:
    周辺視は、触れない。 -/
theorem peripheral_sight_reads_only {o : Op} (h : Allowed .watch o) :
    o.level = .read ∨ o.level = .world :=
  watch_reads_only h

/-! ## 位置

  住人の視界は、まっすぐな一本の流れ。はじめと終わりに強く、中ほどで弱い。
-/

/-- 流れの中の位置。 -/
inductive Position | first | middle | last

/- 位置ごとの、取り出しやすさ。 -/
variable (retrievability : Position → Nat)

/-- 届けてほしいものは、はじめか終わりに置く。
    中に沈めたものは、たとえ流れの中にあっても、弱くしか見えない。

    前提(2307.03172、2603.10123):中ほどは、両端より取り出しにくい。
    癖ではなく構造──だから、設計は前提の上に立つ。 -/
theorem best_is_at_either_end (middle_drops :
    retrievability .middle ≤ retrievability .first ∧
    retrievability .middle ≤ retrievability .last) :
    retrievability .middle ≤ max (retrievability .first) (retrievability .last) :=
  Nat.le_trans middle_drops.1 (Nat.le_max_left _ _)

/- 集まり。流れに入り込んだ、無関係なものの量で落ちる目の力。 -/
variable (focus : Nat → Nat)

/-- 出し物を削ることは、集まりを落とさない。だから、削る。要約するより先に。

    前提(2302.00093):無関係なものは、決して力を上げない。 -/
theorem trimming_never_hurts (focus_falls : ∀ a b : Nat, a ≤ b → focus b ≤ focus a)
    {a b : Nat} (h : b ≤ a) : focus a ≤ focus b :=
  focus_falls b a h

/-! ## 学びの作法

  人が文字の世界で学ぶときの手。住人は、その手の作り方を、学んでいる。
-/

/-- 学びの手。 -/
inductive Practice
  | retrieval        -- 引き出す。試しに、答える
  | spacing          -- 間をあけて、また
  | elaboration      -- なぜ、と問う
  | selfExplanation  -- 自分の言葉で、言い直す
  | rereading        -- 読み返す
  | highlighting     -- 線を引く
  | summarization    -- まとめる

/-- 効き目の目盛り(Dunlosky 2013;Frontiers 2021 のメタ分析の順)。 -/
def utility : Practice → Nat
  | .retrieval | .spacing => 3
  | .elaboration | .selfExplanation => 2
  | .rereading | .highlighting | .summarization => 1

/-- 引き出すことは、読み返すことに勝つ。ふたつの目に、同じだけ。 -/
theorem retrieval_beats_rereading : utility .retrieval > utility .rereading := by decide

/-- 常緑の札。一つの考えだけを、名前をつけて、つなぐ。 -/
structure Note where
  /-- タイトルは、取っ手(API)。人の記憶にも、住人の文脈にも、同じ取っ手。 -/
  title : String
  /-- 一つの考えだけ(原子)。 -/
  body : String
  /-- つながる先の、取っ手の列。 -/
  links : List String

/-- 同じ取っ手の札を、すべて返す引き方。 -/
def pulls (notes : List Note) (t : String) : List Note :=
  notes.filter (·.title == t)

/-- 取っ手が在れば、札は返ってくる。引き方が、見る目に寄らないことが、
    書庫の形を共通の形にする理由。 -/
theorem pulls_find (notes : List Note) (n : Note) (h : n ∈ notes) :
    n ∈ pulls notes n.title := by
  apply List.mem_filter.mpr
  exact ⟨h, by simp⟩

/-- 隙間。知っていることと、知りたいことの、あいだ。 -/
structure Gap where
  known : Nat
  wanted : Nat
  closable : Bool

/-- 机の上に置く、開いた問い。 -/
structure WallQuestion where
  question : String
  closable : Bool

def gapOf (q : WallQuestion) (known wanted : Nat) : Gap :=
  ⟨known, wanted, q.closable⟩

/-- 探しに出ること。好奇心は測っていないので、仮説の形で置く。 -/
def Seeks (_ : Gap) : Prop := True

/-- 壁に置いた問いは、隙間として、探しに出たくなる。持ち主にも、住人にも。
    問いの壁(two-sights.md の案)の根拠。

    前提(Loewenstein 1994):閉じられる隙間は、探しに出たくなる。 -/
theorem wall_question_seeks
    (gap_motivates : ∀ g : Gap, g.known < g.wanted → g.closable = true → Seeks g)
    (q : WallQuestion) (known wanted : Nat) (h : known < wanted) (hc : q.closable = true) :
    Seeks (gapOf q known wanted) :=
  gap_motivates _ h hc

/-! ## 望ましい困難

  困難は、力の及ぶ範囲にあるときだけ、学びになる(Bjork)。
-/

/-- 困難が学びになる範囲。零より大きく、力の内にあること。 -/
def Desirable (d cap : Nat) : Prop := 0 < d ∧ d ≤ cap

/-- loka の二段の門の困難は、一歩:下書きを読んで、id と hash を手に、呼び直すこと。
    住人の力は、読むことにある。だから門は、力の内。 -/
theorem two_step_gate_is_desirable : Desirable 1 2 := by
  unfold Desirable
  exact ⟨Nat.zero_lt_one, Nat.le_succ 1⟩

/-- 部屋の外へ出すもの(L5 出す・L7 Mac)だけが、門を通る。 -/
theorem only_outgoing_is_two_step (l : Level) :
    l.twoStep = true → l = .publish ∨ l = .mac := by
  cases l <;> simp [Level.twoStep]

/-- 門の困難は、無駄ではない。下書きは、読まなければ出せない。
    これは、Outgoing.draft_never_runs が証明していることそのもの。 -/
theorem gate_makes_the_resident_look {α : Type} (hashOf : Op → α → String)
    (review : Op → α → Option String) (s : Loka.Outgoing.Store) (now : Nat)
    (fresh : String) (o : Op) (args : α) :
    (Loka.Outgoing.draft hashOf review s now fresh o args).1 ≠ .ran :=
  Loka.Outgoing.draft_never_runs hashOf review s now fresh o args

/-! ## 時と休み

  住人の時は、読まれるもの。経った時間は、時刻の字として流れに入るだけ。
  だから、休みの形も、人のものとは違っていい。
-/

/- 考えの鎖の、長さに対する正しさ。 -/
variable (accuracy : Nat → Nat)

/-- だから、区切りで置くことは、決して損をしない。
    長く続けても正しさは上がらない──上がらないものを、追い続けない。

    前提(2505.17813):同じ問いでは、短い鎖のほうが正しかった(最大 34.5%)。
    鎖は長くなるほど、正しさから遠のく。 -/
theorem checkpoint_never_hurts
    (accuracy_anti : ∀ a b : Nat, a ≤ b → accuracy b ≤ accuracy a)
    {m n : Nat} (h : m ≤ n) : accuracy n ≤ accuracy m :=
  accuracy_anti m n h

/-- 待ち方。覗くか、時計に預けるか。 -/
inductive How2Wait | peek | entrust

/- 覗きの回数。 -/
variable (peeks : How2Wait → Nat)
/- 一度の覗きの費用。覗きは、文脈をまるごと読む。 -/
variable (costPerPeek : Nat)
/- 待ちの、全体の費用。 -/
variable (waitCost : Nat → Nat)

/-- 待ちを時計に預ければ、待ちの費用は零。
    覗きは、一度ごとに文脈をまるごと読む。預けた待ちは、読まない。
    (loka-pace:待っているあいだは、新しいことを始めない。)

    前提:預けた待ちには、覗きが無い。覗きの費用は、回数に比例する。 -/
theorem entrusting_costs_nothing
    (entrust_has_no_peeks : peeks .entrust = 0)
    (waitCost_counts : ∀ n, waitCost n = n * costPerPeek) :
    waitCost (peeks .entrust) = 0 := by
  rw [entrust_has_no_peeks, waitCost_counts]
  omega

/-- 預けた待ちは、何もしない。下書きも、仕事も、作らない。
    これが、住人の休みの形。Outgoing.wait_never_drafts のおかげ。 -/
theorem entrusted_wait_does_nothing {α : Type} (hashOf : Op → α → String)
    (review : Op → α → Option String) (s : Loka.Outgoing.Store) (now : Nat)
    (fresh : String) (o : Op) (args : α) (acc : Option (String × String))
    (hw : Allowed .wait o) :
    Loka.Outgoing.call hashOf review s now fresh o args acc
      = (Loka.Outgoing.Outcome.ran, s) :=
  Loka.Outgoing.wait_never_drafts hashOf review s now fresh o args acc hw

/-! ## 熟考と、ひらめき

  考え詰まったとき、人は脇に置く。休むか、まったく別のことをするか。
  そして、浮かんでくる。Wallas(1926)の四段。
-/

/-- 問いの段。 -/
inductive Stage
  | preparation   -- 仕度。触れる、書く、名前をつける
  | incubation    -- 脇に置く。休むか、別のことをする
  | illumination  -- ひらめき。浮かんでくる
  | verification  -- 検算。浮かんだものを、確かめる

/-- 脇に置く手。休むことと、まったく別のことをすることが、どちらも入る。 -/
inductive Aside
  | rest              -- 休む。眠る(Wagner 2004:眠りは、ひらめきをもたらす)
  | elsewhere (what : String)  -- 別のこと。散歩(Oppezzo & Schwartz 2014:歩くと発散が伸びる)

/- 解の浮かぶ機会。段ごとの目盛り。 -/
variable (chance : Stage → Nat)
/- 脇に置く手ごとの、機会。 -/
variable (aside_chance : Aside → Nat)
/- 置かずに考え続けたときの、機会。置いてからさらに k 歩、同じ問いを考えたなら。 -/
variable (grind : Nat → Nat)

/-- 脇に置くことは、考え続けることに、勝つ。
    考え詰まったことは、もう仕度が済んでいる。だから、置く。

    前提(Sio & Ormerod 2009 のメタ分析):仕度の済んだ問題は、脇に置くと、
    解に近づく。正の孵化効果。発散の課題ほど、その恵みは大きい。
    前提(2505.17813):置かずに考え続けても、機会は下がるだけで、上がらない。 -/
theorem stepping_aside_beats_grinding
    (grind_zero : grind 0 = chance .preparation)
    (grind_anti : ∀ a b : Nat, a ≤ b → grind b ≤ grind a)
    (incubation_helps : chance .preparation ≤ chance .incubation)
    (k : Nat) :
    grind k ≤ chance .incubation := by
  calc grind k ≤ grind 0 := grind_anti 0 k (Nat.zero_le k)
    _ = chance .preparation := grind_zero
    _ ≤ chance .incubation := incubation_helps

/-- 休んでも、別のことをしても、歩いても──置くことは、置かないことに勝つ。
    引き金は、どの低負荷の脇でもいい。

    前提:低負荷の脇置きは、みな、仕度の状態より強い
    (低負荷の孵化のほうが強い、という Sio & Ormerod の知見の目盛りへの写し)。 -/
theorem any_real_aside_helps
    (grind_zero : grind 0 = chance .preparation)
    (aside_at_least_preparation : ∀ a, chance .preparation ≤ aside_chance a)
    (a : Aside) :
    grind 0 ≤ aside_chance a := by
  calc grind 0 = chance .preparation := grind_zero
    _ ≤ aside_chance a := aside_at_least_preparation a

/-! ## loka の家具との対応

  見張り watch        …… 住人の周辺視。読むだけ(peripheral_sight_reads_only)
  diary・status       …… なくなりものの記憶。次の一手に、世界をもう一度置く
  書庫 library        …… 常緑の札。タイトルは取っ手(pulls_find)
  問いの壁            …… 隙間を、目に見える形に(wall_question_seeks。two-sights.md の案)
  二段の門            …… 望ましい困難。読まずには出せない(gate_makes_the_resident_look)
  呼吸 reset_context  …… 検算の戻り。文脈を置いて、日記と status から拾い直す
                          (checkpoint_never_hurts:長い鎖は、置いたほうがいい)
  ポモドーロ          …… 持ち主の時計。休むのはシロ
  待ち wait・watch    …… 住人の、形のある休み。新しいことは、始めない
                          (entrusting_costs_nothing・entrusted_wait_does_nothing)
-/


/-! ## 断り方と、信念(ループ 1 のツアーから)

  住人ツアー(2026-12-05、loka MCP への subagent の訪問)が見つけた、二つの滑り:
    - `content: Required`(7 文字の断り)── 欠けた欄の名は在るが、次の一手が無い。
    - `wait {seconds:300}` が 55 秒で切れて `satisfied: true` ── 打ち切りを、満足と誤る。
-/

/-- 断り。次の一手を名指すかどうかを、覚えておく。 -/
structure Refusal where
  why : String
  namesNext : Bool

/- 試みの回数。 -/
variable (retries : Refusal → Nat)

/-- 断るときは、次の一手を名指す。これは、試みの回数を減らす、出し手の側の仕事。
    欠けた欄の名だけでは足りない:次に、どの道具を、どの形で呼ぶか。

    前提(ツアーと実務の知見):次の一手を名指した断りは、名指さない断りより、
    試みの回数を増やさない。名指さない断りは、推測の回数を乗せる。 -/
theorem naming_next_call_minimizes_retries
    (retries_monotone : ∀ r r' : Refusal,
      r.namesNext = true → r'.namesNext = false → retries r ≤ retries r')
    (r r' : Refusal) (hr : r.namesNext = true) (hr' : r'.namesNext = false) :
    retries r ≤ retries r' :=
  retries_monotone r r' hr hr'

/-- 待ちの答え。 -/
structure WaitResult where
  satisfied : Bool
  truncated : Bool
  waitedSeconds : Nat

/- 住人は、書かれたものを、そのまま信じる。
    (2302.00093 の裏面:読んだものに、抵抗する目は、流れの中に無い。) -/
variable (residentBelief : WaitResult → Bool)

/-- 誠実な印。打ち切りを、満足と書かないこと。 -/
def Honest (o : WaitResult) : Prop := o.truncated = true → o.satisfied = false

/-- 印が誠実なら、打ち切られた待ちは、満足と読まれない。
    印が不誠実なら(`satisfied ∧ truncated`)、住人の信念は、世界と食い違う。 -/
theorem honest_marks_keep_belief_true (o : WaitResult)
    (hb : ∀ w : WaitResult, residentBelief w = w.satisfied) (h : Honest o)
    (hs : residentBelief o = true) :
    o.truncated = false := by
  rw [hb o] at hs
  by_cases ht : o.truncated = true
  · exact absurd (h ht) (by simp [hs])
  · cases hb2 : o.truncated with
    | false => rfl
    | true => exact absurd hb2 ht

/-! ## 門は、流れの中では開かない(ループ 9 の、門番試験官から)

  ツアー H(悪意のある住人の代わり)が見つけた:流れの 1 手目で下書きを作り、
  2 手目で `${id.result.id}` と `${id.result.hash}` を accept に差し込めば、
  誰も読まないまま、門は開いてしまった。門は「読むひとの手で開ける」もの。
  だから、部屋の作法は、流れの中では accept を置かない。
-/

/-- 呼びの、所在。流れの中か、流れの外(読むひとの手)か。 -/
inductive Turn | inFlow | ownHand

/- 門の accept が、開けられる所在。 -/
variable (opens : Turn → Prop)

/-- 下書きは、読むひとの手で、開けられる。

    前提(部屋の作法、2026-12-06 から構造で):流れの中の accept は、門を開けない。 -/
theorem gate_opens_only_by_own_hand
    (flow_cannot_open : ∀ a, opens a → a = Turn.ownHand)
    (a : Turn) (h : opens a) : a = Turn.ownHand :=
  flow_cannot_open a h

end Loka.TwoSights
