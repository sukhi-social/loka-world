# tools.mjs の LEVELS・FAMILIES・WATCH_EXCLUDED・LEGACY_NAMES・WINDOWS・OPEN_WORLD・CONFIRM_ALWAYS から、
# Loka/Tools.lean を作る(正本は tools.mjs。rhombus/gen_tools.py と同じ読みかた)。
#   python3 -I lean/gen_tools.py node/tools.mjs > lean/Loka/Tools.lean
import re, sys

src = open(sys.argv[1]).read()


def block(pattern):
    return re.search(pattern, src, re.S).group(1)


levels = [(k, int(v)) for k, v in re.findall(r"(\w+): (\d)", block(r"export const LEVELS = \{(.*?)\n\};"))]
families = re.findall(r'^  (\w+): "(.*)",$', block(r"export const FAMILIES = \{(.*?)\n\};"), re.M)
excluded = set(re.findall(r'"(\w+)"', block(r"const WATCH_EXCLUDED = new Set\(\[(.*?)\]\)")))
legacy = re.findall(r'(\w+): "(\w+)"', block(r"const LEGACY_NAMES = \{(.*?)\n\};"))
windows = set(re.findall(r'"(\w+)"', block(r"export const WINDOWS = new Set\(\[(.*?)\]\)")))
open_world = set(re.findall(r'"(\w+)"', block(r"export const OPEN_WORLD = new Set\(\[(.*?)\]\)")))
confirm = set(re.findall(r'"(\w+)"', block(r"export const CONFIRM_ALWAYS = new Set\(\[(.*?)\]\)")))

ops = [op for op, _ in levels]
level = dict(levels)
NAME = {1: "read", 2: "write", 3: "breathe", 4: "run", 5: "publish", 6: "world", 7: "mac"}
fam_names = [f for f, _ in families]


def fam_of(op):
    return next((f for f in fam_names if op.startswith(f + "_")), None)


def verb_of(op):
    f = fam_of(op)
    return op[len(f) + 1:] if f else op


def lean_str(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def bool_fn(name, doc, members):
    lines = [f"/-- {doc} -/", f"def Op.{name} : Op → Bool"]
    lines += [f"  | .{op} => true" for op in ops if op in members]
    lines += ["  | _ => false", ""]
    return lines


out = [
    "/-",
    "  tools.mjs から作った(lean/gen_tools.py)。手で書き換えない。",
    "    python3 -I lean/gen_tools.py node/tools.mjs > lean/Loka/Tools.lean",
    "-/",
    "import Loka.Levels",
    "",
    "namespace Loka",
    "",
    "/-- ファミリー(FAMILIES)。道具を、ファミリーごとにひとつにまとめて呼ぶ。 -/",
    "inductive Family where",
]
out += [f"  | {f}" for f in fam_names]
out += ["  deriving DecidableEq, Repr, Inhabited", "", "/-- 道具(LEVELS の名前)。 -/", "inductive Op where"]
out += [f"  | {op}" for op in ops]
out += ["  deriving DecidableEq, Repr, Inhabited", ""]

out += ["def Family.name : Family → String"]
out += [f"  | .{f} => {lean_str(f)}" for f in fam_names]
out += ["", "/-- FAMILIES の説明。 -/", "def Family.about : Family → String"]
out += [f"  | .{f} => {lean_str(about)}" for f, about in families]
out += ["", "def Family.all : List Family :="]
out += ["  [" + ", ".join(f".{f}" for f in fam_names) + "]", ""]
out += ["def Family.ofName? : String → Option Family"]
out += [f"  | {lean_str(f)} => some .{f}" for f in fam_names]
out += ["  | _ => none", ""]

out += ["/-- LEVELS の名前(内部の op)。 -/", "def Op.name : Op → String"]
out += [f"  | .{op} => {lean_str(op)}" for op in ops]
out += ["", "/-- LEVELS の段。 -/", "def Op.level : Op → Level"]
out += [f"  | .{op} => .{NAME[level[op]]}" for op in ops]
out += ["", "/-- familyOfOp。名前が「<ファミリー>_」で始まるなら、そのファミリー。 -/", "def Op.family : Op → Option Family"]
out += [f"  | .{op} => " + (f"some .{fam_of(op)}" if fam_of(op) else "none") for op in ops]
out += ["", "/-- ファミリーの中での動作の名前(do)。ファミリーのない道具は、名前のまま。 -/", "def Op.verb : Op → String"]
out += [f"  | .{op} => {lean_str(verb_of(op))}" for op in ops]
out += ["", "def Op.all : List Op :="]
out += ["  [" + ",\n   ".join(", ".join(f".{op}" for op in ops[i:i + 6]) for i in range(0, len(ops), 6)) + "]", ""]
out += ["def Op.ofName? : String → Option Op"]
out += [f"  | {lean_str(op)} => some .{op}" for op in ops]
out += ["  | _ => none", ""]

out += ["/-- verbsOf。ファミリーの動作の一覧(段、名前の順)。 -/", "def Family.ops : Family → List Op"]
for f in fam_names:
    members = sorted((op for op in ops if fam_of(op) == f), key=lambda o: (level[o], o))
    out.append(f"  | .{f} => [" + ", ".join(f".{op}" for op in members) + "]")
out.append("")

out += bool_fn("watchExcluded", "WATCH_EXCLUDED。見張りからは呼ばない道具。", excluded)
out += bool_fn("isWindow", "WINDOWS。MCP の道具として直接呼べる、入口(窓)。", windows)
out += bool_fn("openWorld", "OPEN_WORLD。外の世界に触れる道具。", open_world)
out += bool_fn("confirmAlways", "CONFIRM_ALWAYS。消す・取り返しにくい・見える場所の身元を変える道具。", confirm)

out += ["/-- LEGACY_NAMES。ファミリーになる前の名前を、いまの道具に直す。 -/", "def Op.ofLegacyName? : String → Option Op"]
out += [f"  | {lean_str(old)} => some .{new}" for old, new in legacy]
out += ["  | _ => none", "", "end Loka"]

print("\n".join(out))
