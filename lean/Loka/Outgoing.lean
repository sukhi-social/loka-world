/-
  外に出す前の二段(outgoing.mjs の handle、rhombus/levels.rhm の Pending と yes.rhm)。
    1. accept が無ければ、検査して、下書き(pending)を預かるだけ。実行しない。
    2. accept: { id, hash } があれば、預かりを一回だけ取り出し、
       期限内で、道具と hash が下書きと同じときだけ、実行する。

  hash(sha256)と検査(決まった検査・Jev)は、外から渡す関数にする。
  下の定理は、どちらの中身にも依らない ── hash がどんな関数でも、検査が何を答えても成り立つ。
-/
import Loka.Rules

namespace Loka.Outgoing

/-- PENDING_MINUTES -/
def pendingMinutes : Nat := 15

/-- 預かった下書き(時刻はミリ秒)。 -/
structure Draft where
  id        : String
  op        : Op
  hash      : String
  expiresAt : Nat
  deriving DecidableEq, Repr

/-- 預かり場所(state の pending/)。 -/
structure Store where
  drafts : List Draft

/-- 一手の結果。 -/
inductive Outcome where
  | held    (reason : String)       -- 検査にひっかかった。預からない
  | pending (id hash : String)      -- 預かった。まだ出していない
  | refused (why : String)          -- accept が通らなかった
  | ran                             -- 実行した
  deriving DecidableEq, Repr

namespace Store

/-- 預かりを見る(claim の、読むほう)。 -/
def take (s : Store) (id : String) : Option Draft :=
  s.drafts.find? (·.id == id)

/-- 預かりを取り除く(claim の、rename で取るほう)。 -/
def drop (s : Store) (id : String) : Store :=
  ⟨s.drafts.filter (·.id != id)⟩

/-- sweep。期限の切れたものを捨てる。 -/
def sweep (s : Store) (now : Nat) : Store :=
  ⟨s.drafts.filter (now < ·.expiresAt)⟩

theorem take_drop (s : Store) (id : String) : (s.drop id).take id = none := by
  unfold take drop
  rw [List.find?_eq_none]
  intro x hx
  rw [List.mem_filter] at hx
  simpa using hx.2

end Store

variable {α : Type} (hashOf : Op → α → String)

/-- accept のある一手。取り出しは、通っても通らなくても一回きり(この下書きは使えなくなる)。 -/
def accept (s : Store) (now : Nat) (o : Op) (args : α) (id h : String) : Outcome × Store :=
  (match s.take id with
   | none => .refused "その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす"
   | some p =>
     if p.expiresAt ≤ now then
       .refused "その下書きは期限が切れた。下書きからやりなおす"
     else if p.op = o ∧ p.hash = h ∧ p.hash = hashOf o args then
       .ran
     else
       .refused "道具や引数が、下書きと違う。本文を直したら、検査からやりなおす(この下書きは使えなくなった)",
   s.drop id)

/-- accept の無い一手。検査(review)が理由を返せば held、返さなければ fresh の id で預かる。 -/
def draft (review : Op → α → Option String) (s : Store) (now : Nat) (fresh : String)
    (o : Op) (args : α) : Outcome × Store :=
  let s := s.sweep now
  match review o args with
  | some why => (.held why, s)
  | none =>
    (.pending fresh (hashOf o args),
     ⟨⟨fresh, o, hashOf o args, now + pendingMinutes * 60000⟩ :: s.drafts⟩)

/-- handle。 -/
def handle (review : Op → α → Option String) (s : Store) (now : Nat) (fresh : String)
    (o : Op) (args : α) : Option (String × String) → Outcome × Store
  | none         => draft hashOf review s now fresh o args
  | some (id, h) => accept hashOf s now o args id h

/-- 流れの中の一手。二段の道具だけが handle を通り、ほかは、そのまま走る。 -/
def call (review : Op → α → Option String) (s : Store) (now : Nat) (fresh : String)
    (o : Op) (args : α) (acc : Option (String × String)) : Outcome × Store :=
  if o.needsReview then handle hashOf review s now fresh o args acc else (.ran, s)

/-! ## 定理 -/

/-- 下書きは、実行しない。 -/
theorem draft_never_runs (review : Op → α → Option String) (s : Store) (now : Nat)
    (fresh : String) (o : Op) (args : α) :
    (draft hashOf review s now fresh o args).1 ≠ .ran := by
  unfold draft
  cases review o args <;> simp

/-- 実行されたなら:その id の下書きが預かりにあって、期限内で、
    道具も hash も下書きと同じ(hash は、いま渡された引数から計算しなおしたものとも同じ)。 -/
theorem ran_only_if {s : Store} {now : Nat} {o : Op} {args : α} {id h : String}
    (hr : (accept hashOf s now o args id h).1 = .ran) :
    ∃ p, s.take id = some p ∧ now < p.expiresAt ∧
      p.op = o ∧ p.hash = h ∧ p.hash = hashOf o args := by
  unfold accept at hr
  cases ht : s.take id with
  | none =>
    rw [ht] at hr
    simp at hr
  | some p =>
    rw [ht] at hr
    dsimp only at hr
    refine ⟨p, rfl, ?_⟩
    by_cases he : p.expiresAt ≤ now
    · rw [if_pos he] at hr; cases hr
    · rw [if_neg he] at hr
      by_cases hm : p.op = o ∧ p.hash = h ∧ p.hash = hashOf o args
      · exact ⟨Nat.lt_of_not_le he, hm⟩
      · rw [if_neg hm] at hr; cases hr

/-- 一回の accept で、一回だけ。同じ id の二度目は、何を渡しても走らない。 -/
theorem accept_once (s : Store) (now now' : Nat) (o o' : Op) (args args' : α) (id h h' : String) :
    (accept hashOf (accept hashOf s now o args id h).2 now' o' args' id h').1 ≠ .ran := by
  intro hr
  obtain ⟨p, hp, _⟩ := ran_only_if hashOf hr
  have : (accept hashOf s now o args id h).2 = s.drop id := rfl
  rw [this, Store.take_drop] at hp
  cases hp

/-- 二段の道具は、accept なしでは走らない。 -/
theorem twoStep_needs_accept (review : Op → α → Option String) (s : Store) (now : Nat)
    (fresh : String) (o : Op) (args : α) (hn : o.needsReview = true) :
    (call hashOf review s now fresh o args none).1 ≠ .ran := by
  unfold call
  rw [if_pos hn]
  exact draft_never_runs hashOf review s now fresh o args

/-- 二段の道具が走ったなら、前に預けた下書きがあり、いまの道具と引数が、その下書きと同じ。 -/
theorem twoStep_ran (review : Op → α → Option String) {s : Store} {now : Nat}
    {fresh : String} {o : Op} {args : α} {acc : Option (String × String)}
    (hn : o.needsReview = true) (hr : (call hashOf review s now fresh o args acc).1 = .ran) :
    ∃ id h p, acc = some (id, h) ∧ s.take id = some p ∧ now < p.expiresAt ∧
      p.op = o ∧ p.hash = h ∧ p.hash = hashOf o args := by
  unfold call at hr
  rw [if_pos hn] at hr
  match acc, hr with
  | none, hr => exact absurd hr (draft_never_runs hashOf review s now fresh o args)
  | some (id, h), hr =>
    have hr' : (accept hashOf s now o args id h).1 = .ran := hr
    obtain ⟨p, hp⟩ := ran_only_if hashOf hr'
    exact ⟨id, h, p, rfl, hp⟩

/-- wait に置ける道具は、下書きを作らない(Rules の wait_no_drafts と、ここをつなぐ)。 -/
theorem wait_never_drafts (review : Op → α → Option String) (s : Store) (now : Nat)
    (fresh : String) (o : Op) (args : α) (acc : Option (String × String))
    (hw : Allowed .wait o) :
    call hashOf review s now fresh o args acc = (.ran, s) := by
  simp [call, wait_no_drafts hw]

end Loka.Outgoing
