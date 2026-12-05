/-
  道具の段(tools.mjs の LEVEL_LABEL、rhombus/rules.rhm の名前)。
  段は数ではなく、「何をするか」の名前で持つ。数は、表示のためだけ。
    read(L1 読む) write(L2 書く) breathe(L3 呼吸) run(L4 走らせる)
    publish(L5 出す) world(L6 外を読む) mac(L7 Mac を触る)
-/
namespace Loka

inductive Level where
  | read | write | breathe | run | publish | world | mac
  deriving DecidableEq, Repr, Inhabited

namespace Level

def num : Level → Nat
  | read => 1 | write => 2 | breathe => 3 | run => 4
  | publish => 5 | world => 6 | mac => 7

/-- LEVEL_LABEL -/
def label : Level → String
  | read    => "L1 読む"
  | write   => "L2 書く"
  | breathe => "L3 呼吸"
  | run     => "L4 走らせる"
  | publish => "L5 出す"
  | world   => "L6 外を読む"
  | mac     => "L7 Mac を触る"

/-- needsReview。二段(下書き → accept)で守る段。外に出す L5 と、Mac を触る L7。 -/
def twoStep : Level → Bool
  | publish | mac => true
  | _             => false

/-- isReadOnlyByDesign。はじめから読むだけの段(L1・L6)。 -/
def readOnly : Level → Bool
  | read | world => true
  | _            => false

theorem readOnly_iff (l : Level) : l.readOnly = true ↔ l = read ∨ l = world := by
  cases l <;> decide

/-- 読むだけの段は、二段にならない。 -/
theorem twoStep_of_readOnly (l : Level) : l.readOnly = true → l.twoStep = false := by
  cases l <;> decide

end Level
end Loka
