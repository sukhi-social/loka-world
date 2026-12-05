/-
  段の決まり(tools.mjs の resolveTool・flowRefusal・waitRefusal・watchRefusal、rhombus/rules.rhm)。
  文脈:
    run   … ふつうの一回(run_flow の手順)。L5 と L7 は下書きになる(Outgoing.lean)
    wait  … 同じものを何度も呼ぶ。下書きを繰り返さないよう、L5 と L7 は置けない
    watch … loka の時計が、間をおいて何度も呼ぶ。読むだけ(L1 と L6)

  Rhombus では、置けないものをコンパイルのときに止めた。
  Lean では、そのうえで「止めかたが正しい」ことを、定理として持つ。
-/
import Loka.Tools

namespace Loka

/-! ## 呼ぶ名前から、道具へ(resolveTool) -/

/-- resolveTool の戻り。 -/
inductive Resolved where
  | ok (op : Op)
  | error (why : String)
  deriving DecidableEq, Repr

def Family.verbsText (f : Family) : String :=
  " / ".intercalate (f.ops.map Op.verb)

/-- toolOf。ファミリーに入る道具は (ファミリー, do)、入らない道具は (名前, なし)。 -/
def Op.toolOf (o : Op) : String × Option String :=
  match o.family with
  | some f => (f.name, some o.verb)
  | none   => (o.name, none)

/-- resolveTool。do は ${} で埋めず、そのまま書く(動かす前に、段で断れるように)。 -/
def resolveTool (tool : String) (verb : Option String) : Resolved :=
  match Family.ofName? tool with
  | some f =>
    match verb with
    | none =>
      .error s!"{tool} は args.do で動作を選ぶ({f.verbsText})。do は $\{} で埋めず、そのまま書く"
    | some v =>
      if (v.splitOn "${").length > 1 then
        .error s!"{tool} は args.do で動作を選ぶ({f.verbsText})。do は $\{} で埋めず、そのまま書く"
      else
        match f.ops.find? (·.verb == v) with
        | some o => .ok o
        | none   => .error s!"{tool} に do: \"{v}\" は無い。あるのは: {f.verbsText}"
  | none =>
    match Op.ofName? tool with
    | none   => .error s!"知らない道具: {tool}"
    | some o =>
      match o.family with
      | some f => .error s!"{tool} という名前では呼べない。tool: \"{f.name}\", args: \{ do: \"{o.verb}\", … } で呼ぶ"
      | none   => .ok o

/-- modernize。ファミリーになる前の名前を、いまの呼びかたに直す(時計が回すときだけ使う)。 -/
def modernize (tool : String) (verb : Option String) : String × Option String :=
  match Family.ofName? tool with
  | some _ => (tool, verb)
  | none =>
    match Op.ofLegacyName? tool with
    | some o => o.toolOf
    | none   => (tool, verb)

/-! ## 三つの文脈と、それぞれの断りかた -/

inductive Ctx where
  | run | wait | watch
  deriving DecidableEq, Repr

/-- flowRefusalOp。入れ子にしない(run_flow)・挨拶は窓で受ける(welcome)。 -/
def flowRefusal (o : Op) : Option String :=
  if o = .run_flow ∨ o = .welcome then some s!"{o.name} は、流れからは呼ばない" else none

/-- waitRefusalOp。二段の道具(L5・L7)は、wait で繰り返し呼ばない。 -/
def waitRefusal (o : Op) : Option String :=
  match flowRefusal o, o.level.twoStep with
  | some why, _ => some why
  | none, true  =>
    some s!"{o.name} は {o.level.label} の道具。二段(下書き → accept)の道具は、wait で繰り返し呼ばない"
  | none, false => none

/-- 見張りから呼んでよい形か(WATCH_EXCLUDED でなく、watch_ でもない)。 -/
def Op.watchable (o : Op) : Bool :=
  !(o.watchExcluded || o.family == some .watch)

/-- watchRefusalOp。見張りが読めるのは L1(部屋の中)と L6(外を読む)だけ。 -/
def watchRefusal (o : Op) : Option String :=
  match o.watchable, o.level.readOnly with
  | false, _    => some s!"{o.name} は、見張りからは呼ばない"
  | true, false =>
    some s!"{o.name} は {o.level.label} の道具。見張りが読めるのは L1(部屋の中)と L6(外を読む)だけ"
  | true, true  => none

/-- 置けるなら none、置けないなら理由(rules.rhm の refusal)。 -/
def refusal (c : Ctx) (o : Op) : Option String :=
  match c with
  | .run   => flowRefusal o
  | .wait  => waitRefusal o
  | .watch => watchRefusal o

/-- 呼ぶ名前(tool と do)から、理由まで(viaOp)。 -/
def refusalOf (c : Ctx) (tool : String) (verb : Option String) : Option String :=
  match resolveTool tool verb with
  | .error why => some why
  | .ok o      => refusal c o

/-- watchMinSeconds。外のサーバーを叩く道具(L6)は、さらにゆっくり。 -/
def watchMinSeconds (o : Op) : Nat :=
  if o.level = .world then 300 else 60

/-- CHOOSABLE_TOOLS。本人が「読み取り専用と申告する」を選べる道具。書き込みの段だけ。 -/
def Op.choosable (o : Op) : Bool :=
  decide (2 ≤ o.level.num ∧ o.level.num ≤ 5) && !o.confirmAlways

def Op.needsReview (o : Op) : Bool := o.level.twoStep

/-! ## 定理:文脈は、入れ子になっている

  watch で置けるもの ⊆ wait で置けるもの ⊆ run で置けるもの
-/

def Allowed (c : Ctx) (o : Op) : Prop := refusal c o = none

theorem run_allowed_iff {o : Op} :
    Allowed .run o ↔ o ≠ .run_flow ∧ o ≠ .welcome := by
  show flowRefusal o = none ↔ _
  unfold flowRefusal
  by_cases h : o = .run_flow ∨ o = .welcome
  · rw [if_pos h]
    constructor
    · intro e; cases e
    · intro ⟨h1, h2⟩; rcases h with h | h
      · exact absurd h h1
      · exact absurd h h2
  · rw [if_neg h]
    exact ⟨fun _ => ⟨fun e => h (.inl e), fun e => h (.inr e)⟩, fun _ => rfl⟩

theorem wait_allowed_iff {o : Op} :
    Allowed .wait o ↔ Allowed .run o ∧ o.level.twoStep = false := by
  show waitRefusal o = none ↔ flowRefusal o = none ∧ _
  unfold waitRefusal
  cases flowRefusal o <;> cases o.level.twoStep <;> simp

theorem watch_allowed_iff {o : Op} :
    Allowed .watch o ↔ o.watchable = true ∧ o.level.readOnly = true := by
  show watchRefusal o = none ↔ _
  unfold watchRefusal
  cases o.watchable <;> cases o.level.readOnly <;> simp

/-- wait に置けるものは、run にも置ける。 -/
theorem wait_sub_run {o : Op} (h : Allowed .wait o) : Allowed .run o :=
  (wait_allowed_iff.mp h).1

/-- watch に置けるものは、wait にも置ける。
    (道具の表に依るのは一か所だけ:run_flow と welcome が WATCH_EXCLUDED に入っていること。) -/
theorem watch_sub_wait {o : Op} (h : Allowed .watch o) : Allowed .wait o := by
  obtain ⟨hw, hr⟩ := watch_allowed_iff.mp h
  refine wait_allowed_iff.mpr ⟨run_allowed_iff.mpr ⟨?_, ?_⟩, Level.twoStep_of_readOnly _ hr⟩
  · rintro rfl; exact absurd hw (by decide)
  · rintro rfl; exact absurd hw (by decide)

theorem watch_sub_run {o : Op} (h : Allowed .watch o) : Allowed .run o :=
  wait_sub_run (watch_sub_wait h)

/-! ## 定理:それぞれの文脈が、守っていること -/

/-- 見張りは、読むだけ(L1 か L6)。何かを書く道具を、勝手に繰り返さない。 -/
theorem watch_reads_only {o : Op} (h : Allowed .watch o) : o.level = .read ∨ o.level = .world :=
  (Level.readOnly_iff _).mp (watch_allowed_iff.mp h).2

/-- 見張りは、見張りを増やさない。 -/
theorem watch_no_watch {o : Op} (h : Allowed .watch o) : o.family ≠ some .watch := by
  intro hf
  have hw := (watch_allowed_iff.mp h).1
  simp [Op.watchable, hf] at hw

/-- wait は、下書きを繰り返し作らない。 -/
theorem wait_no_drafts {o : Op} (h : Allowed .wait o) : o.needsReview = false :=
  (wait_allowed_iff.mp h).2

/-- 申告で確認を省ける道具は、書き込みの段にあって、L7(Mac)ではない。 -/
theorem choosable_not_mac {o : Op} (h : o.choosable = true) : o.level ≠ .mac := by
  intro hm
  simp [Op.choosable, hm, Level.num] at h

/-! ## 定理:道具の表そのもの(表を書き換えたら、ここが確かめなおす) -/

/-- Mac を触るのは、mac_exec だけ。 -/
theorem only_mac_exec (o : Op) : o.level = .mac → o = .mac_exec := by
  cases o <;> decide

/-- 外の世界に触れる道具は、外に出す(L5)か、外を読む(L6)か。 -/
theorem openWorld_level (o : Op) : o.openWorld = true → o.level = .publish ∨ o.level = .world := by
  cases o <;> decide

/-- 窓(直接呼べる入口)は、三つとも読むか書くだけ。 -/
theorem window_level (o : Op) : o.isWindow = true → o.level = .read ∨ o.level = .write := by
  cases o <;> decide

theorem all_complete (o : Op) : o ∈ Op.all := by
  cases o <;> decide

/-- 呼ぶ名前を作って解けば、もとの道具に戻る(全部の道具で)。
    文字列の比べ合いが多いので、ここだけはコンパイラに数えてもらう。 -/
theorem resolve_toolOf_all :
    Op.all.all (fun o => resolveTool o.toolOf.1 o.toolOf.2 == .ok o) = true := by
  native_decide

theorem resolve_toolOf (o : Op) : resolveTool o.toolOf.1 o.toolOf.2 = .ok o := by
  have := List.all_eq_true.mp resolve_toolOf_all o (all_complete o)
  simpa using this

end Loka
