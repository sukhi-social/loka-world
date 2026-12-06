# tools.mjs の LEVELS・FAMILIES・WATCH_EXCLUDED から、tools.rhm を作る(正本は tools.mjs)。
#   python3 -I rhombus/gen_tools.py node/tools.mjs > rhombus/tools.rhm
import re, sys
src = open(sys.argv[1]).read()
levels = dict((k, int(v)) for k, v in re.findall(r"(\w+): (\d)", re.search(r"export const LEVELS = \{(.*?)\n\};", src, re.S).group(1)))
families = re.findall(r"^  (\w+): \"", re.search(r"export const FAMILIES = \{(.*?)\n\};", src, re.S).group(1), re.M)
excluded = set(re.findall(r"\"(\w+)\"", re.search(r"const WATCH_EXCLUDED = new Set\(\[(.*?)\]\)", src, re.S).group(1)))
# 窓(run_flow・welcome)は、流れからは呼ばないので、置かない。
WINDOWS = {"run_flow", "welcome"}
for w in WINDOWS:
    levels.pop(w, None)
NAME = {1: "read", 2: "write", 3: "breathe", 4: "run", 5: "publish", 6: "world", 7: "mac"}

def macro(name, op, indent, family=None):
    lv = NAME[levels[op]]
    fam = f'"{family}"' if family else "#false"
    verb = f'"{op[len(family) + 1:]}"' if family else "#false"
    watchable = "#false" if op in excluded or op.startswith("watch_") else "#true"
    p = " " * indent
    return (f"{p}expr.macro '{name}($arg, ...)':\n"
            f"{p}  ~op_stx: self\n"
            f"{p}  tool_check(\"{op}\", \"{lv}\", {watchable}, self)\n"
            f"{p}  'host_call({fam}, {verb}, \"{op}\", \"{lv}\", $arg, ...)'\n")

fam_of = lambda op: next((f for f in families if op.startswith(f + "_")), None)
loose = sorted(op for op in levels if not fam_of(op))
out = ["#lang rhombus/and_meta",
       "// tools.mjs から作った(gen_tools.py)。手で書き換えない。",
       "// 呼びかた: family.verb(~name: 値) / ファミリーのない道具は name(~name: 値)",
       "import: \"levels.rhm\" open",
       "export:",
       "  " + " ".join(families),
       "  " + " ".join(loose), ""]
for f in families:
    ops = sorted((op for op in levels if fam_of(op) == f), key=lambda o: (levels[o], o))
    out.append(f"namespace {f}:")
    out.append("  export: " + " ".join(op[len(f) + 1:] for op in ops))
    for op in ops:
        out.append(f"  // {op}")
        out.append(macro(op[len(f) + 1:], op, 2, f).rstrip("\n"))
    out.append("")
for op in loose:
    out.append(macro(op, op, 0).rstrip("\n"))
print("\n".join(out))
