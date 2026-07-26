# STEP 6 当日チェックリスト

> ### 🚫 `002_kufu_cloud_problems.sql` は流さない（`DELETE FROM progress` を含む）
> ### ⚠️ 005 の適用は main へのマージより先

根拠・詳細は [STEP6_deploy_runbook.md](STEP6_deploy_runbook.md)（§番号はその節）。
上から順に実行する。各項目は「期待どおりなら次へ、**それ以外なら止めて本編を読む**」。

前提: `export INSTANCE_ID=... AWS_REGION=ap-northeast-1`（§表記の約束）

## A. ローカル事前確認（§0）

- [ ] `git status` → `working tree clean` ／ 未コミットがあれば止める
- [ ] `git diff --stat main..HEAD -- backend/migrations` → `005_set_order_sensitive.sql` の**1件だけ** ／ 002・003・004 が出たら止める（§0.1）
- [ ] `cd backend && go test ./...` → 全行 `ok` ／ `FAIL` が1つでもあれば止める
- [ ] `cd frontend && npm test` → `ℹ fail 0` ／ 1件でも fail なら止める
- [ ] `npm run check:sqljs` → `✅ sql.js の版・ハッシュはすべて一致しています` ／ `❌` なら止める
- [ ] `npm run gen && git status --short` → **出力なし** ／ 差分が出たら止める（§0.3）
- [ ] `git push origin feature/sqljs-judge-fixes` → Actions で test の6ステップが全部緑 ／ 赤なら止める（§2.1）

## B. ローカル動作確認（§1）

- [ ] （初回のみ）`psql -d postgres -c "CREATE ROLE kufusql LOGIN PASSWORD 'localdev';" && createdb -O kufusql kufusql_local` → エラーなし（§1.1）
- [ ] `for f in backend/migrations/00{1,2,3,4,5}_*.sql; do PGPASSWORD=localdev psql -h 127.0.0.1 -U kufusql -d kufusql_local -v ON_ERROR_STOP=1 -f "$f"; done` → 005 で `UPDATE 15` ／ `ERROR` か `UPDATE 15` 以外なら止める（§1.1）
- [ ] `PGPASSWORD=localdev psql -h 127.0.0.1 -U kufusql -d kufusql_local -c "SELECT count(*) t, count(*) FILTER (WHERE NOT order_sensitive) f FROM expected_results;"` → `70 | 15` ／ 違えば止める
- [ ] （別ターミナル）`cd backend && DB_USER=kufusql DB_PASSWORD=localdev DB_NAME=kufusql_local go run ./cmd/api/` → `DB接続成功` / `starting on :8080`
- [ ] `R=$(curl -s localhost:8080/api/problems/3|jq -c '.expected.result_json|fromjson|reverse'); curl -s -X POST localhost:8080/api/judge -H 'Content-Type: application/json' -d "{\"problem_id\":3,\"result_rows\":$R}"|jq -c` → `"is_correct":true` ／ false なら止める（§1.3）
- [ ] `R=$(curl -s localhost:8080/api/problems/5|jq -c '.expected.result_json|fromjson|reverse'); curl -s -X POST localhost:8080/api/judge -H 'Content-Type: application/json' -d "{\"problem_id\":5,\"result_rows\":$R}"|jq -c` → `"is_correct":false` + `値が異なります（カラム: company_name）` ／ true なら止める
- [ ] `echo 'VITE_API_URL=http://localhost:8080' > frontend/.env.local && sed -i '' "s|connect-src 'self' |connect-src 'self' http://localhost:8080 |" frontend/index.html && grep -n connect-src frontend/index.html` → 出力に `http://localhost:8080` が含まれる（§1.4）
- [ ] `cd frontend && npm run dev` → Lv.1 で `SELECT * FROM customers ORDER BY employee_count DESC;` → **`✓ 正解！`** ／ `✗` なら止める（§1.5）
- [ ] DevTools Network で `cdnjs` フィルタ → **0件**、`sql-wasm.js`/`.wasm` が `localhost:5173` ／ 1件でもあれば止める（§1.6）
- [ ] `rm frontend/.env.local && git checkout frontend/index.html frontend/public/service-hours.json` → `git status --short` が**出力なし**（§1.7）

## ⏸ 中断ポイント 1 — ローカル確認まで完了（本番未変更）

## C. バックアップと 005 適用（§2.3〜2.6）

- [ ] `aws ec2 describe-instances --instance-ids "$INSTANCE_ID" --region "$AWS_REGION" --query "Reservations[0].Instances[0].State.Name" --output text` → `running` ／ `stopped` なら `aws ec2 start-instances --instance-ids "$INSTANCE_ID" --region "$AWS_REGION" && aws ec2 wait instance-running --instance-ids "$INSTANCE_ID" --region "$AWS_REGION"`
- [ ] `aws ssm start-session --target "$INSTANCE_ID" --region "$AWS_REGION"` → シェルプロンプトが出る
- [ ] `sudo -u postgres psql -lt | cut -d'|' -f1` → 対象DB名を確認して `DB=<DB名>`
- [ ] `sudo -u postgres pg_dump "$DB" | gzip > /tmp/kufusql_pre005_$(date +%Y%m%d_%H%M).sql.gz && ls -lh /tmp/kufusql_pre005_*.sql.gz` → サイズが 0 でない ／ 0 なら止める
- [ ] `sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM progress;"` → **件数をメモ**（照合の基準）
- [ ] `sudo -u postgres psql -d "$DB" -c "\d expected_results"` → `order_sensitive` 列が**まだ無い** ／ 既にあれば適用済み。§2.6 の確認だけ行う
- [ ] 005 を適用:<br>`sudo -u postgres psql -d "$DB" -v ON_ERROR_STOP=1 <<'SQL'`<br>`BEGIN;`<br>`ALTER TABLE expected_results ADD COLUMN IF NOT EXISTS order_sensitive boolean NOT NULL DEFAULT true;`<br>`UPDATE expected_results SET order_sensitive = false WHERE problem_id IN (1, 2, 3, 4, 11, 12, 13, 14, 15, 20, 40, 41, 42, 46, 58);`<br>`COMMIT;`<br>`SQL`<br>→ `BEGIN` / `ALTER TABLE` / **`UPDATE 15`** / `COMMIT` ／ **`UPDATE 15` 以外なら `ROLLBACK;` して止める**
- [ ] `sudo -u postgres psql -d "$DB" -c "\d expected_results"` → `order_sensitive | boolean | not null default true`
- [ ] `sudo -u postgres psql -d "$DB" -Atc "SELECT string_agg(problem_id::text, ',' ORDER BY problem_id) FROM expected_results WHERE NOT order_sensitive;"` → `1,2,3,4,11,12,13,14,15,20,40,41,42,46,58` ／ 違えば止める（§2.6）
- [ ] `sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM progress;"` → **メモと同じ件数** ／ 変化していたら止める（§6.4）
- [ ] `sudo -u postgres psql -d "$DB" -c "SELECT count(*) FROM problems WHERE sql_template IS NOT NULL;"` → `28` ／ 違えば止める（§2.6）
- [ ] `exit`

## ⏸ 中断ポイント 2 — **005 適用済み・未デプロイ。ここで安全に止まれる**

本番の挙動は変わっていない（旧バイナリは列を読まない・§2.2）。再開は D から。
中断中に不安があれば C のダンプで戻せる（§6.4）。

## D. マージ＝自動デプロイ（§2.7）

- [ ] `git checkout main && git pull && git merge --no-ff feature/sqljs-judge-fixes && git push origin main` → push 成功
- [ ] Actions（`branch:main`）→ test も deploy も **success** ／ 赤なら §4.3 → §6

## E. 本番確認（§3・§4）

UI確認は **07:00〜19:00 JST 内**（時間外はおやすみ画面。curl は時間帯を問わない）

- [ ] `for id in 1 5; do curl -s "https://kufusql.sanpo-insight.com/api/problems/$id"|jq -c '.expected.order_sensitive'; done` → `false` `true` ／ `null` や `true true` なら止める（§4.1）
- [ ] `R=$(curl -s https://kufusql.sanpo-insight.com/api/problems/1|jq -c '.expected.result_json|fromjson|reverse'); curl -s -X POST https://kufusql.sanpo-insight.com/api/judge -H 'Content-Type: application/json' -d "{\"problem_id\":1,\"result_rows\":$R}"|jq -c` → `"is_correct":true` ／ false なら止める
- [ ] `R=$(curl -s https://kufusql.sanpo-insight.com/api/problems/5|jq -c '.expected.result_json|fromjson|reverse'); curl -s -X POST https://kufusql.sanpo-insight.com/api/judge -H 'Content-Type: application/json' -d "{\"problem_id\":5,\"result_rows\":$R}"|jq -c` → `"is_correct":false` ／ true なら止める
- [ ] `curl -sI https://kufusql.sanpo-insight.com/vendor/sql.js/1.14.1/sql-wasm.wasm | grep -iE "content-type|cache-control"` → `application/wasm` + `immutable` ／ 違えば止める（§3.1）
- [ ] `curl -s https://kufusql.sanpo-insight.com/ | grep -c cdnjs` → `0` ／ 1以上なら止める（§3.2）
- [ ] ブラウザ Lv.1 `SELECT * FROM customers ORDER BY employee_count DESC;` → **`✓ 正解！`** ／ `✗` なら §4.3
- [ ] Lv.1 `SELECT * FROM customers WHERE employee_count >= 100;` → `✗ 行数が違います（期待: 8行、実際: 4行）` ／ 正解になったら止める（§4.2c）
- [ ] Lv.5 `... ORDER BY id DESC;` → `✗ 値が異なります（カラム: company_name）`、`ORDER BY id` に直して `✓ 正解！`
- [ ] DevTools Network で `cdnjs` フィルタ → **0件**、`sql-wasm.wasm` の Domain が `kufusql.sanpo-insight.com`（§3.3）
- [ ] Lv.1 正解後にリロード → 解答済みの印が残る（進捗が無傷）

## ⏸ 完了。`WORKLOG.md` を更新し、告知（Lv.1〜4 の件）へ（§7）

## ロールバック（詳細は §6）

- **列は残す** — 旧バイナリは `order_sensitive` を読まない。新バイナリ稼働中の `DROP COLUMN` は即500（§6.2）
- **コードを戻す** — `git revert -m 1 <マージコミットSHA> && git push origin main`（§6.1）
- **応急処置（デプロイ不要）** — `UPDATE expected_results SET order_sensitive = true;` → `UPDATE 70` で修正前の厳密採点に戻る（§6.3）
