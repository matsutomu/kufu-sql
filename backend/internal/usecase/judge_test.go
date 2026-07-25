package usecase

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestJudge_Correct(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID: 1,
		ResultRows: []map[string]any{
			{"id": "1", "name": "Alice"},
			{"id": "2", "name": "Bob"},
		},
	}
	expected := `[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
	assert.Equal(t, "正解です！", res.Message)
}

// 小文字で書いた集計関数（count(*)など）でもカラム名を区別せず正解になる
func TestJudge_CaseInsensitiveColumn(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  9,
		ResultRows: []map[string]any{{"count(*)": "3"}},
	}
	expected := `[{"COUNT(*)":"3"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// AVGなどの期待値 "410000.0" と実行結果 "410000" を同一視する
func TestJudge_NumericNormalization(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  11,
		ResultRows: []map[string]any{{"AVG(salary)": "410000"}},
	}
	expected := `[{"AVG(salary)":"410000.0"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// COUNT(id) など期待と異なる列名でも、値が一致していれば正解になる
func TestJudge_DifferentAggregateColumn(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID: 14,
		ResultRows: []map[string]any{
			{"department": "営業", "COUNT(id)": "2"},
			{"department": "開発", "COUNT(ID)": "1"},
		},
	}
	expected := `[{"department":"営業","COUNT(*)":"2"},{"department":"開発","COUNT(*)":"1"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// 列名が異なり、かつ値も一致しない場合は不正解のまま
func TestJudge_DifferentColumnWrongValue(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  14,
		ResultRows: []map[string]any{{"department": "営業", "COUNT(id)": "5"}},
	}
	expected := `[{"department":"営業","COUNT(*)":"2"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
	assert.Contains(t, res.Message, "値が異なります")
}

// 回帰: ORDER BY 未指定の問題（order_sensitive=false）は、利用者が ORDER BY を付けて
// 行順が変わっても正解になる（従来は位置比較で誤って不正解になっていた）。
func TestJudge_OrderInsensitive_ReorderedIsCorrect(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID: 1,
		ResultRows: []map[string]any{
			{"id": "2", "name": "Bob"},
			{"id": "1", "name": "Alice"},
		},
	}
	expected := `[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}]`
	res := u.Judge(req, expected, "ヒント", false)
	assert.True(t, res.IsCorrect)
}

// 回帰: ORDER BY 指定あり（order_sensitive=true）の問題は、行順を変えたら不正解のまま。
func TestJudge_OrderSensitive_ReorderedIsWrong(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID: 6,
		ResultRows: []map[string]any{
			{"id": "2", "name": "Bob"},
			{"id": "1", "name": "Alice"},
		},
	}
	expected := `[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
}

func TestJudge_WrongRowCount(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  1,
		ResultRows: []map[string]any{{"id": "1", "name": "Alice"}},
	}
	expected := `[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
	assert.Contains(t, res.Message, "行数が違います")
}

func TestJudge_WrongValue(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  1,
		ResultRows: []map[string]any{{"id": "1", "name": "Wrong"}},
	}
	expected := `[{"id":"1","name":"Alice"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
	assert.Contains(t, res.Message, "値が異なります")
}

// 番人（常に緑であるべき）: 集計値の "1.5" と "1.50" は一致する。
// commit #3 で normalizeValue を数値正規化が効かない方向へ変えてしまった場合に、これが落ちて気づける。
func TestJudge_NumericNormalization_Guardian(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  11,
		ResultRows: []map[string]any{{"avg": "1.5"}},
	}
	expected := `[{"avg":"1.50"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// sortRowsCanonical のキー衝突確認: 重複行を含む order_sensitive=false の結果でも、
// 並べ替えて正しく正解判定される（同一キーが複数あっても多重集合として一致する）。
func TestJudge_OrderInsensitive_DuplicateRows(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID: 2,
		ResultRows: []map[string]any{
			{"industry": "金融"},
			{"industry": "IT"},
			{"industry": "IT"},
		},
	}
	expected := `[{"industry":"IT"},{"industry":"IT"},{"industry":"金融"}]`
	res := u.Judge(req, expected, "ヒント", false)
	assert.True(t, res.IsCorrect)
}

// 【commit #2 で緑化】列名が一致せず値がスワップしている場合は不正解であるべき。
// 現状は列名不一致時の救済（値の多重集合比較）により誤って正解になる（偽陽性）ため、いまは失敗する。
func TestJudge_ColumnSwap_IsWrong(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  15,
		ResultRows: []map[string]any{{"a": "99", "b": "10"}},
	}
	expected := `[{"min_v":"10","max_v":"99"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
}

// 救済維持: 名前不一致が1列だけ（COUNT(*) vs COUNT(id)）なら引き続き正解になる。
func TestJudge_AliasRescue_OneColumn_StillCorrect(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  11,
		ResultRows: []map[string]any{{"count(id)": "3"}},
	}
	expected := `[{"COUNT(*)":"3"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// 3列で1列だけ名前が違う場合: 残り2列が名前一致すれば U=L=1 となり救済が働く（正解）。
// 判定基準が「総列数」ではなく「名前不一致の列数」であることを確認する。
func TestJudge_ThreeColumns_OneNameDiffers(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  16,
		ResultRows: []map[string]any{{"department": "営業", "region": "東", "count(id)": "2"}},
	}
	expected := `[{"department":"営業","region":"東","COUNT(*)":"2"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// 【commit #3 で緑化】先頭ゼロの識別子は数値化せず、"0012" と "12" は不一致であるべき。
func TestJudge_LeadingZeroNotNumericized(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{
		ProblemID:  1,
		ResultRows: []map[string]any{{"code": "12"}},
	}
	expected := `[{"code":"0012"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.False(t, res.IsCorrect)
}

// normalizeValue のガード境界。数値化する/しないを直接検証する。
func TestNormalizeValue_Guards(t *testing.T) {
	cases := []struct {
		in, want string
		desc     string
	}{
		{"1.50", "1.5", "小数の表記ゆれは数値化（番人と同じ性質）"},
		{"0.50", "0.5", "先頭ゼロでも小数なので数値化"},
		{"0.5", "0.5", "小数は数値化"},
		{"0", "0", "1桁の0はガード対象外＝数値化"},
		{"0012", "0012", "先頭ゼロの整数列は数値化しない"},
		{"-0012", "-0012", "符号付き先頭ゼロも数値化しない"},
		{"12", "12", "先頭ゼロでない整数は数値化（識別値）"},
		{"999999999999999", "999999999999999", "15桁は数値化（2^53未満で精度維持）"},
		{"9007199254740993", "9007199254740993", "16桁は数値化しない（float64で潰れるのを防ぐ）"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, normalizeValue(c.in), c.desc)
	}
	// 15桁は数値化されることを、表記ゆれ吸収で確認（"…345.0" → "…345"）
	assert.Equal(t, "123456789012345", normalizeValue("123456789012345.0"), "15桁小数は数値化される")
	// 16桁の精度潰れが起きないことを確認（潰れれば ...992 と等しくなってしまう）
	assert.NotEqual(t, normalizeValue("9007199254740992"), normalizeValue("9007199254740993"), "16桁の別IDは区別される")
}

// "0.5" と "0.50" は一致する（先頭ゼロだが小数なので数値化される）
func TestJudge_LeadingZeroDecimalStillMatches(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{ProblemID: 46, ResultRows: []map[string]any{{"rate": "0.5"}}}
	expected := `[{"rate":"0.50"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}

// "0012" と "0012" は同一文字列として一致する
func TestJudge_SameLeadingZeroStringMatches(t *testing.T) {
	u := NewJudgeUsecase()
	req := JudgeRequest{ProblemID: 1, ResultRows: []map[string]any{{"code": "0012"}}}
	expected := `[{"code":"0012"}]`
	res := u.Judge(req, expected, "ヒント", true)
	assert.True(t, res.IsCorrect)
}
