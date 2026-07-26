# 作業ログ：sql.js自前ホスティングと採点ロジック修正

ブランチ: feature/sqljs-judge-fixes
最終更新: 2026-07-26

## 経緯

Qiita記事への批評をきっかけに、「自分が説明できないコードを公開している」
状態を解消するため、セキュリティ観点でソースを読み直す作業を開始した。
外部CDN依存の除去から入り、採点ロジックの複数の問題に到達した。

## 完了（ブランチ上・未デプロイ）

| commit | 内容 |
|---|---|
| 06ab736 | sql.js を cdnjs から自前ホスティング(1.14.1)へ切替 |
| d0c9a15 | order_sensitive 追加、ORDER BY 偽陰性を解消 |
| e8404c1 | 回帰テストを先行追加（red-first） |
| 2313729 | 列名不一致救済の偽陽性を塞ぐ（救済は名前不一致1列のみ） |
| d0d8298 | normalizeValue に先頭ゼロ・16桁整数のガード追加 |

### 判明した事実

- 期待結果(result_json)は npm 1.14.1 / SQLite 3.49.1 で生成されていたが、
  ブラウザは cdnjs 1.10.2 / SQLite 3.45.0 で実行していた（版ズレが元から存在）
- 70問の回帰検証では両版で結果はバイト一致。実害は無し
- ORDER BY 未指定の問題（Lv.1〜4）で、利用者が ORDER BY を付けた
  正しいSQLを書くと不正解になっていた（実証済み・本番で継続中）
- 列名不一致時の救済が、値のスワップを正解と判定していた
- normalizeValue が "0012" と "12" を同一視していた（現データでは該当なし）

## 残作業

- [x] #4a hasTopLevelOrderBy のテスト（node --test / 追加依存なし・22件）
- [x] #4b 70問の testdata 化（gen_problems.cjs が all.json を出力）
      - backend/internal/usecase/testdata/all.json に answer_sql / result_json /
        order_sensitive を出力。Go側で全70問を採点にかけて検証する
      - testdata の陳腐化検知は「生成元スクリプトの SHA-256 を all.json に埋め、
        Goテストで照合」。CIでの sql.js 実行は不要（go test ./... に含まれる）
      - sql.js の版は生成側（npm）と配信側（public/vendor のディレクトリ名）の
        両方を all.json に記録し、一致をGoテストで検証（版ズレの再発防止）
- [x] #4c handler の配線テスト（httptest + sqlmock。order_sensitive が
      repository → handler → usecase まで届くことを両方向で確認）
- [x] #5 版文字列の一致検証＋vendor の sha384 照合
      - scripts/check_sqljs_version.cjs（npm run check:sqljs）をCIのtestジョブに追加
      - 版文字列6箇所: package.json / vendorディレクトリ名 / index.html /
        useSqlJs.ts / ci.yml のS3パス / NOTICE.md 見出し
      - ハッシュ: vendor 2ファイルの sha384＋sql-wasm.js の sha512(cdnjs SRI)
- [x] STEP 6 検証手順書 → docs/STEP6_deploy_runbook.md
      （ローカル確認・デプロイ順序・本番確認・キャッシュ無効化・ロールバック）
      ※ 005 は main へマージする前に手動適用すること（順序を誤ると本番が500）
- [ ] main へマージしてデプロイ
      ※ 先に feature/** への push でCIを走らせて緑を確認する
        （pull_request トリガは元からあったが、PR未作成＋push対象がmain限定で
          このブランチのテストは一度もCIで実行されていなかった）
- [ ] 修正内容の告知（Lv.1〜4 で正解が弾かれていた件）

## 別件・未着手

- [ ] プライバシーポリシー設置（GA・進捗データの棚卸しから）
- [ ] 入力バリデーション（ResultRows のサイズ上限、IDOR、タイムアウト）
- [ ] CSP を meta から CloudFront レスポンスヘッダーへ移行
- [ ] Google Safe Browsing 誤検知対応

## 方針

- コミット/プッシュ/デプロイは明示指示があるまで行わない
- テストは red-first（修正前に失敗するテストを書く）
- vendor 配下の版を上げるときは必ずディレクトリ名も変える
  （immutable キャッシュのため、同一パスでの差し替えは更新が届かない）
