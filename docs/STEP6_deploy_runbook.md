# STEP 6 検証・デプロイ手順書（feature/sqljs-judge-fixes）

> **当日の作業は [STEP6_checklist.md](STEP6_checklist.md) を使うこと（1枚・81行）。**
> チェックリストは「打つコマンド」と「見るべき出力」だけを上から並べたもので、
> 各項目に `§番号` が付いている。**根拠・背景・判断の理由はこの本編を参照する。**
> 想定と違う出力が出て止まったときに、該当の §番号を開くのが正しい使い方。

対象ブランチ: `feature/sqljs-judge-fixes`（main 未マージ・13コミット）
作成日: 2026-07-26

この手順書が対象とする変更は次の2つ。

1. **sql.js を cdnjs から自前ホスティング（1.14.1）へ切替** — 外部CDN依存の除去
2. **採点ロジックの修正** — 最重要は `order_sensitive` の追加（Lv.1〜4 等で、利用者が
   `ORDER BY` を付けた正しいSQLが不正解になっていた本番バグの解消）

**この変更は DB マイグレーション（005）の手動適用を伴い、適用順序を間違えると本番が
500 を返す。§2.2 の順序を必ず守ること。**

## 表記の約束

| 記法 | 意味 |
|---|---|
| `<S3_BUCKET>` | フロント配信S3バケット名。GitHub Secrets の `S3_BUCKET_NAME` と同じ値 |
| `<EC2_INSTANCE_ID>` | APIとPostgreSQLが載るEC2のインスタンスID。Secrets の `EC2_INSTANCE_ID` と同じ値 |
| `ERPTQ4JQUVJ1A` | CloudFrontディストリビューションID（`ci.yml` に記載済みのため実値で記す） |

バケット名とインスタンスIDはリポジトリに書かない運用（`ci.yml` は Secrets 参照、README も
プレースホルダー）なので、この手順書でも実値を書かない。作業時はシェル変数に入れて使う。

```bash
export S3_BUCKET=...          # Secrets の S3_BUCKET_NAME と同じ
export INSTANCE_ID=...        # Secrets の EC2_INSTANCE_ID と同じ
export AWS_REGION=ap-northeast-1
```

インスタンスIDが手元に無い場合は次で確認できる。

```bash
aws ec2 describe-instances --region ap-northeast-1 \
  --query "Reservations[].Instances[].[InstanceId,State.Name,Tags[?Key=='Name']|[0].Value]" \
  --output table
```

---

## 0. 事前確認（ローカル、10分）

### 0.1 ブランチとテストの状態

```bash
cd ~/work/github/kufu-sql
git status                      # 確認: working tree clean
git log --oneline main..HEAD    # 確認: 13コミット（06ab736 〜 2637049）
git diff --stat main..HEAD -- backend/migrations
```

最後のコマンドの**期待出力**（本番DBに手を入れる必要があるのは 005 だけ、という確認）:

```
 backend/migrations/005_set_order_sensitive.sql | 7 +++++++
 1 file changed, 7 insertions(+)
```

`002`／`003`／`004` が出てきたら想定外。**特に 002 は `DELETE FROM progress` を含むため、
本番に再適用すると利用者の進捗が全消滅する。** 差分に出ないことを必ず確認する。

### 0.2 テストと版チェック

```bash
cd backend && go test ./... && cd ..
cd frontend && npm test && npm run check:sqljs && cd ..
```

期待出力（要点）:

- `ok github.com/matsutomu/kufu-sql/backend/internal/{handler,repository,usecase}`
- `ℹ pass 29` / `ℹ fail 0`
- `✅ sql.js の版・ハッシュはすべて一致しています`（版が6箇所すべて `1.14.1` で並ぶ）

### 0.3 生成物が生成元と同期していることの確認

```bash
cd frontend && npm run gen && cd ..
git status --short              # 確認: 何も出力されない（差分ゼロ）
```

差分が出たら、コミット済みの生成物が古い。コミットしてから先へ進む。

---

## 1. ローカルでの動作確認

ローカルは「フロント（Vite dev）＋ Go API ＋ ローカルPostgreSQL」の3点で動かす。
**本番APIを向いたままでは採点修正を確認できない**（本番はまだ旧バイナリ）ので、
ローカルAPIに向ける手順を含む。

### 1.1 ローカルPostgreSQLの準備

PostgreSQL 18 が起動していること（Homebrew の例: `brew services start postgresql@18`）。

```bash
cd ~/work/github/kufu-sql

# ロールとDBを作る（既にあればスキップ。パスワードはローカル用の任意値）
psql -d postgres -c "CREATE ROLE kufusql LOGIN PASSWORD 'localdev';"
createdb -O kufusql kufusql_local

# マイグレーションを番号順に適用（005 まで）
for f in backend/migrations/00{1,2,3,4,5}_*.sql; do
  echo "--- $f"
  PGPASSWORD=localdev psql -h 127.0.0.1 -U kufusql -d kufusql_local -v ON_ERROR_STOP=1 -f "$f"
done
```

期待出力: 各ファイルで `CREATE TABLE` / `INSERT 0 1` / `ALTER TABLE` / `UPDATE 15` が並び、
`ERROR` が1行も出ないこと。最後の 005 で `UPDATE 15` が出ることが要点。

適用結果の確認:

```bash
PGPASSWORD=localdev psql -h 127.0.0.1 -U kufusql -d kufusql_local -c \
  "SELECT count(*) AS total, count(*) FILTER (WHERE NOT order_sensitive) AS order_insensitive FROM expected_results;"
```

期待出力:

```
 total | order_insensitive
-------+-------------------
    70 |                15
```

### 1.2 バックエンドの起動

```bash
cd backend
DB_USER=kufusql DB_PASSWORD=localdev DB_NAME=kufusql_local go run ./cmd/api/
```

期待出力:

```
DB接続成功
kufu:SQL API starting on :8080
```

別ターミナルで疎通確認:

```bash
curl -s localhost:8080/api/health          # 期待: {"status":"ok"}
curl -s localhost:8080/api/problems | jq 'length'   # 期待: 70
```

### 1.3 採点修正の確認（API単体・最も確実）

UIを介さずに、期待結果を**行順だけ逆にして**投げる。`jq` で期待結果をAPIから取り出して
そのまま反転させるので、手打ちの写し間違いが起きない。`session_id` は付けない
（付けると progress に行が残る）。

```bash
# Lv.3（order_sensitive=false）: 行順を逆にしても正解になるべき
ROWS=$(curl -s localhost:8080/api/problems/3 | jq -c '.expected.result_json | fromjson | reverse')
curl -s -X POST localhost:8080/api/judge -H 'Content-Type: application/json' \
  -d "{\"problem_id\":3,\"result_rows\":$ROWS}" | jq
```

期待出力: `{"is_correct": true, "message": "正解です！"}`

```bash
# Lv.5（order_sensitive=true）: 行順を逆にしたら不正解になるべき
ROWS=$(curl -s localhost:8080/api/problems/5 | jq -c '.expected.result_json | fromjson | reverse')
curl -s -X POST localhost:8080/api/judge -H 'Content-Type: application/json' \
  -d "{\"problem_id\":5,\"result_rows\":$ROWS}" | jq
```

期待出力: `is_correct: false` / `message: "値が異なります（カラム: company_name）"` /
`hint` が付いてくる。

```bash
# 念のための逆方向確認: 行数が足りない回答は order_sensitive=false でも不正解
curl -s -X POST localhost:8080/api/judge -H 'Content-Type: application/json' \
  -d '{"problem_id":3,"result_rows":[{"id":"2","company_name":"ソラウミ技研株式会社","industry":"IT","employee_count":"45","created_at":"2024-06-15"}]}' | jq
```

期待出力: `is_correct: false` / `message: "行数が違います（期待: 2行、実際: 1行）"`

### 1.4 フロントをローカルAPIに向ける（2ファイルの一時変更）

**どちらもコミットしないこと。** `.env.local` は `.gitignore` の `*.local` で除外されるが、
`index.html` は追跡対象なので戻し忘れに注意。

(1) APIの向き先。`.env.local` は `.env` より優先される。

```bash
cd frontend
echo 'VITE_API_URL=http://localhost:8080' > .env.local
```

(2) CSP。`index.html` の `<meta http-equiv="Content-Security-Policy">` の `connect-src` は
`'self'` と本番APIのみを許可しているため、**そのままでは `http://localhost:8080` への
fetch がブロックされて画面が「おやすみ中」になる**。`connect-src` に一時的に追加する。

```bash
# 変更前の該当箇所を確認
grep -n "connect-src" index.html
# connect-src の並びに http://localhost:8080 を足す（手で編集してよい）
sed -i '' "s|connect-src 'self' |connect-src 'self' http://localhost:8080 |" index.html
grep -n "connect-src" index.html   # 確認: http://localhost:8080 が入っている
```

(3) サービス時間の扱い。ローカルでも `public/service-hours.json`（07:00〜19:00 JST）で
判定されるため、**時間外に検証するなら一時的に広げる**。

```bash
# 時間外に作業する場合のみ。作業後に git checkout で戻す
python3 - <<'EOF'
import json; p='public/service-hours.json'
d=json.load(open(p)); d['start']='00:00'; d['end']='23:59'
json.dump(d, open(p,'w'), ensure_ascii=False, indent=2)
EOF
```

なお `status.json` はローカルに無く 404 になるが、その場合は `/api/health` の結果に委ねる
実装なので問題ない（ローカルAPIが起動していれば通常画面になる）。

### 1.5 フロントの起動と Lv.1 の実操作

```bash
npm install      # 初回のみ
npm run dev      # → http://localhost:5173/
```

ブラウザで開き、「スタート」→ 左サイドバーの **Lv.1 はじめての顧客リスト** を選ぶ。

**(a) ORDER BY なし（従来から正解のケース）**

エディタに入力して `▶ 実行`:

```sql
SELECT * FROM customers;
```

期待表示: 実行結果タブに8行（株式会社アオゾラ商事 〜 アマオト株式会社）、結果の下に
**`✓ 正解！`**、サイドバーの Lv.1 に解答済みの印が付く。

**(b) ORDER BY あり（今回の修正で正解になるケース。最重要）**

```sql
SELECT * FROM customers ORDER BY employee_count DESC;
```

期待表示: 実行結果は株式会社みなと製作所（300）が先頭の8行、判定は **`✓ 正解！`**。

> ここが `✗ 値が異なります（カラム: id）` になる場合、`order_sensitive` が届いていない。
> ローカルDBに 005 が当たっていない（§1.1 の `UPDATE 15` を確認）か、
> ブラウザが古いバンドルを見ている（ハードリロード）かのどちらか。

**(c) 行順が採点される問題（Lv.5）**

**Lv.5 請求書の宛名チェック** を選び、`ORDER BY` の向きだけ変えて実行:

```sql
SELECT company_name FROM customers WHERE company_name LIKE '株式会社%' ORDER BY id DESC;
```

期待表示: 4行（ヤマビコ建設が先頭）が出て、判定は
**`✗ 値が異なります（カラム: company_name）`**。`ORDER BY id`（昇順）に直すと `✓ 正解！`。

### 1.6 sql.js が vendor から読まれていることの確認

DevTools（⌥⌘I）→ Network タブ → `Disable cache` にチェック → ページをリロード。

| 確認項目 | 期待 |
|---|---|
| `sql-wasm.js` の Domain | `localhost:5173`（`/vendor/sql.js/1.14.1/sql-wasm.js`） |
| `sql-wasm.wasm` の Domain | `localhost:5173`（同ディレクトリ） |
| フィルタに `cdnjs` と入力 | **1件も出ない** |

Console でも確認できる:

```js
document.querySelector('script[src*="sql-wasm"]').src
// 期待: "http://localhost:5173/vendor/sql.js/1.14.1/sql-wasm.js"
performance.getEntriesByType('resource').map(r => r.name).filter(n => n.includes('sql-wasm'))
// 期待: 上記jsとwasmの2件のみ。cdnjs.cloudflare.com を含む要素が無いこと
```

### 1.7 一時変更の後片付け（忘れないこと）

```bash
cd frontend
rm .env.local
git checkout index.html public/service-hours.json
git status --short          # 確認: 何も出力されない
```

---

## 2. デプロイ手順

### 2.1 main へのマージ方法

**推奨: マージコミット（`--no-ff`）。squash も rebase も勧めない。**

理由:

1. **13コミットの履歴そのものが価値**。red-first（`e8404c1` で意図的にREDのテストを追加 →
   `2313729` / `d0d8298` で緑化）の経過、版ズレの発見、折衷案を採った理由がコミット単位で
   残っている。squash すると1つのメッセージに潰れて追えなくなる。
2. **論理的に独立した修正が混ざっている**（sql.js自前ホスティング／行順採点／列名救済の
   偽陽性／`normalizeValue` のガード）。あとで1つだけ戻したい可能性があり、
   コミット粒度を残しておくと `git revert <sha>` で個別に戻せる。
3. **rebase は force-push が必要**。`origin/feature/sqljs-judge-fixes` は既に push 済みなので、
   履歴を書き換えると既存の参照とズレる。マージコミットなら書き換え不要。
4. ロールバックは `git revert -m 1 <マージコミット>` の1コマンドで済む（§6.1）。

まずCIを緑にしてからマージする。`on.push.branches` に `feature/**` を含めているので、
**PRを開かなくてもブランチへの push で test ジョブが走る**（deploy は main への push のみ）。

```bash
git push origin feature/sqljs-judge-fixes
open "https://github.com/matsutomu/kufu-sql/actions?query=branch%3Afeature%2Fsqljs-judge-fixes"
```

確認: run が1件作られ、`test` ジョブの6ステップ（checkout / Set up Go / Run Go tests /
Set up Node.js / Run frontend script tests / Check sql.js version consistency）がすべて緑。
`deploy` ジョブは**そもそも作られない**（`if` で除外されるため skipped 表示になる）。

PRも開く場合（レビュー履歴を残したいとき。CIの内容は同じ）:

```bash
open "https://github.com/matsutomu/kufu-sql/compare/main...feature/sqljs-judge-fixes?expand=1"
```

> `gh` CLI は未インストールのため、この手順書ではブラウザ操作で書いている。
> 入れる場合は `brew install gh` → `gh auth login` 後に
> `gh pr create` / `gh pr checks --watch` / `gh run watch` が使える。

**マージはまだ実行しない。次の 2.2 を先に済ませる。**

### 2.2 適用順序（ここを間違えると本番が500になる）

```
① DBバックアップ  →  ② 005を適用  →  ③ 適用確認  →  ④ mainへマージ（＝自動デプロイ）
```

**なぜこの順序か。** 新バイナリの `GetProblemDetail` は
`SELECT id, problem_id, answer_sql, result_json, order_sensitive FROM expected_results` を
実行する。列が存在しないまま新バイナリを動かすとこのクエリが毎回エラーになり、
`/api/problems/{id}` と `/api/judge` が 500 を返す（＝問題を開けず採点もできない）。

逆順（先に列を追加）は安全である。現行の本番バイナリのSQLは全て列名を明示しており
（`SELECT *` は本番コードに存在しない）、列が1つ増えても影響を受けない。
つまり **②〜③を終えてから④に進む間、本番の挙動は一切変わらない**。

### 2.3 EC2へ接続する

DBはEC2内のローカルPostgreSQLで外部非公開のため、インスタンス上で作業する。
サービス時間外はEC2が停止しているので、停止中なら先に起動する。

```bash
aws ec2 describe-instances --instance-ids "$INSTANCE_ID" --region "$AWS_REGION" \
  --query "Reservations[0].Instances[0].State.Name" --output text
# stopped の場合のみ:
aws ec2 start-instances --instance-ids "$INSTANCE_ID" --region "$AWS_REGION"
aws ec2 wait instance-running --instance-ids "$INSTANCE_ID" --region "$AWS_REGION"

aws ssm start-session --target "$INSTANCE_ID" --region "$AWS_REGION"
```

`aws ssm start-session` には session-manager-plugin が必要
（未導入なら `brew install --cask session-manager-plugin`）。

インスタンス上でDB名を確認する（推測しない）:

```bash
sudo systemctl cat kufu-sql | grep -iE "Environment|EnvironmentFile"
sudo -u postgres psql -lt | cut -d'|' -f1
```

以降 `DB=<確認したDB名>` として進める。

```bash
DB=kufusql        # ← 上で確認した実際の名前に置き換える
```

### 2.4 ① バックアップ（進捗データの保険）

```bash
sudo -u postgres pg_dump "$DB" | gzip > /tmp/kufusql_pre005_$(date +%Y%m%d_%H%M).sql.gz
ls -lh /tmp/kufusql_pre005_*.sql.gz          # 確認: サイズが 0 でない
```

適用前の状態を記録しておく（あとで「進捗が消えていない」ことを示す基準になる）:

```bash
sudo -u postgres psql -d "$DB" -c "SELECT count(*) AS progress_rows FROM progress;"
sudo -u postgres psql -d "$DB" -c "SELECT count(*) AS solved FROM progress WHERE is_correct;"
sudo -u postgres psql -d "$DB" -c "\d expected_results"
```

**この3つの出力（特に progress の件数）をメモする。** `\d expected_results` の時点では
`order_sensitive` 列が**無い**ことを確認する。

### 2.5 ② 005 の適用

適用するSQLは以下（`backend/migrations/005_set_order_sensitive.sql` の実体）。

```sql
ALTER TABLE expected_results ADD COLUMN IF NOT EXISTS order_sensitive boolean NOT NULL DEFAULT true;

UPDATE expected_results SET order_sensitive = false WHERE problem_id IN (1, 2, 3, 4, 11, 12, 13, 14, 15, 20, 40, 41, 42, 46, 58);
```

進捗データを消さずに適用できる根拠:

- `ALTER TABLE ... ADD COLUMN` の対象は `expected_results` のみ。`progress` には触らない。
- `DEFAULT true` 付きの列追加なので既存70行は自動で `true` になり、`NOT NULL` 違反も起きない
  （PostgreSQL 11以降、デフォルト付きの列追加はテーブル全体の書き換えを伴わない）。
- `UPDATE` の対象も `expected_results` の15行のみ。`DELETE` は1つも含まない。
- `IF NOT EXISTS` と固定IDリストのため**冪等**。二重に流しても結果は同じ。

インスタンス上でトランザクションにまとめて実行する（途中で失敗したら何も残らない）:

```bash
sudo -u postgres psql -d "$DB" -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
ALTER TABLE expected_results ADD COLUMN IF NOT EXISTS order_sensitive boolean NOT NULL DEFAULT true;
UPDATE expected_results SET order_sensitive = false WHERE problem_id IN (1, 2, 3, 4, 11, 12, 13, 14, 15, 20, 40, 41, 42, 46, 58);
COMMIT;
SQL
```

期待出力:

```
BEGIN
ALTER TABLE
UPDATE 15
COMMIT
```

`UPDATE 15` 以外（0 や 14）が出たら止めて調査する。問題データ自体が想定と違う。

### 2.6 ③ 適用確認

```bash
sudo -u postgres psql -d "$DB" -c "\d expected_results"
```

期待: `order_sensitive | boolean | not null default true` の行があること。

```bash
sudo -u postgres psql -d "$DB" -c \
  "SELECT count(*) AS total, count(*) FILTER (WHERE NOT order_sensitive) AS order_insensitive FROM expected_results;"
```

期待: `total = 70` / `order_insensitive = 15`。

```bash
sudo -u postgres psql -d "$DB" -Atc \
  "SELECT string_agg(problem_id::text, ',' ORDER BY problem_id) FROM expected_results WHERE NOT order_sensitive;"
```

期待: `1,2,3,4,11,12,13,14,15,20,40,41,42,46,58`
（リポジトリの `backend/internal/usecase/testdata/all.json` と一致する集合）

```bash
sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM progress;"
sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM progress WHERE is_correct;"
```

期待: **§2.4 でメモした件数と同じ**（列追加で進捗が失われていないことの確認）。

003/004 が既に当たっていることも併せて確認しておく（当たっていなければモバイル穴埋めが
動かないため、今回とは別の問題として切り分けられる）:

```bash
sudo -u postgres psql -d "$DB" -c "SELECT count(*) AS mobile_ready FROM problems WHERE sql_template IS NOT NULL;"
# 期待: 28
```

ここまで済んだら SSM セッションを抜ける（`exit`）。

### 2.7 ④ main へマージ（自動デプロイの起動）

```bash
git checkout main
git pull
git merge --no-ff feature/sqljs-judge-fixes    # エディタが開く。既定のメッセージで良い
git push origin main
# デプロイの進行を追う（Actionsタブ。main への push なので deploy ジョブが動く）
open "https://github.com/matsutomu/kufu-sql/actions?query=branch%3Amain"
```

### 2.8 CI/CD が自動でやる範囲 / 手動が必要な範囲

どのイベントで何が動くか（`.github/workflows/ci.yml` の `on` と `deploy.if`）:

| イベント | test | deploy |
|---|---|---|
| `main` への push | 実行 | **実行**（`github.event_name == 'push' && github.ref == 'refs/heads/main'`） |
| `feature/**` への push | 実行 | 実行されない |
| `main` 向けPR（作成・更新） | 実行 | 実行されない（PRの `github.ref` は `refs/pull/<番号>/merge`） |

test ジョブには `if` が無く、イベントによる分岐も無いので、**PRでもブランチpushでも
main pushでも同じ6ステップが同じ順で実行される**。

`main` への push で `deploy` ジョブが**自動実行する**こと:

| 内容 | 補足 |
|---|---|
| test ジョブ（Goテスト・nodeテスト・sql.js版チェック） | 失敗すると deploy に進まない |
| Go ARM64 バイナリのビルド | `GOOS=linux GOARCH=arm64` |
| フロントのビルド（`npm ci` + `npm run build`） | |
| S3 への同期（`--delete`） | `status.json` / `maintenance.html` / `_deploy/*` は保護 |
| `service-hours.json` の再アップロード | `Cache-Control: max-age=300` |
| vendor の `sql-wasm.js` / `.wasm` の再アップロード | `Content-Type: application/wasm` と `immutable` を明示 |
| `index.html` の再アップロード | `Cache-Control: max-age=60, must-revalidate` |
| **CloudFront の無効化（`/*`）** | 手動実行は不要（§5参照） |
| EC2 の起動待ち・SSMエージェント待ち | 停止中でも push だけで起動する |
| バイナリのEC2転送と `systemctl restart kufu-sql` | 署名付きURL経由。完了後に `_deploy/api` を削除 |

**自動化されていない＝手動が必要**なこと:

| 内容 | 参照 |
|---|---|
| **DBマイグレーション（005）の適用** | §2.2〜2.6。CIにDB操作は一切入っていない |
| 適用前のバックアップ | §2.4 |
| 本番反映後の確認 | §3・§4 |
| ロールバック | §6 |
| サービス時間外にデプロイした場合のEC2停止確認 | deployジョブがEC2を起動する。以後の停止は通常の運用（時間外停止）に従う |

---

## 3. 本番反映後の確認（配信物）

デプロイ完了後、まずCLIで確認する（ブラウザのキャッシュに惑わされないため）。

### 3.1 vendor が自ドメインから配信され、Content-Type が正しいこと

```bash
curl -sI https://kufusql.sanpo-insight.com/vendor/sql.js/1.14.1/sql-wasm.wasm | \
  grep -iE "^(HTTP|content-type|cache-control|x-cache)"
```

期待出力:

```
HTTP/2 200
content-type: application/wasm
cache-control: public, max-age=31536000, immutable
x-cache: Miss from cloudfront   （2回目以降は Hit from cloudfront）
```

```bash
curl -sI https://kufusql.sanpo-insight.com/vendor/sql.js/1.14.1/sql-wasm.js | \
  grep -iE "^(HTTP|content-type|cache-control)"
```

期待出力: `HTTP/2 200` / `content-type: text/javascript` /
`cache-control: public, max-age=31536000, immutable`

配信物が手元のファイルと同一であることも確認できる（改竄・取り違えの検知）:

```bash
curl -s https://kufusql.sanpo-insight.com/vendor/sql.js/1.14.1/sql-wasm.wasm | \
  openssl dgst -sha384 -binary | openssl base64 -A
# 期待: o013lO7BlkJf7tacsevpQiMi8GRMaF1YW/VO/Ep3M+KW19KyiKnflwvFf00bvRwQ
#       （NOTICE.md の記録値と一致）
```

### 3.2 CSP に cdnjs が残っていないこと

```bash
curl -s https://kufusql.sanpo-insight.com/ | grep -o 'Content-Security-Policy[^>]*'
```

期待: 出力の中に `cdnjs` が**現れない**こと。`script-src` が
`'self' 'wasm-unsafe-eval' https://www.googletagmanager.com` になっていること
（`'wasm-unsafe-eval'` はWASMのコンパイルに必要なので残る）。

念のためHTML全体でも確認:

```bash
curl -s https://kufusql.sanpo-insight.com/ | grep -c cdnjs      # 期待: 0
curl -s https://kufusql.sanpo-insight.com/ | grep -o '/vendor/sql.js/[^"]*'
# 期待: /vendor/sql.js/1.14.1/sql-wasm.js
```

### 3.3 DevTools での確認（ブラウザ実機）

https://kufusql.sanpo-insight.com/ を開く（**サービス時間 07:00〜19:00 JST 内**。
時間外は「おやすみ中」画面になり、SQL実行画面まで進めない）。

Network タブ → `Disable cache` にチェック → ハードリロード（⇧⌘R）→ 問題を1つ開く。

| 確認項目 | 期待 |
|---|---|
| フィルタに `cdnjs` | **0件**（1件でもあれば旧バンドルが配信されている。§5のキャッシュを疑う） |
| `sql-wasm.js` の Domain | `kufusql.sanpo-insight.com` |
| `sql-wasm.wasm` の Domain | `kufusql.sanpo-insight.com`、Type が `wasm` |
| `sql-wasm.wasm` の Response Headers | `content-type: application/wasm` |
| Console | WASM関連のエラー・CSP違反の警告が出ていないこと |

Console での一括確認:

```js
performance.getEntriesByType('resource').map(r => r.name).filter(n => /cdnjs|sql-wasm/.test(n))
// 期待: 自ドメインの sql-wasm.js と sql-wasm.wasm の2件のみ。cdnjs を含む要素が無いこと
```

---

## 4. 採点修正の確認（最重要）

### 4.1 まずAPIで確認する（UIより確実・進捗を汚さない）

最初に、DBの値がAPIまで出てきていることを直接見る（`/api/problems/{id}` のレスポンスには
`expected.order_sensitive` が含まれる）。

```bash
for id in 1 5; do
  echo -n "Lv.$id order_sensitive="
  curl -s "https://kufusql.sanpo-insight.com/api/problems/$id" | jq -c '.expected.order_sensitive'
done
```

期待出力:

```
Lv.1 order_sensitive=false
Lv.5 order_sensitive=true
```

`null` が返る場合は旧バイナリが動いている（列を読んでいない）。
両方 `true` なら 005 の `UPDATE` が当たっていない（§2.6 をやり直す）。

続けて採点そのものを確認する。`session_id` を付けないので `progress` に行は残らない。

```bash
# Lv.1（order_sensitive=false）: 期待結果を行反転しても正解
ROWS=$(curl -s https://kufusql.sanpo-insight.com/api/problems/1 | jq -c '.expected.result_json | fromjson | reverse')
curl -s -X POST https://kufusql.sanpo-insight.com/api/judge \
  -H 'Content-Type: application/json' \
  -d "{\"problem_id\":1,\"result_rows\":$ROWS}" | jq
```

期待出力: `{"is_correct": true, "message": "正解です！"}`

```bash
# Lv.5（order_sensitive=true）: 行反転したら不正解
ROWS=$(curl -s https://kufusql.sanpo-insight.com/api/problems/5 | jq -c '.expected.result_json | fromjson | reverse')
curl -s -X POST https://kufusql.sanpo-insight.com/api/judge \
  -H 'Content-Type: application/json' \
  -d "{\"problem_id\":5,\"result_rows\":$ROWS}" | jq
```

期待出力: `is_correct: false` / `message: "値が異なります（カラム: company_name）"`

この2つが期待どおりなら、`order_sensitive` が
DB → repository → handler → usecase まで本番で通っている。

### 4.2 ブラウザで自分の目で確認する

サービス時間内に https://kufusql.sanpo-insight.com/ を開き、「スタート」→ **Lv.1**。

**(a) 修正の本体**

```sql
SELECT * FROM customers ORDER BY employee_count DESC;
```

`▶ 実行` → 期待表示: 8行（株式会社みなと製作所 300 が先頭）＋ **`✓ 正解！`**

> **これが修正前の本番では `✗ 値が異なります（カラム: id）` になっていた。**
> 同じSQLで正解になることが、今回の修正の確認そのもの。

**(b) 別の並び順でも正解になること**

```sql
SELECT * FROM customers ORDER BY company_name;
```

期待表示: **`✓ 正解！`**（並び順を問わないので、どの `ORDER BY` でも正解になる）

**(c) 緩くなり過ぎていないこと（重要な逆方向確認）**

```sql
SELECT * FROM customers WHERE employee_count >= 100;
```

期待表示: 4行が出て **`✗ 行数が違います（期待: 8行、実際: 4行）`**
（行順を無視するようにしただけで、内容の一致は従来どおり求められる）

**(d) 行順が採点される問題（Lv.5）**

**Lv.5 請求書の宛名チェック** で:

```sql
SELECT company_name FROM customers WHERE company_name LIKE '株式会社%' ORDER BY id DESC;
```

期待表示: 4行（株式会社ヤマビコ建設が先頭）＋
**`✗ 値が異なります（カラム: company_name）`**

続けて昇順に直す:

```sql
SELECT company_name FROM customers WHERE company_name LIKE '株式会社%' ORDER BY id;
```

期待表示: **`✓ 正解！`**

**(e) 進捗が保持されていること**

Lv.1 を正解した状態でページをリロード → サイドバーの Lv.1 に解答済みの印が残っていること
（`progress` が 005 適用で壊れていないことの実地確認）。

### 4.3 期待どおりでなかった場合の切り分け

| 症状 | 疑う場所 | 確認方法 |
|---|---|---|
| 問題を開くと画面が出ない／採点で失敗する | 005 未適用のまま新バイナリが動いている | EC2で `sudo journalctl -u kufu-sql -n 50` に `order_sensitive` のエラーが出る。§2.5 を実行 |
| Lv.1 の `ORDER BY` が不正解のまま | 旧バイナリが動いている | Actionsタブでデプロイのrunがsuccessかを確認。EC2で `sudo systemctl status kufu-sql` の起動時刻を見る |
| 同上（APIは4.1で正解になる） | ブラウザが旧バンドルを見ている | ⇧⌘R でハードリロード。§5 のキャッシュを確認 |
| Lv.5 が反転でも正解になる | 005 の `UPDATE` が想定外の行に当たった | §2.6 の集合確認をやり直す |

---

## 5. CloudFront キャッシュ無効化

**通常は手動作業は不要。** deploy ジョブが毎回 `--paths "/*"` で無効化している
（`ci.yml` の `Invalidate CloudFront cache`）。以下は「手動で最小限に絞る場合」と
「なぜ vendor が不要か」の整理。

| パス | 無効化 | 理由 |
|---|---|---|
| `/index.html` | **必要** | ファイル名が固定。`max-age=60, must-revalidate` なので放置でも最大1分だが、確実に切り替えるなら指定する |
| `/` | **必要** | CloudFront は `/` と `/index.html` を**別のキャッシュキー**として保持する。`/index.html` だけ無効化しても、ルートURLで来た利用者には古いHTMLが残り得る |
| `/assets/*` | 不要 | Vite がハッシュ付きファイル名で出力する（例 `index-B5Thkuly.js`）。内容が変わればURLが変わるため、古いキャッシュは参照されない |
| `/vendor/sql.js/1.14.1/*` | 不要 | パスにバージョンを含み `immutable`。**さらに今回は新規パス**（cdnjsから切り替える変更なので、このパスは本番に存在したことがない）＝古いキャッシュが原理的に存在しない |
| `/service-hours.json` | 今回は不要 | 今回の変更に含まれない。変更した場合は `max-age=300` なので最大5分待つか、このパスを指定する |
| `/status.json` | **触らない** | CachingDisabled、Lambdaが更新する運用領域 |
| `/maintenance.html` | 不要 | 今回の変更に含まれない |

手動で最小限に絞る場合:

```bash
aws cloudfront create-invalidation --distribution-id ERPTQ4JQUVJ1A \
  --paths "/" "/index.html"
```

全体を無効化する場合（CIと同じ。`/*` は1パス分としてカウントされ、月1,000パスまで無料）:

```bash
aws cloudfront create-invalidation --distribution-id ERPTQ4JQUVJ1A --paths "/*"
```

完了確認:

```bash
aws cloudfront list-invalidations --distribution-id ERPTQ4JQUVJ1A \
  --query "InvalidationList.Items[0].[Id,Status,CreateTime]" --output table
# 期待: Status が Completed（通常1〜2分）
```

> 注意: `--paths "/vendor/sql.js/1.14.1/*"` を実行しても害はないが、意味もない。
> 版を上げるときは**新しいディレクトリ名**で配信するため、無効化ではなく
> `index.html` と `useSqlJs.ts` の参照先更新（＋ `npm run check:sqljs`）が正しい対処になる。

---

## 6. ロールバック手順

### 6.1 コード（フロント・バックエンド）を戻す

マージコミットを revert して push すれば、CIが同じ経路で前の状態を再デプロイする。

```bash
git checkout main && git pull
git log --oneline -5                          # マージコミットのSHAを確認
git revert -m 1 <マージコミットのSHA>          # -m 1 = main側を残す
git push origin main
open "https://github.com/matsutomu/kufu-sql/actions?query=branch%3Amain"   # デプロイ完了を待つ
```

確認:

```bash
curl -s https://kufusql.sanpo-insight.com/ | grep -o '/vendor/sql.js/[^"]*' || echo "vendor参照なし（=戻った）"
curl -s https://kufusql.sanpo-insight.com/api/health   # 期待: {"status":"ok"}
```

**revert すると `order_sensitive` を読まない旧バイナリに戻るため、
Lv.1〜4 の `ORDER BY` 偽陰性（正解が弾かれるバグ）も復活する**ことを理解した上で行う。
「採点が緩くなった」ことが問題なら、revert ではなく後述の 6.3（DB側で無効化）の方が影響が小さい。

### 6.2 005 を適用した後に戻す場合の注意点

**原則: 列は残したままでよい。DROP は不要かつ危険。**

- 旧バイナリのSQLは列名を明示しており `order_sensitive` を参照しない。
  列が残っていても**旧バイナリは正常に動く**。
- 逆に、**新バイナリが動いている状態で `DROP COLUMN` すると
  `/api/problems/{id}` と `/api/judge` が即座に 500 になる**。
  順序は必ず「①コードを revert してデプロイ完了 → ②必要なら DROP」。

どうしても列を落とす場合:

```bash
# 前提: 6.1 のデプロイ完了を確認済みであること
sudo -u postgres psql -d "$DB" -v ON_ERROR_STOP=1 -c \
  "ALTER TABLE expected_results DROP COLUMN IF EXISTS order_sensitive;"
sudo -u postgres psql -d "$DB" -c "\d expected_results"   # 確認: 列が消えている
sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM progress;"  # 確認: 進捗は無傷
```

再適用したいときは 005 をもう一度流すだけでよい（冪等。§2.5 と同じSQL）。
15行の `false` は固定IDリストから復元されるので、DROP で失った情報は無い。

### 6.3 コードは戻さず、採点だけ従来の挙動に戻す（影響最小の応急処置）

「行順非依存の採点だけを止めたい」場合は、デプロイをやり直さずDBだけで切り替えられる。
新バイナリは列の値をそのまま使うため、全問 `true` にすれば修正前と同じ厳密採点になる。

```bash
sudo -u postgres psql -d "$DB" -c "UPDATE expected_results SET order_sensitive = true;"
# 期待: UPDATE 70
```

元に戻す（修正を再有効化する）:

```bash
sudo -u postgres psql -d "$DB" -v ON_ERROR_STOP=1 -c \
  "UPDATE expected_results SET order_sensitive = false WHERE problem_id IN (1, 2, 3, 4, 11, 12, 13, 14, 15, 20, 40, 41, 42, 46, 58);"
# 期待: UPDATE 15
```

APIは再起動不要（毎リクエストでDBを読む）。反映は次の採点から。

### 6.4 DBを丸ごと戻す（最後の手段）

§2.4 のダンプから復元する。**`progress` を含む全テーブルを上書きするため、
ダンプ取得後に増えた利用者の進捗は失われる。** 採点の不具合より重い事故
（データ破損など）に限って使う。

```bash
# インスタンス上で。事前に現状のダンプも取っておく
sudo -u postgres pg_dump "$DB" | gzip > /tmp/kufusql_before_restore_$(date +%Y%m%d_%H%M).sql.gz
sudo systemctl stop kufu-sql
gunzip -c /tmp/kufusql_pre005_<日時>.sql.gz | sudo -u postgres psql -d "$DB" -v ON_ERROR_STOP=1
sudo systemctl start kufu-sql
sudo systemctl status kufu-sql          # 確認: active (running)
curl -s localhost:8080/api/health       # 期待: {"status":"ok"}
```

---

## 7. デプロイ後にやること（この手順書の対象外・別作業）

- `WORKLOG.md` の「main へマージしてデプロイ」をチェック済みにする
- **修正内容の告知**（Lv.1〜4 で `ORDER BY` を付けた正解が弾かれていた件）。
  対象の利用者は「正しく書けたのに不正解にされた」経験をしているため、
  進捗が誤って未解答のまま残っている可能性がある点にも触れる
- 残作業（プライバシーポリシー、入力バリデーション、CSPのCloudFrontヘッダー移行、
  Safe Browsing 誤検知対応）は `WORKLOG.md` を参照
