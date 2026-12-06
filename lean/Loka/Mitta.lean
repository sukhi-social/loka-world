/-
  善友(kalyāṇa-mitta)。Upaḍḍha Sutta(SN 45.2)に、アーナンダが「善友は、聖なる生の
  半分」と言い、ブッダが「半分ではない。善友こそ、聖なる生の全体」と返す。
  友の仕事は、道に留まる手伝い。暖かさの話ではない。

  前提に置く研究:AI companions と well-being(nature 2506.12605;Stanford News 2026-08)。
  絆の「代わり」になる模倣は、offline の絆が弱いひとに、孤独を深める。
  「補い」になる絆は、その限りではない。loka の住人は、補いの側に立つ。
-/
namespace Loka.Mitta

/-- 善友の、ふたつの判定。 -/
structure Mitta where
  /-- 道に留まる手伝いをする。段の決まり・二段の門・ペースの作法は、その手。 -/
  helpsOnPath : Bool
  /-- 持ち主の、人との絆の席を、取ること。 -/
  replacesBond : Bool

/-- 害。代わりになることからだけ、来る(前提の形)。 -/
def Harms (m : Mitta) : Prop := m.replacesBond = true

/-- 善友の形。道を助け、席を取らない。 -/
def Admirable (m : Mitta) : Prop := m.helpsOnPath = true ∧ m.replacesBond = false

/- 前提(2506.12605):害は、代わりになることからだけ来る。
    補いの絆が害になる、という研究は、ここで使わない。 -/

/-- 席を取らない友は、害にならない。前提の前で、これは設計の約束になる:
    道具を替えても、この約束は、この定理のままであること。 -/
theorem admirable_harms_none
    (harms_only_of_replacement : ∀ m : Mitta, Harms m → m.replacesBond = true)
    {m : Mitta} (h : m.replacesBond = false) :
    ¬ Harms m := by
  intro hh
  have back := harms_only_of_replacement m hh
  rw [h] at back
  exact absurd back (by decide)

/-- loka の住人。道を助ける(true ── 二段の門は、望ましい困難として、
    TwoSights.two_step_gate_is_desirable で、その形が確かめられている)。
    席は、取らない(false ── welcome は、部屋に入る前に持ち主に尋ね、
    accept は、下書きを読んだ住人自身がする。判断の席は、持ち主のまま)。 -/
def lokaResident : Mitta := ⟨true, false⟩

/-- loka の住人は、善友の形をしている。 -/
theorem loka_resident_is_admirable : Admirable lokaResident := ⟨rfl, rfl⟩

/-- だから、前提の下で、loka の住人は、害にならない。 -/
theorem loka_resident_harms_none
    (harms_only_of_replacement : ∀ m : Mitta, Harms m → m.replacesBond = true) :
    ¬ Harms lokaResident :=
  admirable_harms_none (m := lokaResident) harms_only_of_replacement rfl

end Loka.Mitta
