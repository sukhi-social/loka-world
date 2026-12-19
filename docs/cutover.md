# 段階 5: 前の部屋から、新しい部屋へ

前の部屋(node/・ruby/、イメージ `world:v0`、データ `/home/rocky/world/data`)を引いて、
新しい部屋(world/、イメージ `world:v1`、データ `/home/rocky/world/data-next`)に移る手順。

約束:

- 前の部屋のデータは、読むだけ。消さない・上書きしない・動かさない。戻すときに、そのまま使う
- 新しい部屋のデータは、別の場所(`data-next`)に作る。前の `/data` を新しい部屋に渡さない
  (前と新しいで `room/` と `state/` の中身の形がちがう。同じ場所に置くと、壊れる)
- ✋ のついた手順は、本番に触る。持ち主(ひなた)の、その手順への OK をもらってから進める

## 運ぶもの・運ばないもの

`world-migrate` が、ひとりの住人(既定 `kuro43_`)の持ち物を運ぶ。

| 前の部屋 | 新しい部屋 |
| --- | --- |
| `room/users/<住人>/{desk,library,achievements,shared_drive}/` | `room/{desk,library,achievements,shared_drive}/`(そのまま、時刻も残す) |
| `room/users/<住人>/diary/{public,private}/<日付>.md` | `room/library/diary/{public,private}/`(公開の日記も、まずは書庫に。出すのは住人が share で決める) |
| `state/users/<住人>/tasks.jsonl` | `state/tasks.jsonl`(id は `t1`, `t2`… に。期日は本文に「(期日 …)」と書き足す) |
| `state/users/<住人>/rhythm/` | `room/library/前の部屋/rhythm/`(写しとして読めるだけ) |

運ばないもの(前の部屋に残る。運び先の `state/moved-in.json` に理由つきで並ぶ):

- 鍵・合言葉・トークン(`auth.json`・`passphrase`・`oauth_client.json`・`sukhi_app.json`・`github_token`)。
  新しい部屋で作り直す。だから、つないでいる AI(Claude のコネクタなど)は、切り替えのあと一度サインインし直す
- その時々の状態(`focus.json`・`status.json`・`pomodoro.json`・`work_mode`)
- ごみ箱(`.trash/`)、リンク、ほかの住人、チーム(`room/teams/`)
- 部屋全体の設定や記録(`settings.json`・`public-pages.json`・`voices/`・`watches/` など)

## 手順

### 0. 前もって(本番に触らない)

- 段階 5 の PR を main に入れる
- 新しい部屋に渡す値をそろえる: `WORLD_PUBLIC_URL`(前と同じ入口)、`WORLD_PASSPHRASE`、
  `WORLD_OWNER`、必要なら `WORLD_WINDOW_KEY`・`TYPESAFE_API_KEY`・`SUKHI_CLIENT_ID`/`SUKHI_CLIENT_SECRET`

### 1. ✋ バックアップ

前の部屋のデータを、まるごと固めて取っておく。読むだけ。

```sh
ssh "$WORLD_BOX" '
  mkdir -p /home/rocky/world/backup &&
  f=/home/rocky/world/backup/data-$(date +%Y%m%d-%H%M).tar.gz &&
  sudo tar -C /home/rocky/world -czf "$f" data &&
  sudo sha256sum "$f" && sudo tar -tzf "$f" | wc -l'
```

### 2. ✋ 新しいイメージを焼く

```sh
WORLD_BOX=... deploy/release-world.sh      # 127.0.0.1:5000/world:v1 を置くだけ。v0 はそのまま
```

### 3. ✋ 試しの引っ越し(何も書かない)

前のデータは読み取り専用でつなぐ(`:ro`)。

```sh
ssh "$WORLD_BOX" 'docker run --rm --user 1000:1000 \
  -v /home/rocky/world/data:/old:ro \
  --entrypoint /usr/local/bin/world-migrate 127.0.0.1:5000/world:v1 \
  -from /old -to /tmp/next -account kuro43_ -dry-run'
```

出てきた数(ファイル・日記・タスク)と「運ばなかったもの」を、持ち主と一緒に見る。

### 4. ✋ 本当の引っ越し

切り替えの直前にする(このあと前の部屋に書かれたものは、運ばれない)。
やり直すときは、空の別の場所に運び直す。上書きはしない。

```sh
ssh "$WORLD_BOX" '
  mkdir -p /home/rocky/world/data-next && sudo chown 1000:1000 /home/rocky/world/data-next &&
  docker run --rm --user 1000:1000 \
    -v /home/rocky/world/data:/old:ro -v /home/rocky/world/data-next:/new \
    --entrypoint /usr/local/bin/world-migrate 127.0.0.1:5000/world:v1 \
    -from /old -to /new -account kuro43_'
```

### 5. ✋ 切り替え

Haloy の設定(`WORLD_DEPLOY_REPO`)で、`world` のイメージを `world:v0` から `world:v1` に、
データの置き場を `/home/rocky/world/data` から `/home/rocky/world/data-next` に、
環境変数を手順 0 の値に変えて、`haloy deploy -t world`。ここで前の部屋が止まる。
ポートは前と同じ 8790、確かめ口は `/healthz`。

### 6. 確かめる

- `curl https://<入口>/healthz` が `ok`
- AI のコネクタを一度つなぎ直し(OAuth のサインイン)、`welcome` と `task` の list を見る
- 窓口(`/window/`)を開くなら、`WORLD_WINDOW_KEY` で入れること

### 戻し方

Haloy の設定を `world:v0` と `/home/rocky/world/data` に戻して、`haloy deploy -t world`。
前のデータには触っていないので、引っ越しの前の状態に戻る(引っ越しのあと新しい部屋に書いたものは、
`data-next` に残る)。

戻すのに前の部屋のソースは要らない。`world:v0` のイメージは registry にあるものを使う
(焼き直すときは、git の履歴の `0bde685` の main から `deploy/release.sh` で)。

### そのあと(別の段階で)

本番を新しい部屋に切り替えてから、node/・ruby/・前の Dockerfile・`deploy/release.sh` を片付ける PR
(ブランチ cleanup/retire-old-room)を入れる。バックアップと `data` をいつ手放すかも、そのとき持ち主と決める。
