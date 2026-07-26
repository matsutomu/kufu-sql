# サードパーティ同梱物 — sql.js 1.14.1

このディレクトリには、ブラウザ内でSQLを実行するために sql.js を自前ホスティングで同梱しています。
（従来は cdnjs から配信していたものを、可用性・プライバシー・改竄耐性のため同一オリジン配信に変更）

## 同梱ファイル

| ファイル | 内容 |
|---|---|
| `sql-wasm.js`   | sql.js ローダー（Emscripten生成のJSグルーコード） |
| `sql-wasm.wasm` | SQLite を WebAssembly にコンパイルしたバイナリ |
| `LICENSE`       | sql.js のライセンス原文（MIT） |
| `AUTHORS`       | sql.js の著作権者一覧（MITの著作権表示の一部） |

## ライセンス

- **sql.js** — MIT License（`LICENSE` 参照）。
  MITは著作権表示およびライセンス文の保持を条件とするため、`LICENSE` / `AUTHORS` を本ディレクトリに同梱しています。
- **SQLite**（`sql-wasm.wasm` に内包）— **パブリックドメイン**。
  SQLite 本体は著作権が放棄されており、利用に制限はありません。<https://www.sqlite.org/copyright.html>

## 取得元と検証（provenance）

- 取得元: npm 公式レジストリ `sql.js@1.14.1`（`npm pack sql.js@1.14.1` の `dist/`）
- cdnjs 配信の同バージョンとバイト単位で一致することを確認済み（`cmp` で identical）
- `sql-wasm.js` は cdnjs 公開の SRI(sha512) と一致:
  `sha512-2IoSJJA0b2lrfqW2li6S4Idc0LKs/jNq7A1Os7lW9LOMsRzDWXDScq6KYce8HdZwxSu1aElZaBdQV9dKJkemlg==`

### 参考ハッシュ（sha384, base64）

- `sql-wasm.js`   : `sha384-4BFYB3flXPr2Z7nY58MEovqPlVDyWWBDlHTclbOjtPii317X+bu9vsbPUCkb//6+`
- `sql-wasm.wasm` : `sha384-o013lO7BlkJf7tacsevpQiMi8GRMaF1YW/VO/Ep3M+KW19KyiKnflwvFf00bvRwQ`

## npm パッケージ `sql.js` の位置づけ

ブラウザ実行時のバイナリはこの vendor ディレクトリのファイルで、npm の `sql.js` は
**実行時には使いません**。npm の `sql.js` は次の用途のみに使うため、`package.json` では
**`devDependencies` に置き、バージョンを `1.14.1` に厳密固定**しています（`^` を付けない）。

- `frontend/scripts/gen_problems.cjs` が result_json を生成する際の SQLite 実行
- `frontend/src/hooks/useSqlJs.ts` の `import type { Database }`（型のみ。実体は `@types/sql.js`）

CI は `npm ci`（lock 完全一致）でインストールするため、生成側の版が勝手に上がることはありません。
なお **vendor のバイナリ版と `package.json` の版がズレると採点結果がズレ得る**ため、
両者は常に一致させること。この一致は `frontend/scripts/check_sqljs_version.cjs`
（`npm run check:sqljs`）が検証し、CIの test ジョブで実行される。
上記「参考ハッシュ」の照合も同スクリプトが行うため、**ハッシュ値を書き換えるときは
必ず実ファイルを差し替えた上で更新すること**（記録だけ直すとチェックが無意味になる）。

## 更新手順

バージョンを上げる場合は、パスにバージョンを含む新ディレクトリ（例 `../1.15.0/`）を作成し、
`index.html` の `<script src>` と `src/hooks/useSqlJs.ts` の `locateFile`、`.github/workflows/ci.yml`
のアップロードパスを合わせて更新すること（immutable キャッシュのため古いパスは再利用しない）。

手順（`npm run check:sqljs` が緑になるまで）:

1. 新ディレクトリに新版の `sql-wasm.js` / `sql-wasm.wasm` / `LICENSE` / `AUTHORS` を置く
2. 本ファイル（NOTICE.md）を新ディレクトリにコピーし、見出しの版と「参考ハッシュ」を更新する
3. 古いディレクトリを削除する（チェックスクリプトは版ディレクトリが1つであることを要求する）
4. `package.json` の `sql.js` を同じ版に厳密固定して `npm install`
5. `index.html` / `src/hooks/useSqlJs.ts` / `.github/workflows/ci.yml` のパスを更新
6. `npm run check:sqljs` で6箇所の版一致とハッシュを確認
7. `npm run gen` で期待結果(result_json)を新版で作り直す（版に依存するため必須）
8. `cd ../backend && go test ./...`（testdata と版の整合をGo側でも確認）
