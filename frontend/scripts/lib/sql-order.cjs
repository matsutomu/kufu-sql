/**
 * 正解SQLの行順依存判定。
 * gen_problems.cjs から order_sensitive の決定に使う。
 * 単体テスト（sql-order.test.cjs）から require できるよう独立モジュールにしている。
 */

// 括弧の深さ0（トップレベル）にある ORDER BY のみを検出する。
// OVER (ORDER BY ...) や CTE 内・サブクエリ内の ORDER BY は出力行順を決めないため除外する。
// 引用（'文字列リテラル'、"識別子"、`識別子`。いずれも同じ引用符の2連続がエスケープ）と
// -- / * * / コメントは走査対象から除く。引用の中身を読み飛ばさないと、
// 中に含まれる括弧を数えてしまい depth がずれる（= ORDER BY の見逃し・誤検出になる）。
// 角括弧の識別子（[col(x] / MSSQL互換）には未対応。エスケープ規則が上記と対称でないため
// 同じ処理には載らない。answer_sql に [ が現れたら gen_problems.cjs の
// 生成前バリデーションが検知して生成を止める。
function hasTopLevelOrderBy(sql) {
  let depth = 0, quote = null; // quote: 引用中なら閉じ文字（' " ` のいずれか）、引用外なら null
  for (let i = 0; i < sql.length; i++) {
    const c = sql[i];
    if (quote) {
      if (c === quote) {
        if (sql[i + 1] === quote) { i++; continue; } // '' / "" / `` はエスケープ
        quote = null;
      }
      continue;
    }
    if (c === "'" || c === '"' || c === "`") { quote = c; continue; }
    if (c === "-" && sql[i + 1] === "-") { while (i < sql.length && sql[i] !== "\n") i++; continue; }
    if (c === "/" && sql[i + 1] === "*") { i += 2; while (i < sql.length && !(sql[i] === "*" && sql[i + 1] === "/")) i++; i++; continue; }
    if (c === "(") { depth++; continue; }
    if (c === ")") { depth--; continue; }
    if (depth === 0 && (c === "o" || c === "O")) {
      const before = i === 0 ? " " : sql[i - 1];
      if (/\W/.test(before) && /^order\s+by\b/i.test(sql.slice(i))) return true;
    }
  }
  return false;
}

module.exports = { hasTopLevelOrderBy };
