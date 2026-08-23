/**
 * hasTopLevelOrderBy の単体テスト。
 * 実行: node --test scripts/   （Node標準テストランナー。追加依存なし）
 */
const { test } = require("node:test");
const assert = require("node:assert/strict");
const { hasTopLevelOrderBy } = require("./sql-order.cjs");

// [説明, SQL, 期待値] の表。期待値 true = トップレベル ORDER BY あり = 行順を厳密採点する。
const CASES = [
  [
    "トップレベル ORDER BY あり",
    "SELECT id, name FROM customers ORDER BY id;",
    true,
  ],
  [
    "OVER (ORDER BY ...) のみ（ウィンドウ関数の並びは出力行順を決めない）",
    "SELECT name, ROW_NUMBER() OVER (ORDER BY amount DESC) AS rn FROM sales;",
    false,
  ],
  [
    "CTE 内の ORDER BY のみ",
    "WITH ranked AS (SELECT id FROM sales ORDER BY amount DESC) SELECT * FROM ranked;",
    false,
  ],
  [
    "サブクエリ内の ORDER BY のみ",
    "SELECT * FROM (SELECT id FROM sales ORDER BY amount) AS t;",
    false,
  ],
  [
    "文字列リテラル内の 'order by'",
    "SELECT * FROM logs WHERE message = 'order by';",
    false,
  ],
  [
    "行コメント内の -- order by",
    "SELECT id FROM customers -- order by id\nWHERE id > 1;",
    false,
  ],
  [
    "ブロックコメント内の order by",
    "SELECT id FROM customers /* order by id */ WHERE id > 1;",
    false,
  ],
  [
    "大文字小文字混在（Order By）",
    "SELECT id FROM customers Order By id;",
    true,
  ],
  [
    "空白複数・改行を挟む ORDER  BY",
    "SELECT id\nFROM customers\nORDER\n  BY id DESC;",
    true,
  ],
  [
    "ORDER BY が全く無い",
    "SELECT COUNT(*) FROM customers;",
    false,
  ],
  [
    "UNION の後段にトップレベル ORDER BY",
    "SELECT id FROM a UNION SELECT id FROM b ORDER BY id;",
    true,
  ],
  [
    "括弧3階層の最内だけに ORDER BY（トップレベルではない）",
    "SELECT * FROM (SELECT * FROM (SELECT id FROM (SELECT id FROM t ORDER BY id) x) y) z;",
    false,
  ],
  [
    "深いネストの内側に ORDER BY があり、外側トップレベルにも ORDER BY",
    "SELECT * FROM (SELECT * FROM (SELECT id FROM t ORDER BY id) x) y ORDER BY id;",
    true,
  ],
  [
    "文字列リテラル内の開き括弧で深さ計算が狂わない",
    "SELECT id FROM customers WHERE name = 'A(B' ORDER BY id;",
    true,
  ],
  [
    "文字列リテラル内の閉じ括弧で深さ計算が狂わない（サブクエリ内 ORDER BY を誤検出しない）",
    "SELECT * FROM (SELECT id FROM t WHERE name = 'A)B' ORDER BY id) x;",
    false,
  ],
  [
    "エスケープされた単引用符（'')をまたぐ場合",
    "SELECT id FROM t WHERE name = 'O''Brien (Ltd' ORDER BY id;",
    true,
  ],
  [
    "識別子の一部の order（例: order_date 列）は ORDER BY と誤認しない",
    "SELECT order_date FROM orders;",
    false,
  ],
  [
    "ORDERBY のように区切りが無い場合は検出しない",
    "SELECT id FROM t WHERE col = 1;",
    false,
  ],
];

for (const [name, sql, expected] of CASES) {
  test(name, () => {
    assert.equal(hasTopLevelOrderBy(sql), expected);
  });
}

// 空文字・ORDER BY が文頭に来る（i === 0）ケースの境界確認
test("空文字列は false", () => {
  assert.equal(hasTopLevelOrderBy(""), false);
});

test("文字列の先頭が ORDER BY でも検出できる（i === 0 の境界）", () => {
  assert.equal(hasTopLevelOrderBy("ORDER BY id"), true);
});

// --- 二重引用符の識別子（単引用符と対称に読み飛ばす）-------------
test("二重引用符の識別子内の開き括弧で深さがずれない", () => {
  assert.equal(hasTopLevelOrderBy('SELECT "col(x" FROM t ORDER BY id;'), true);
});

test("二重引用符の識別子内の閉じ括弧で深さがずれない（サブクエリ内 ORDER BY を誤検出しない）", () => {
  assert.equal(hasTopLevelOrderBy('SELECT * FROM (SELECT "c)x" FROM t ORDER BY id) y;'), false);
});

test('二重引用符のエスケープ（""）をまたいでも深さがずれない', () => {
  assert.equal(hasTopLevelOrderBy('SELECT "col""x(" FROM t ORDER BY id;'), true);
});

test("二重引用符の識別子内の order by は ORDER BY と誤認しない", () => {
  assert.equal(hasTopLevelOrderBy('SELECT "order by" FROM t;'), false);
});

test("単引用符と二重引用符が入れ子に見えても混同しない", () => {
  assert.equal(hasTopLevelOrderBy(`SELECT "a'b(" FROM t WHERE x = 'c"d)' ORDER BY id;`), true);
});

// --- バッククォートの識別子（MySQL互換。SQLiteも受け付ける）------
test("バッククォート識別子内の開き括弧で深さがずれない", () => {
  assert.equal(hasTopLevelOrderBy("SELECT `col(x` FROM t ORDER BY id;"), true);
});

test("バッククォート識別子内の閉じ括弧で深さがずれない（サブクエリ内 ORDER BY を誤検出しない）", () => {
  assert.equal(hasTopLevelOrderBy("SELECT * FROM (SELECT `c)x` FROM t ORDER BY id) y;"), false);
});

test("バッククォートのエスケープ（``）をまたいでも深さがずれない", () => {
  assert.equal(hasTopLevelOrderBy("SELECT `col``x(` FROM t ORDER BY id;"), true);
});

test("バッククォート識別子内の order by は ORDER BY と誤認しない", () => {
  assert.equal(hasTopLevelOrderBy("SELECT `order by` FROM t;"), false);
});
