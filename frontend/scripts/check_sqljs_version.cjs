/**
 * sql.js の版とバイナリの一致チェック（CIから実行。node標準機能のみで動くため npm ci 不要）
 *
 * 1) 版文字列が以下すべてで一致していること
 *    - frontend/package.json の devDependencies["sql.js"]（生成側。厳密固定であること）
 *    - frontend/public/vendor/sql.js/<版>/ のディレクトリ名（配信側の実体）
 *    - frontend/index.html の <script src>（ブラウザが読み込むローダー）
 *    - frontend/src/hooks/useSqlJs.ts の locateFile（ブラウザが読み込む wasm）
 *    - .github/workflows/ci.yml のアップロードパス（S3へ配る対象）
 *    - vendor/<版>/NOTICE.md の見出し（同梱物の記録）
 *
 * 2) vendor 配下2ファイルのハッシュが NOTICE.md に記録した値と一致していること
 *    版番号が揃っていても中身が同じである保証にはならないため、実体を照合する。
 *
 * 版を上げる手順そのものが「複数箇所を手で書き換える」作業なので、
 * 1箇所だけ古いまま残る事故（= 生成した期待結果と実行環境の版ズレ）を機械で塞ぐ。
 */
const path = require("path");
const fs = require("fs");
const crypto = require("crypto");

const REPO_ROOT = path.join(__dirname, "../..");

// vendor/sql.js/<版>/ という形のパスから版を取り出す
const VENDOR_PATH_RE = /vendor\/sql\.js\/([^/"'`\s)]+)\//g;

// NOTICE.md の「参考ハッシュ」に1行ずつ記録されている対象（ファイル名とハッシュが同じ行にある）
const HASH_TARGETS = [
  { file: "sql-wasm.js", algo: "sha384" },
  { file: "sql-wasm.wasm", algo: "sha384" },
];

const errors = [];
const lines = [];

function fail(msg) {
  errors.push(msg);
}

function read(relPath) {
  return fs.readFileSync(path.join(REPO_ROOT, relPath), "utf8");
}

// ファイル中に現れる vendor パスの版をすべて集める（重複は畳む）。
// 同一ファイル内で版が食い違う（一部だけ書き換えた）場合もここで検出する。
function versionsInFile(relPath) {
  const found = new Set();
  for (const m of read(relPath).matchAll(VENDOR_PATH_RE)) found.add(m[1]);
  if (found.size === 0) {
    fail(`${relPath}: vendor/sql.js/<版>/ の形のパスが1つも見つかりません（参照が消えた、または書式が変わった）`);
    return null;
  }
  if (found.size > 1) {
    fail(`${relPath}: 複数の版が混在しています（${[...found].join(", ")}）`);
    return null;
  }
  return [...found][0];
}

// --- 生成側（npm） ---
function npmVersion() {
  const pkg = JSON.parse(read("frontend/package.json"));
  const spec = pkg.devDependencies?.["sql.js"];
  if (!spec) {
    fail("frontend/package.json: devDependencies に sql.js がありません");
    return null;
  }
  // 期待結果の再現性のため範囲指定（^ ~ * 等）を許さない
  if (!/^\d+\.\d+\.\d+$/.test(spec)) {
    fail(`frontend/package.json: sql.js の版が厳密固定ではありません（"${spec}"）`);
    return null;
  }
  return spec;
}

// --- 配信側（vendor ディレクトリの実体） ---
function vendorVersion() {
  const rel = "frontend/public/vendor/sql.js";
  const dirs = fs
    .readdirSync(path.join(REPO_ROOT, rel), { withFileTypes: true })
    .filter((e) => e.isDirectory())
    .map((e) => e.name);
  if (dirs.length !== 1) {
    fail(`${rel}: バージョンディレクトリが1つではありません（${dirs.join(", ") || "なし"}）`);
    return null;
  }
  return dirs[0];
}

// --- NOTICE.md の見出し ---
// 見出しだけを見る。本文には更新手順の例（../1.15.0/）や npm の指定が出てくるため、
// ファイル全体を走査すると誤検知する。
function noticeHeadingVersion(vendorDir) {
  const rel = `frontend/public/vendor/sql.js/${vendorDir}/NOTICE.md`;
  const heading = read(rel).split("\n").find((l) => l.startsWith("# "));
  const m = heading?.match(/sql\.js\s+(\d+\.\d+\.\d+)/);
  if (!m) {
    fail(`${rel}: 見出しから版を読み取れません（"# … sql.js <版>" の形にしてください）`);
    return null;
  }
  return m[1];
}

// --- ハッシュ照合 ---
function checkHashes(vendorDir) {
  const noticeRel = `frontend/public/vendor/sql.js/${vendorDir}/NOTICE.md`;
  const notice = read(noticeRel);

  for (const { file, algo } of HASH_TARGETS) {
    // `sql-wasm.js` … `sha384-xxxx` のように、同じ行にファイル名とハッシュが並んでいる行を探す
    const line = notice
      .split("\n")
      .find((l) => l.includes(`\`${file}\``) && l.includes(`${algo}-`));
    if (!line) {
      fail(`${noticeRel}: ${file} の ${algo} の記録が見つかりません`);
      continue;
    }
    const m = line.match(new RegExp(`${algo}-([A-Za-z0-9+/=]+)`));
    if (!m) {
      fail(`${noticeRel}: ${file} の ${algo} 値を読み取れません`);
      continue;
    }
    const recorded = m[1];
    const buf = fs.readFileSync(path.join(REPO_ROOT, `frontend/public/vendor/sql.js/${vendorDir}/${file}`));
    const actual = crypto.createHash(algo).update(buf).digest("base64");
    if (recorded !== actual) {
      fail(
        `${file} の ${algo} が NOTICE.md の記録と一致しません（版番号は同じでも中身が違います）\n` +
          `    記録: ${algo}-${recorded}\n` +
          `    実体: ${algo}-${actual}`
      );
      continue;
    }
    lines.push(`  ${algo} OK  ${file}`);
  }

  // NOTICE.md には cdnjs 公開の SRI(sha512) も記録してある（取得元の同一性の証跡）。
  // こちらはファイル名とハッシュが別の行に分かれているため、記録側を解析するのではなく
  // 「実体から計算した値が NOTICE.md のどこかにそのまま書かれているか」を見る。
  const sriFile = "sql-wasm.js";
  if (notice.includes("sha512-")) {
    const buf = fs.readFileSync(path.join(REPO_ROOT, `frontend/public/vendor/sql.js/${vendorDir}/${sriFile}`));
    const actual = "sha512-" + crypto.createHash("sha512").update(buf).digest("base64");
    if (notice.includes(actual)) {
      lines.push(`  sha512 OK  ${sriFile}（cdnjs公開のSRIとして記録された値）`);
    } else {
      fail(
        `${noticeRel}: 記録されている sha512 が ${sriFile} の実体と一致しません\n` +
          `    実体: ${actual}`
      );
    }
  }
}

function main() {
  const vendor = vendorVersion();

  const sources = [
    ["frontend/package.json (devDependencies)", npmVersion()],
    ["frontend/public/vendor/sql.js/ (ディレクトリ名)", vendor],
    ["frontend/index.html (script src)", versionsInFile("frontend/index.html")],
    ["frontend/src/hooks/useSqlJs.ts (locateFile)", versionsInFile("frontend/src/hooks/useSqlJs.ts")],
    [".github/workflows/ci.yml (S3アップロードパス)", versionsInFile(".github/workflows/ci.yml")],
  ];
  if (vendor) sources.push([`vendor/${vendor}/NOTICE.md (見出し)`, noticeHeadingVersion(vendor)]);

  console.log("sql.js 版文字列:");
  for (const [label, version] of sources) {
    console.log(`  ${version ?? "(取得失敗)"}  ${label}`);
  }

  const versions = new Set(sources.map(([, v]) => v).filter(Boolean));
  if (versions.size > 1) {
    fail(`版文字列が一致していません（${[...versions].join(", ")}）。上の一覧で古いままの箇所を修正してください`);
  }

  if (vendor) {
    console.log("\nvendor バイナリのハッシュ:");
    checkHashes(vendor);
    for (const l of lines) console.log(l);
  }

  if (errors.length > 0) {
    console.error(`\n❌ sql.js の版チェックで ${errors.length} 件の問題が見つかりました:`);
    for (const e of errors) console.error(`  - ${e}`);
    console.error(
      `\n版を上げる手順は frontend/public/vendor/sql.js/*/NOTICE.md を参照してください。\n` +
        `期待結果(result_json)も版に依存するため、版を上げたら frontend で npm run gen も実行すること。`
    );
    process.exit(1);
  }
  console.log("\n✅ sql.js の版・ハッシュはすべて一致しています");
}

main();
