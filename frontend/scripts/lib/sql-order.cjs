/**
 * 正解SQLの行順依存判定。
 * gen_problems.cjs から order_sensitive の決定に使う。
 * 単体テスト（sql-order.test.cjs）から require できるよう独立モジュールにしている。
 */

// 括弧の深さ0（トップレベル）にある ORDER BY のみを検出する。
// OVER (ORDER BY ...) や CTE 内・サブクエリ内の ORDER BY は出力行順を決めないため除外する。
// 文字列リテラル（'...'、''はエスケープ）と -- / * * / コメントは走査対象から除く。
function hasTopLevelOrderBy(sql) {
  let depth = 0, inStr = false;
  for (let i = 0; i < sql.length; i++) {
    const c = sql[i];
    if (inStr) {
      if (c === "'") {
        if (sql[i + 1] === "'") { i++; continue; } // '' はエスケープ
        inStr = false;
      }
      continue;
    }
    if (c === "'") { inStr = true; continue; }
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
