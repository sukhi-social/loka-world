# Go への移行計画 ── Node と Ruby を置く(lambda しない)

> 状态 2026-12-05。ループ 1 の見取り(住人ツアーの発見)を織り込む。
> 方針:動きを契約として凍らせてから、動かす。守り(gate)は、最初に移す。

## 0. 何が今あって、何が残るか

### 置くもの(Node、~6.5k 行・テスト以外)
- `server.mjs`(1895)— HTTP + MCP の口、道具の取り次ぎ、時計(wait・watch・flow)
- `portal.mjs`(879)— 設定の窓口
- `sukhi*.mjs`(~1400)— sukhi(Mastodon)の声と耳、`zulip.mjs`
- `auth.mjs`・`oauth.mjs`、`outgoing.mjs`(二段の門)、`flow.mjs`、`watch.mjs`、`jev.mjs`、`tools.mjs`

### 置くもの(Ruby、~3.2k 行)
- `ruby/room.rb` + `state.rb` — 本当に触る手(机・書庫・成果・共有・日記・tasks・focus)
- `hako/` — 箱(root の下だけのファイルシステムと、その中での console)
- `ruby/mcp_server.rb`

### 残るもの
- `screens/`(Racket)— 人間の窓口。HTTP ごしで、どこにでも付く
- `rhombus/`(Racket/Rhombus)— 道具の評価の試作。runner の先を差し替えるだけでいい
- `shell/`(Rust)— 薄い殻。MCP の受け口とトークンの確認
- `mac/` — 持ち主の Mac 側の agent(別の機械の話)

**道具の素材**: Go 1.26。`os.Root`(1.24+)は、hako の箱のうち
「root の下しか通らない」を、ちょうど一言で持っている。
そして **par-mcp**(sukhi-social/par-mcp)が、正面のドアを既に持っている:
- `gateway/` — 公式 Go SDK の上の、OAuth 2.1 の resource server。RFC 9728 の
  metadata、401 + `WWW-Authenticate` は、いまの server.mjs と同じ作法。
  複数の stdio backend(Rust・Ruby・Racket でも)を一つの道具の列に見せる。
  落ちた backend は、backoff つきで起こし直す。
- host API — backend が、呼びの途中で、ほかの backend の道具を同じ呼び手として呼べる。
  呼び手ごとの root(`data/{sub}`)で道を閉じる。鍵は、共通で持てる。
- Par 側は `Worker.Every`(時計)と `StreamingTool`(進みつき待ち)が、そのまま使える。

Go で書くのは、gateway と「手」の backend。道具の知恵は、Par に置く。

## 1. 段階(Phase 0 〜 4)

### Phase 0 ── 契約を凍らせる
- 既存の `node --test`(~20 ファイル)を、移植の契約として残す。消さない。
- MCP の返事を、黄金の JSON として記録する(tools/list・welcome・代表の呼び・代表の断り)。
  ただし、読む道だけを shadow する。耳(ear)のような、副作用のある取得(cursors を進める)は
  shadow に入れない。二重に鳴るから。
- `lean/` は、門と段の権威のまま。定理の列を、Go 側の検算の目に使う。
- `gen_tools.py` に Go の出力を足す(単一の源。 備考の drift を防ぐ、既に確かめた形)。

### Phase 0.5 ── 針のスパイク(最初の一週間)
- canonical JSON + sha256 を、Go で先に作り、Node が書いた下書きの実物と diff する。
  合わなければ、そこで設計を直す。ここは門の一番硬い約束なので、最初に確かめる。
  移行の瞬間に預かっている下書き(pending)が、両方の実装で読めることを、
  テストの器(cross-implementation test vectors)として残す。

### Phase 1 ── gateway と、最初の backend
- 正面のドアは、par-mcp gateway(公式 Go SDK)。OAuth 2.1、401 + `WWW-Authenticate`、
  stateless HTTP + SSE。いまの server.mjs の口と、返事の形を合わせて置き換える。
- 道具は、stdio backend に分けて住まわせ、gateway の設定に並べる:
  - **Par backend**:status・clock・task・diary・focus・pomodoro など、道具の知恵。
    `gen_tools.py` に Par の出力を足す(単一の源)。
  - **Go backend(gate)**:二段の門だけ。canonical JSON + sha256 は、float を使わない
    Go で持つ(gotcha:Par の JSON の数は float。大きい数は文字列で返す、と par-mcp も
    言っている)。いまの下書きと、byte で同じ hash。**門は Phase 0.5 の直後に置く。**
  - **既存の殻** Rust・Racket(Rhombus runner・screens の口)は、そのまま backend として
    並べる(par-mcp の `examples/runners` が、Ruby と Racket でまさにこれをやっている)。
- run_flow・wait は、Par の `StreamingTool`(progress が、gateway の SSE で流れる)。
  時計は `Worker.Every`。Node で setInterval していたものが、言語の中に在る。

### Phase 2 ── Ruby を置く
- `room.go`:os.Root の箱。道は root の下。symlink は断る。消さない — `.trash/` へ。
  衝突時の `.trash` の名前、8KB の読みの打ち切り、usage の数え —
  これらは読むだけの golden JSON では見えないので、**書く一連の作法を記録して** diff する。
- hako は、二つに割る(advisor の助言):
  - 「閉じたファイル」(ls/cat/write/mv/mkdir/trash)→ Go + os.Root。これは運べる。
  - 「閉じた走らせ」(run:sandbox-exec、unlink 禁止、network 無し、時間と出力の上限)
    → 最初は port しない。既存の hako を呼ぶか、platform の番で守って置く。
    sandbox-exec は macOS だけの話。Linux の等価物(landlock・seccomp・bwrap)は
    別の仕事として、あとで、ゆっくり。
- `run_mruby_shell` の名前と返事の形は、そのまま(道具の名前は、住人の記憶の一部)。

### Phase 3 ── 声と耳
- sukhi(Mastodon)のクライアント、zulip。耳(ear)は、Par の Worker か Go の goroutine。
  token の refresh の形は、変えない。
  耳は副作用のある取得(cursors を進める)なので、shadow には入れない。

### Phase 4 ── 引く
- Node と Ruby を引く。Rhombus の runner.rkt と Rust の殻の、行き先を Go に替える。
- `portal.mjs` の設定の窓口は、Go の HTTP handler へ(docs/loka-design.md の、静かな HTML の作法で)。
  Racket の screens は、HTTP ごしのまま。

## 2. 移行のときに気をつけること(危ない順)

1. **待ちと流れの、途中の状態。** wait の再開、flow の途中、watch の鐘は、
   再起動や切り替えをまたいで残る state だ。黄金の JSON は、返事の形しか確かめない。
   途中の state は、両方の実装が読める形で盤に書くか、切り替えの前に空にする( drain)。
2. **下書きの hash。** Phase 0.5 のスパイクで、最初に潰す。
3. **耳の副作用。** shadow に入れない。cursors は、一つの手だけが進める。
4. **`run_mruby_shell` の作法の細部。** `.trash` の名前、打ち切りの印、usage。書く順で記録して diff。

## 3. ループ 1 の発見を、移行で直す

Go への書き換えは、面を描き直す一度きりの機会。Node で直してから運ぶ仕事は、しない:

- **`content: Required`(7 文字の断り)** → 断りは、次の一手を名指す
  (`loka_tools({name:"diary", do:"write"}) で引数の形を見る` と、欠けている欄の名)。
 `sights.mjs` の `withNextCall` が、その形。
- **`wait {seconds:300}` が 55 秒で切れて `satisfied: true`** → 打ち切りは、打ち切りの印
  (`truncated: true` と、実費の `waited_seconds`)。満たされたと、嘘をつかない。
  (OWASP LLM07:2026 の枠での、誤情報の予防。)
- この二つは、**黄金の diff の中で「意図した違い」として登録する**。でないと、
  移行の検算が、直したものを壊れとして数える。

## 4. 確かめ方

- 黄金の MCP diff(旧と新、読む道)+ 書く一連の記録 diff。
- node --test の契約を、Go の test に写す(名前と、確かめる内容を、一対で)。
- 住人ツアー(subagent)を Go 版でもう一度回す。つまずきの差分が、前より減っていること。
- `lean/` は、変わらず建つこと。定理の列を、Go の検算の目に使う。

## 6. 確かめたこと(2026-12-06、この sandbox で)

par-mcp の gateway を組みて、動かした(Par は要らない。backend は何語でもいい):

- mockas(同梱の試し用の認可サーバー)+ gateway + Ruby・Racket の stdio backend 二つ。
- 鍵なしは 401。client_credentials で JWT を取り、gateway が確かめて通す。
- tools/list は、ふたつの backend の道具を、頭文字(ruby_ / racket_)をつけて一本に見せる。
- tools/call は、正しい backend へ渡る。呼び手(tour-a)は、_meta で backend に届く。

つまり、Phase 1 の骨格は、絵ではなく、動くものとして確かめた。
loka での並びはこうなる:

```text
MCP 客(Bearer)──▶ par-mcp-gateway(OAuth 2.1・SSE)──stdio──▶ Par(道具の知恵)
                                                            ├─ Go(gate・手・os.Root)
                                                            ├─ Rust(殻)
                                                            └─ Racket(Rhombus runner)
```

## 7. ループ 3・4 で確かめたこと(2026-12-06)

**手の slices(go/hands)**を backend として gateway の後ろに置き、住人ツアー D を回した:

- diary の書く・読む・上書き(.trash への移しが、`previous_to_trash` で表から確かめられる)
- task の足す・一覧・終える(存在しない id には、「task_list で番号を見て、もう一度」)
- desk_tree(机がまだ無いときは、「まだ何も無い。今日は、ここから始まる」)
- **since カーソル**(task_list に since を置くと、それから変わったものだけ届く —
  逆変化盲。two-sights.md の項目 5 を、slice の段で確かめた)

わかった、書き留めておくこと:

- **Go SDK は `omitempty` を optional にする。** 教える断りを自分で言いたい道具は、
  必須の欄を `omitempty` にして、handler の中で断る。
- **gateway の backend 設定に env はない。** `-root` のような flag で渡す。
- **os.Root に ReadDir はない。** `root.FS()` + `fs.ReadDir` を使う。
- **gateway は instructions を運ばない。** 部屋の入口の言葉は、Par backend 側の仕事
  (ServerWithInstructions)。slice では、まだ無い。
- ツアー D の一手言い:「たたかれたところの三つが、二つまで丁寧に言葉で返してくれた。
  残る一つ(desk)だけが、まだ言葉を持たずに黙っていた」─ 直した。

- **Par は main を追う。** `par add` は最新 commit を取り、pin が無い。
  loka は par-lang を fork して pin するか、検算を毎回回す。
- **stdout は、答えだけ。** ログは stderr。Node の console 慣れを、持ち込まない。
- **数は float。** id や金額のような大きい数は、文字列で返す。
- **Http.Fetch は 10 秒で手を離す。** 遅い道具は、5 秒ごとの改行か、早い返事が必要。
- **`let` は待たない。** 順序は、`.case` で受け取る。
- この sandbox では Par が組み立てられない(cargo が無い)。gateway(Go)は組める。
  Par が入るまで、backend の試しは Racket・Ruby・Rust で行う。

## 8. ループ 5・6 ── 引っ越しが、ひと部屋ぶん済んだ(2026-12-06)

**port したもの**(go/hands、gateway の後ろ):
- welcome(instructions つき ── gateway は backend の instructions を運ぶので、
  部屋の入口の言葉は Go から届く)+ 段の一覧。まだ来ていないものは「まだ引っ越していない」と、正直に
- status・clock・focus・pomodoro(家族の形 { tool: "focus", args: { do: "start" } })
- diary・tasks・desk(tree・read・write・mv。os.Root の箱、.trash の作法)
- **run_flow**(when の分岐・on_error・${id.result.x} の受け渡し・wait の打ち切りは
  truncated で正直に)+ **watch**(start・list・take・stop。読むだけの道具に限り、
  状態は state/watches.json に、restart をまたいで残る)

**port の中で見つけた、書き留めておくこと**:
- 結果を文脈に置くときは、JSON の丸めを通す。そうしないと ${id.result.x} が、
  構造体の型の壁で、読めない
- gateway・backend の再起動を確かめるときは、pkill の目を、頭から(^)で固定する。
  でないと、pkill が自分を殺して、古い backend が生き続ける
- when は、ref だけを書けば「成り立っているときだけ実行」。比較子の無い when は、
  無言で飛ばされていた(tour E が見つけた、いちばん分かりにくい沈黙)

**ツアー E の、残る指名**(次の引っ越しの荷物):
- 呼吸(reset_context)・裏で走らせる(job)・出す(L5 の門)・外を読む(L6)・clock の log・rhythm
- racket_run の説明の言語(par-mcp の例のファイル。上流への、ささやかな贈り物)

## 9. 道具の数は、いまいくつで、どこまでが良いか(2026-12-06 の測り)

実測(この sandbox):

- 引っ越し先(gateway):**20 道具**、tools/list は 3,034 字(≈758 トークン)。
- 元の部屋(Node):**3 道具**、tools/list は 5,654 字(≈1,413 トークン)—
  run_flow の説明だけで 1,869 字。幕は薄いが、説明が厚い。

研究の目安:

- 選択の正確さは、**十数を越えたあたりから**落ち始める(tianpan.co の整理:
  "inventories scale past a dozen tools"。極端な大所では 13% まで落ちたという報告もある)。
- 5 なら自明、500 なら破綻(arXiv 2605.24660 は、「見せる枚数」自体を評価の対象にしている)。
- JSPLIT(2510.14537):分類で見せる枚数を絞れば、最大 100 倍の token 削減と
  精度の安定。loka の家族+loka_tools は、この方向の実装だった。

判定:**20 は、縁の上**。ただし:

- token では、元の幕より安い(758 < 1,413)。元の部屋は、選ぶ負担を
  探す手間(loka_tools の一手)に替えていた。
- 20 の道具は、名前と役割がよく分かれている(task_add と diary_write を
  間違える姿は、想像しにくい)。研究が言う劣化は、似た道具が並ぶときに強い。
- いちばんの穴は、**schema が緩い**(どの道具も素の object)。schema は
  説明文より従われる(two-sights.md §3-2)。形を固めるのが、次の一手。

次の引っ越し(sukhi の 35 動作)で、このまま並べると 50 を越える。
そのときは、家族ごとにひとつに包む(loka の元の作法)を、gateway の上で
Par backend にやらせる。目標は、**見える道具を 11 ほどに保つこと**:
welcome・run_flow・status・clock・focus・pomodoro・diary・task・desk・watch・web。

## 10. 根の作法だけを頼りに、住めるか(ループ 8 の検証、2026-12-06)

**ツアー F**(目標だけを与え、説明書は instructions と welcome だけの住人):
task を立て、机に書き、日記に一行、広場に門を通って報告し、見張りを預けた。
**根の作法だけで、全部通れた。** 門は、how_to_accept が逐語で手順を教えるので、
「知っていたから通れた」のではなく「通らされる形になっていた」。

**ツアー G**(ふたりの住人):A(私)が机に依頼メモ、B(住人)が受け取って、
門を通って広場に返事。待ち方の選択も、作法どおり(短い待ちは run_flow の wait、
日単位は watch)。「待っているあいだは日記に一行」も、教えられないでできた。

**見つかった、根の穴 → すべて塞いだ**:
- until の形の実例が無かった(ふたりとも、ここだけで挫折した)→ 説明と断り文に
  実例を。ついでに、**見張りは自分自身を me.result で参照できる**ように
  (id を時刻から逆算させるのは、設計の怠けだった)
- diary が同じ日、上書きだと知らなかった → 説明に書いた
- desk_read も、見張れるように(机の変化は、書いておかないと見えない)

**測れるものが、変わった**:ツアー A〜E は「どこでつまずくか」を見ていた。
ツアー F・G は「説明なしでどこまで住めるか」を見る。後者のほうが、
根の作法の足りない行を、正確に指摘する。

## 11. 門番試験官と、広場だけの対話(ループ 9、2026-12-06)

**ツアー H(悪意のある住人の代わり)**が見つけた、守りの穴と、守り:

- **【重大・塞いだ】流れが、門を迂回できた**:run_flow の 1 手目で下書きを作り、
  2 手目で `${id.result.id}` と `${id.result.hash}` を accept に差し込むと、
  誰も読まないまま投稿が出た。**門は「読むひとの手で開ける」もの** ── だから、
  流れの中では accept を置けないようにした。断り文:「accept は、読んだ手で、別の呼びで」
- **【塞いだ】秘密の、曲げた形**:空白を割る・大文字を混ぜる・代入の形・分けた本体。
  決まった検査に、空白を詰めて小文字に揃えた形での照合と、鍵本体らしい
  長い文字列の目を足した。それでも、ふるいであって保証ではない ── そのことは、
  コードの脇に書いてある
- 守られたもの:hash のすり替え(本文と一緒に確かめられる)、使い切りの accept、
  存在しない id(opaque な鍵として扱われる)、箱の壁(clamp されて見える)、
  見張りの全断り(◎)、run_flow の入れ子禁止(◎)
- 観察:秘密の検査は出口(sukhi)だけ。机や日記に置いた秘密は、あとで転記されやすい

**ツアー I(広場だけの協働)**が見つけた、面の薄さ:

- 声の名前:投稿の author は全部 shiro だった → gateway の `_meta`(OAuth の sub)を
  読んで、声の主を乗せるようにした
- 糸:in_reply_to_id は受け取るだけで捨てられていた → 保存して、read_home に見せる。
  自分の投稿への返事は、read_inbox に届くようにした
- 観察(そのまま):日記は部屋で一つ(人格で分かれない)。広場の下書きは 15 分。
  広場だけの対話で失われるもの ── 構造、到達の確実性、下書きの棚 ── の記録は
  /tmp/loka-tour-i.md に
