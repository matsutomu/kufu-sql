package usecase

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testdata/all.json は frontend/scripts/gen_problems.cjs が出力する（frontend で npm run gen）。
// 中身はDBに入る値そのもの（answer_sql / result_json / order_sensitive）で、
// ここでは「本番と同じデータで採点が期待どおり動くか」と
// 「testdata が生成元とずれていないか」の両方を検証する。
//
// 注意: このテストは frontend/ と backend/migrations/ を参照する。
// backend だけを切り出した環境では動かない（リポジトリ全体をチェックアウトして実行する）。
const (
	testdataPath         = "testdata/all.json"
	expectedProblemCount = 70 // 問題を増やしたらここも更新する（件数の欠落を検知するため固定値にしている）
)

type problemFixture struct {
	ID             int    `json:"id"`
	Title          string `json:"title"`
	AnswerSQL      string `json:"answer_sql"`
	OrderSensitive bool   `json:"order_sensitive"`
	ResultJSON     string `json:"result_json"`
}

type testdataFile struct {
	Generator struct {
		Script string `json:"script"`
		// result_json を生成した sql.js の版（npm / node_modules の実体）
		SQLJSVersion string `json:"sqljs_version"`
		// ブラウザが実際に読み込む sql.js の版（public/vendor/sql.js/ のディレクトリ名）
		VendorSQLJSVersion string `json:"vendor_sqljs_version"`
		// 生成元ファイル（リポジトリルート相対）→ SHA-256
		SourceSHA256 map[string]string `json:"source_sha256"`
	} `json:"generator"`
	Problems []problemFixture `json:"problems"`
}

func loadTestdata(t *testing.T) testdataFile {
	t.Helper()
	b, err := os.ReadFile(testdataPath)
	require.NoError(t, err, "%s が読めません。frontend で npm run gen を実行してください", testdataPath)
	var doc testdataFile
	require.NoError(t, json.Unmarshal(b, &doc), "%s のJSONが壊れています", testdataPath)
	require.NotEmpty(t, doc.Problems)
	return doc
}

// rowsOf は result_json を採点に渡せる形（JudgeRequest.ResultRows と同じ型）へ展開する。
func rowsOf(t *testing.T, p problemFixture) []map[string]any {
	t.Helper()
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(p.ResultJSON), &rows), "Lv.%d: result_json がパースできません", p.ID)
	return rows
}

func reverseRows(rows []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		out = append(out, rows[i])
	}
	return out
}

// sameSequence は2つの行列が「同じ並び」かを判定する（行反転が実質的に無変化かの確認用）。
// map のキー順は json.Marshal が昇順に揃えるため、比較は決定的。
func sameSequence(t *testing.T, a, b []map[string]any) bool {
	t.Helper()
	ja, err := json.Marshal(a)
	require.NoError(t, err)
	jb, err := json.Marshal(b)
	require.NoError(t, err)
	return string(ja) == string(jb)
}

// containsOrderBy は answer_sql に ORDER BY が現れるかの単純判定。
// hasTopLevelOrderBy（frontend/scripts/lib/sql-order.cjs）のGo再実装ではない。
// 2つの実装を持つとずれるため、ここは部分文字列だけを見る。
// 両者が食い違う問題（OVER (ORDER BY ...) だけを持つ等）が入ったときは
// gen_problems.cjs の assertOrderBySubstringAgreesWithTopLevel が生成時に止める。
func containsOrderBy(sql string) bool {
	return strings.Contains(strings.ToUpper(sql), "ORDER BY")
}

// testdata 自体の整合性（件数・ID重複・必須項目）。
func TestTestdata_Shape(t *testing.T) {
	doc := loadTestdata(t)
	assert.Len(t, doc.Problems, expectedProblemCount, "問題数が %d 件ではありません。問題を増減したなら定数も更新すること", expectedProblemCount)

	seen := make(map[int]bool, len(doc.Problems))
	for _, p := range doc.Problems {
		assert.False(t, seen[p.ID], "Lv.%d: IDが重複しています", p.ID)
		seen[p.ID] = true
		assert.NotEmpty(t, p.AnswerSQL, "Lv.%d: answer_sql が空です", p.ID)
		assert.NotEmpty(t, p.ResultJSON, "Lv.%d: result_json が空です", p.ID)
		assert.NotEmpty(t, rowsOf(t, p), "Lv.%d: result_json が0行です", p.ID)
	}
}

// 全70問について、正解SQLの実行結果そのものを回答として渡したら正解になる。
// 採点ロジックの変更が「本番の全問題を落とす」事態を検知する番人。
func TestTestdata_ExpectedResultIsCorrect(t *testing.T) {
	u := NewJudgeUsecase()
	for _, p := range loadTestdata(t).Problems {
		req := JudgeRequest{ProblemID: p.ID, ResultRows: rowsOf(t, p)}
		res := u.Judge(req, p.ResultJSON, "ヒント", p.OrderSensitive)
		assert.True(t, res.IsCorrect, "Lv.%d %s: 期待結果そのものが不正解になりました（%s）", p.ID, p.Title, res.Message)
	}
}

// order_sensitive=false の問題は、行を反転しても正解になる。
// （利用者が ORDER BY を付けて行順が変わっても弾かれない、という本番の性質そのもの）
func TestTestdata_OrderInsensitive_ReversedIsCorrect(t *testing.T) {
	u := NewJudgeUsecase()
	meaningful := 0 // 反転が実際に並びを変えた問題数
	for _, p := range loadTestdata(t).Problems {
		if p.OrderSensitive {
			continue
		}
		rows := rowsOf(t, p)
		reversed := reverseRows(rows)
		if !sameSequence(t, rows, reversed) {
			meaningful++
		}
		req := JudgeRequest{ProblemID: p.ID, ResultRows: reversed}
		res := u.Judge(req, p.ResultJSON, "ヒント", false)
		assert.True(t, res.IsCorrect, "Lv.%d %s: 行反転で不正解になりました（%s）", p.ID, p.Title, res.Message)
	}
	// 1行だけの集計問題では反転が無変化になるため、検証が空回りしていないことを確かめる。
	assert.Greater(t, meaningful, 0, "行反転で並びが変わる order_sensitive=false の問題が1問もありません（検証が無意味になっています）")
}

// 対になる確認: order_sensitive=true の問題は、行を反転したら不正解になる。
// 行順の厳密採点が効いていることを本番データで確かめる。
func TestTestdata_OrderSensitive_ReversedIsWrong(t *testing.T) {
	u := NewJudgeUsecase()
	checked := 0
	for _, p := range loadTestdata(t).Problems {
		if !p.OrderSensitive {
			continue
		}
		rows := rowsOf(t, p)
		reversed := reverseRows(rows)
		if sameSequence(t, rows, reversed) {
			continue // 1行・または反転しても同じ並びになる結果は判定できない
		}
		checked++
		req := JudgeRequest{ProblemID: p.ID, ResultRows: reversed}
		res := u.Judge(req, p.ResultJSON, "ヒント", true)
		assert.False(t, res.IsCorrect, "Lv.%d %s: 行反転しても正解になりました（行順が採点されていません）", p.ID, p.Title)
	}
	assert.Greater(t, checked, 0, "行順を検証できる order_sensitive=true の問題が1問もありません")
}

// testdata の order_sensitive が answer_sql の実際の内容と整合しているか。
// answer_sql に手を入れたのに testdata を再生成せず放置した場合に落ちる。
func TestTestdata_OrderSensitiveMatchesAnswerSQL(t *testing.T) {
	for _, p := range loadTestdata(t).Problems {
		assert.Equal(t, containsOrderBy(p.AnswerSQL), p.OrderSensitive,
			"Lv.%d %s: order_sensitive=%v だが answer_sql の ORDER BY 有無と食い違います。frontend で npm run gen を実行してください\n%s",
			p.ID, p.Title, p.OrderSensitive, p.AnswerSQL)
	}
}

// 本番の採点で実際に使われるのはDBの値なので、testdata が
// migrations/005_set_order_sensitive.sql と同じ集合を指しているかを照合する。
func TestTestdata_MatchesMigration005(t *testing.T) {
	fromTestdata := map[int]bool{}
	for _, p := range loadTestdata(t).Problems {
		if !p.OrderSensitive {
			fromTestdata[p.ID] = true
		}
	}
	fromMigration := orderInsensitiveIDsFromMigration(t)
	assert.Equal(t, sortedKeys(fromTestdata), sortedKeys(fromMigration),
		"testdata と 005_set_order_sensitive.sql の order_sensitive=false 集合が一致しません")
}

// 005 の UPDATE 文から order_sensitive=false にするIDを取り出す。
// 生成された固定書式（... problem_id IN (1, 2, ...);）だけを相手にするため、正規表現は使わない。
func orderInsensitiveIDsFromMigration(t *testing.T) map[int]bool {
	t.Helper()
	const marker = "SET order_sensitive = false WHERE problem_id IN ("
	b, err := os.ReadFile(filepath.Join("..", "..", "migrations", "005_set_order_sensitive.sql"))
	require.NoError(t, err)

	_, after, found := strings.Cut(string(b), marker)
	require.True(t, found, "005_set_order_sensitive.sql に想定のUPDATE文（%q）が見つかりません", marker)
	list, _, found := strings.Cut(after, ")")
	require.True(t, found, "005_set_order_sensitive.sql のID列挙が閉じていません")

	ids := map[int]bool{}
	for _, s := range strings.Split(list, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(s))
		require.NoError(t, err, "005_set_order_sensitive.sql のID列挙をパースできません: %q", s)
		ids[id] = true
	}
	return ids
}

func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// 生成物（testdata と 002/004/005）が生成スクリプトの現状と同期しているかを、
// sql.js を動かさずに検知する。生成元のハッシュが変わっていれば再生成漏れ。
// これは「スクリプトを直したのに生成物を作り直していない」ことの検知であり、
// 生成物の内容がバイト単位で再現することの保証ではない（それには実際の再実行が必要）。
func TestTestdata_GeneratorSourcesUnchanged(t *testing.T) {
	doc := loadTestdata(t)
	require.NotEmpty(t, doc.Generator.SourceSHA256, "generator.source_sha256 がありません")

	repoRoot := filepath.Join("..", "..", "..")
	for rel, want := range doc.Generator.SourceSHA256 {
		b, err := os.ReadFile(filepath.Join(repoRoot, rel))
		require.NoError(t, err, "%s が読めません", rel)
		sum := sha256.Sum256(b)
		assert.Equal(t, want, hex.EncodeToString(sum[:]),
			"%s が変更されていますが生成物が再生成されていません。frontend で npm run gen を実行してコミットしてください", rel)
	}
}

// result_json を生成した sql.js の版が、フロントが使う宣言（frontend/package.json）と一致しているか。
// 版が動くと SQLite の挙動差で期待結果が変わり得るため、ズレたまま放置されないようにする。
func TestTestdata_SqlJsVersionMatchesPackageJSON(t *testing.T) {
	doc := loadTestdata(t)
	require.NotEmpty(t, doc.Generator.SQLJSVersion)

	b, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "package.json"))
	require.NoError(t, err)
	var pkg struct {
		DevDependencies map[string]string `json:"devDependencies"`
	}
	require.NoError(t, json.Unmarshal(b, &pkg))

	spec := pkg.DevDependencies["sql.js"]
	require.NotEmpty(t, spec, "frontend/package.json に sql.js の宣言がありません")
	// 期待結果の再現性のため sql.js は厳密固定にする（^ や ~ は許さない）。
	assert.Equal(t, doc.Generator.SQLJSVersion, spec,
		"testdata を生成した sql.js の版と frontend/package.json の宣言が一致しません（版は厳密固定にすること）")
}

// 期待結果を生成した sql.js（npm）の版と、ブラウザが実際に読み込む版
// （public/vendor/sql.js/ のディレクトリ名）が一致しているか。
//
// この2つは別系統で管理されており、実際に「1.14.1 で result_json を作り、
// cdnjs の 1.10.2 で実行していた」というズレが本番に存在していた。
// 生成時にも gen_problems.cjs の assertSqlJsVersionsMatch が同じ照合をするが、
// ここでは成果物（all.json）自体が両者の一致を証明している状態を保つ。
//
// 現在のツリー上の版文字列が5箇所（index.html / useSqlJs.ts / ci.yml /
// package.json / vendorディレクトリ名）で揃っているかは #5 のスクリプトの担当。
// このテストは package.json 経由でツリーに繋がっているため（上のテスト）、
// vendorディレクトリを直接読み直すことはしない（二重管理を避ける）。
func TestTestdata_SqlJsVersionMatchesVendor(t *testing.T) {
	doc := loadTestdata(t)
	require.NotEmpty(t, doc.Generator.VendorSQLJSVersion, "generator.vendor_sqljs_version がありません")
	assert.Equal(t, doc.Generator.SQLJSVersion, doc.Generator.VendorSQLJSVersion,
		"result_json を生成した sql.js の版と、ブラウザが読み込む vendor の版が一致しません")
}
