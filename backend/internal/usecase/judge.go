package usecase

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type JudgeRequest struct {
	ProblemID  int              `json:"problem_id"`
	SessionID  string           `json:"session_id"`
	ResultRows []map[string]any `json:"result_rows"`
	// AnswerMode は "pc" または "mobile"。どちらのUIで回答したかのログ用（採点には使わない）
	AnswerMode string `json:"answer_mode,omitempty"`
}

type JudgeResponse struct {
	IsCorrect bool   `json:"is_correct"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
}

type JudgeUsecase struct{}

func NewJudgeUsecase() *JudgeUsecase {
	return &JudgeUsecase{}
}

// normalizeValue は値を比較用の文字列へ正規化する。
// 数値は "410000.0" と "410000" のような表記ゆれを同一視する。
func normalizeValue(v any) string {
	s := fmt.Sprintf("%v", v)
	if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return s
}

// sortRowsCanonical は行順非依存の採点用に、行を決定的な順序へ並べ替える。
// 各セルを「小文字化した列名 \x1e 正規化値」に畳んでから列名でソートし、
// 列と値の対応を保ったまま行キーを作る（値だけを並べると列対応が失われるため）。
func sortRowsCanonical(rows []map[string]any) []map[string]any {
	out := append([]map[string]any(nil), rows...)
	key := func(r map[string]any) string {
		parts := make([]string, 0, len(r))
		for k, v := range r {
			parts = append(parts, strings.ToLower(k)+"\x1e"+normalizeValue(v))
		}
		slices.Sort(parts)
		return strings.Join(parts, "\x1d")
	}
	slices.SortFunc(out, func(a, b map[string]any) int { return strings.Compare(key(a), key(b)) })
	return out
}

func (u *JudgeUsecase) Judge(req JudgeRequest, expectedJSON string, hint string, orderSensitive bool) JudgeResponse {
	var expected []map[string]any
	if err := json.Unmarshal([]byte(expectedJSON), &expected); err != nil {
		return JudgeResponse{IsCorrect: false, Message: "採点エラーが発生しました"}
	}

	if len(req.ResultRows) != len(expected) {
		return JudgeResponse{
			IsCorrect: false,
			Message:   fmt.Sprintf("行数が違います（期待: %d行、実際: %d行）", len(expected), len(req.ResultRows)),
			Hint:      hint,
		}
	}

	// 正解SQLがトップレベル ORDER BY を持たない問題は行順を採点に含めない。
	// 期待・実際の双方を同じ規則で並べ替えてから位置比較する。
	actual := req.ResultRows
	if !orderSensitive {
		expected = sortRowsCanonical(expected)
		actual = sortRowsCanonical(actual)
	}

	for i, expRow := range expected {
		actRow := actual[i]

		// カラム名は大文字・小文字を区別せずに照合する
		actByLower := make(map[string]any, len(actRow))
		for k, v := range actRow {
			actByLower[strings.ToLower(k)] = v
		}

		consumed := make(map[string]bool, len(actRow))
		var unmatchedKeys []string
		var unmatchedVals []string
		for key, expVal := range expRow {
			lower := strings.ToLower(key)
			actVal, ok := actByLower[lower]
			if !ok {
				// COUNT(*) と COUNT(id) のように列名が一致しない場合は後で値同士を照合する
				unmatchedKeys = append(unmatchedKeys, key)
				unmatchedVals = append(unmatchedVals, normalizeValue(expVal))
				continue
			}
			consumed[lower] = true
			if normalizeValue(expVal) != normalizeValue(actVal) {
				return JudgeResponse{
					IsCorrect: false,
					Message:   fmt.Sprintf("値が異なります（カラム: %s）", key),
					Hint:      hint,
				}
			}
		}

		if len(unmatchedKeys) > 0 {
			var leftover []string
			for k, v := range actByLower {
				if !consumed[k] {
					leftover = append(leftover, normalizeValue(v))
				}
			}
			// 折衷案: 救済（名前で対応が取れない列を値だけで照合する）は、
			// 期待側・実結果側とも名前不一致がちょうど1列のときに限る。
			// COUNT(*) と COUNT(id) のようなエイリアス差1列は引き続き吸収しつつ、
			// 2列以上が絡む場合は列と値の対応が定まらず値スワップを見逃す（偽陽性）ため不正解にする。
			if len(unmatchedKeys) != 1 || len(leftover) != 1 || unmatchedVals[0] != leftover[0] {
				return JudgeResponse{
					IsCorrect: false,
					Message:   fmt.Sprintf("値が異なります（カラム: %s）", strings.Join(unmatchedKeys, ", ")),
					Hint:      hint,
				}
			}
		}
	}

	return JudgeResponse{IsCorrect: true, Message: "正解です！"}
}
