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
