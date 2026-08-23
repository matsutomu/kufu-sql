package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/matsutomu/kufu-sql/backend/internal/repository"
	"github.com/matsutomu/kufu-sql/backend/internal/usecase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// order_sensitive が repository → handler → usecase まで届いているかの配線テスト。
//
// usecase.JudgeUsecase は具象型で注入されているためスパイを差し込めない。
// 代わりに「期待結果と行順だけが違う回答」を投げ、HTTPレスポンスの is_correct で
// どちらの値が Judge に渡ったかを判別する。
//   - false が渡れば行順を無視して比較するので正解
//   - true が渡れば位置比較になるので不正解
// 途中のどこかでフラグが落ちて false 固定/true 固定になれば、どちらかのテストが落ちる。

const (
	// 期待結果（DBの expected_results.result_json に入っている値）
	wiringExpectedJSON = `[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}]`
	// 上と同じ内容で行順だけ逆にした回答
	wiringReversedBody = `{"problem_id":1,"result_rows":[{"id":"2","name":"Bob"},{"id":"1","name":"Alice"}]}`
	wiringHint         = "ORDER BY を使います"
)

// newWiringHandler は order_sensitive に指定値を返すDBを繋いだ JudgeHandler を組み立てる。
func newWiringHandler(t *testing.T, orderSensitive bool) (*JudgeHandler, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)

	// GetProblemDetail が投げる3本のクエリ（problems / schemas / expected_results）
	mock.ExpectQuery("SELECT id, category_id").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "category_id", "title", "description",
			"difficulty", "hint", "sort_order", "created_at", "sql_template", "blanks",
		}).AddRow(1, 1, "題名", "説明", "easy", wiringHint, 1, time.Now(), nil, nil),
	)
	mock.ExpectQuery("SELECT id, problem_id, ddl").WillReturnRows(
		sqlmock.NewRows([]string{"id", "problem_id", "ddl", "seed_data"}).
			AddRow(1, 1, "CREATE TABLE t (id INTEGER)", "INSERT INTO t VALUES (1)"),
	)
	mock.ExpectQuery("SELECT id, problem_id, answer_sql").WillReturnRows(
		sqlmock.NewRows([]string{"id", "problem_id", "answer_sql", "result_json", "order_sensitive"}).
			AddRow(1, 1, "SELECT id, name FROM t", wiringExpectedJSON, orderSensitive),
	)

	h := NewJudgeHandler(
		repository.NewProblemRepository(db),
		repository.NewProgressRepository(db),
		usecase.NewJudgeUsecase(),
	)
	return h, db, mock
}

// postJudge は /api/judge を叩いてレスポンスを返す。
// session_id は付けない（付けると progress の UPDATE/INSERT まで走り、配線の検証と関係ない）。
func postJudge(t *testing.T, h *JudgeHandler, body string) (*httptest.ResponseRecorder, usecase.JudgeResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/judge", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	var res usecase.JudgeResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res), "レスポンスがJSONではありません: %s", rec.Body.String())
	return rec, res
}

// DBが order_sensitive=false を返したら、Judge にも false が渡る。
// （行順を変えた回答が正解になるのは false が届いているときだけ）
func TestJudgeHandler_OrderInsensitiveFlagReachesUsecase(t *testing.T) {
	h, db, mock := newWiringHandler(t, false)
	defer db.Close()

	rec, res := postJudge(t, h, wiringReversedBody)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, res.IsCorrect, "order_sensitive=false が Judge に届いていません（%s）", res.Message)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// 対の確認: DBが order_sensitive=true を返したら true が渡る。
// これが無いと「どこかで false 固定になっている」場合に上のテストだけ通ってしまう。
func TestJudgeHandler_OrderSensitiveFlagReachesUsecase(t *testing.T) {
	h, db, mock := newWiringHandler(t, true)
	defer db.Close()

	rec, res := postJudge(t, h, wiringReversedBody)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, res.IsCorrect, "order_sensitive=true が Judge に届いていません（行順が採点されていない）")
	// 不正解時は hint も返る。DBの problems.hint が usecase まで渡っていることの確認。
	assert.Equal(t, wiringHint, res.Hint)
	assert.NoError(t, mock.ExpectationsWereMet())
}
