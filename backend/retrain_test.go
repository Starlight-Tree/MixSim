package main

// 予測モデルの学習し直し（docs/api.md「学習し直し」）。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// retrainEnv は、サンプルデータの DB とつないだ API。モデルも DB に置く。
// 偽の predictor は、強度の予測を、登録した強度の平均の合計だけ大きくする（どの版で予測したかが、値で分かる）。
type retrainEnv struct {
	measureEnv
	// 強度の誤差（%）。学習のたびに読む
	strengthErrorPct float64
	predictions      *predictionService
}

func newRetrainEnv(t *testing.T) *retrainEnv {
	t.Helper()
	url := newSeededDB(t)
	fake, client := newFakePredictor(t)
	pool := openTestPool(t, url)
	e := &retrainEnv{strengthErrorPct: 5.8}
	fake.respond["/train"] = func(body string) string {
		var sent struct{ Rows, Registered []TrainingRow }
		if err := json.Unmarshal([]byte(body), &sent); err != nil || len(sent.Rows) != 168 {
			t.Errorf("学習の本文 = %d 行, %v", len(sent.Rows), err)
		}
		added := 0.0
		for _, row := range sent.Registered {
			added += row.Strength
		}
		return fmt.Sprintf(`{"model":{"format":1,"mixes":[["真珠岩パーライト","普通ポルトランドセメント",5,55,20]],"ranges":%s,"added":%v},"scores":{
			"gravity":{"error":0.0087,"error_pct":1.62,"in_range_pct":94},"conductivity":{"error":0.0041,"error_pct":3.45,"in_range_pct":89.9},
			"strength":{"error":0.0923,"error_pct":%v,"in_range_pct":93.5}}}`, learnedRangesJSON, added, e.strengthErrorPct)
	}
	fake.respond["/predict"] = func(body string) string {
		var asked struct {
			Model struct{ Added float64 }
		}
		if err := json.Unmarshal([]byte(body), &asked); err != nil {
			t.Errorf("予測の本文: %v", err)
		}
		var rows []string
		for _, curing := range []string{"20℃ 水中", "20℃ 60%RH 気中"} {
			for _, age := range measuredAges {
				value := 1 + asked.Model.Added
				rows = append(rows, fmt.Sprintf(`{"curing":%q,"age_days":%d,"property":"strength","value":%v,"low":%v,"high":%v}`, curing, age, value, value-0.1, value+0.1),
					fmt.Sprintf(`{"curing":%q,"age_days":%d,"property":"gravity","value":0.43,"low":0.42,"high":0.44}`, curing, age),
					fmt.Sprintf(`{"curing":%q,"age_days":%d,"property":"conductivity","value":0.09,"low":0.08,"high":0.1}`, curing, age))
			}
		}
		return `{"out_of_range":[],"predictions":[` + strings.Join(rows, ",") + `]}`
	}
	e.predictions = newPredictionService(pgStore{pool: pool}, client, t.Logf)
	e.measureEnv = measureEnv{api: newFullServer(newCachedStore(pgStore{pool: pool}), fakeAuth{}, testRegistrants, t.Logf, nil, e.predictions), conn: connect(t, url), fake: fake}
	return e
}

func (e *retrainEnv) must(t *testing.T, want int, got *httptest.ResponseRecorder) string {
	t.Helper()
	if got.Code != want {
		t.Fatalf("状態 = %d %s, want %d", got.Code, got.Body, want)
	}
	return got.Body.String()
}

func (e *retrainEnv) retrain(t *testing.T) RetrainResult {
	t.Helper()
	return decodeJSON[RetrainResult](t, e.must(t, http.StatusCreated, e.send(http.MethodPost, "/api/prediction-models", "good", "")))
}

type modelList struct {
	Models  []PredictionVersion
	Pending int
}

func (e *retrainEnv) list(t *testing.T) modelList {
	t.Helper()
	return decodeJSON[modelList](t, e.must(t, http.StatusOK, e.send(http.MethodGet, "/api/prediction-models", "good", "")))
}

// strength は、POST /api/predictions の、使っている版の番号と、水中 7 日の強度。
func (e *retrainEnv) strength(t *testing.T) (version string, value float64) {
	t.Helper()
	result := decodeJSON[PredictionResult](t, e.must(t, http.StatusOK, postPrediction(e.api, validPrediction)))
	return result.Model.Version, result.Predictions[0].Value
}

func (e *retrainEnv) wantStrength(t *testing.T, when, version string, value float64) {
	t.Helper()
	if v, got := e.strength(t); v != version || got != value {
		t.Errorf("%s: 版 %s で %v, want 版 %s で %v", when, v, got, version, value)
	}
}

func (e *retrainEnv) savedPredictions(t *testing.T) (out []string) {
	t.Helper()
	rows, err := e.conn.Query(t.Context(), `
		SELECT model_id || ':' || mix_id || ':' || count(*) || ':' || string_agg(DISTINCT moisture_state, '/' ORDER BY moisture_state)
		FROM predictions GROUP BY model_id, mix_id ORDER BY model_id, mix_id`)
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func decodeJSON[T any](t *testing.T, text string) (out T) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("JSON を読めません: %v\n%s", err, text)
	}
	return out
}

func TestRetrainNeedsARegistrant(t *testing.T) {
	e := newRetrainEnv(t)
	for _, route := range [][2]string{{http.MethodGet, "/api/prediction-models"}, {http.MethodPost, "/api/prediction-models"}, {http.MethodPost, "/api/prediction-models/1/activate"}} {
		if got := e.send(route[0], route[1], "", ""); got.Code != http.StatusUnauthorized {
			t.Errorf("%v ログインなし = %d", route, got.Code)
		}
		if got := e.send(route[0], route[1], "stranger", ""); got.Code != http.StatusForbidden {
			t.Errorf("%v 許可のない人 = %d", route, got.Code)
		}
	}
	if len(e.fake.calls) != 0 {
		t.Errorf("predictor を呼んだ: %v", e.fake.calls)
	}
	api := newFullServer(newFixtureStore(t), fakeAuth{}, testRegistrants, t.Logf, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/api/prediction-models", nil)
	r.Header.Set("Authorization", "Bearer good")
	if got := serve(api, r); got.Code != http.StatusServiceUnavailable {
		t.Errorf("予測が未設定 = %d", got.Code)
	}
}

// 登録 → 学習し直す → 予測が変わる → 前の版に戻す → 取り消して学習し直すと、最初の版と同じ予測に戻る。
func TestRetrainRoundTrip(t *testing.T) {
	e := newRetrainEnv(t)
	if got := e.list(t); len(got.Models) != 1 || !got.Models[0].Active || got.Pending != 0 || got.Models[0].Description != "断熱コンクリートの架空の学習データ 42 配合で学習" {
		t.Fatalf("最初の一覧 = %+v", got)
	}
	if got := e.must(t, http.StatusConflict, e.send(http.MethodPost, "/api/prediction-models", "good", "")); !strings.Contains(got, `"code":"unchanged"`) {
		t.Errorf("登録がないときの学習し直し = %s", got)
	}

	// 1 つの配合に 2 回。普通コンクリート（id 5）への登録は、学習に入れない
	e.must(t, http.StatusCreated, e.register(t, perliteBody(1)))
	second := perliteBody(2)
	second["tests"] = []any{testOf(1, 28, 0.436, 0.094, 1.3), testOf(2, 7, 0.42, 0.088, 0.7)}
	e.must(t, http.StatusCreated, e.register(t, second))
	if got := e.list(t); got.Pending != 2 {
		t.Errorf("学習していない登録 = %d", got.Pending)
	}
	e.wantStrength(t, "登録しただけ", "1", 1)

	result := e.retrain(t)
	var sent struct{ Registered []TrainingRow }
	if err := json.Unmarshal([]byte(e.fake.bodies["/train"]), &sent); err != nil {
		t.Fatal(err)
	}
	// 平均は 1 本ずつ同じ重み（1.12・1.08・1.10・1.3 の 4 本）。空気量は、練った回の 24.9 でなく、配合の目標
	want := []TrainingRow{
		{MixNo: 1, Aggregate: "真珠岩パーライト", Cement: "普通ポルトランドセメント", VolumeRatio: 6, WaterCementPct: 50, AirPct: 24.6, Curing: "20℃ 水中", AgeDays: 28, Gravity: 0.435, Conductivity: 0.093, Strength: 1.15},
		{MixNo: 1, Aggregate: "真珠岩パーライト", Cement: "普通ポルトランドセメント", VolumeRatio: 6, WaterCementPct: 50, AirPct: 24.6, Curing: "20℃ 60%RH 気中", AgeDays: 7, Gravity: 0.42, Conductivity: 0.088, Strength: 0.7},
	}
	for i := range sent.Registered {
		if !near(sent.Registered[i].AbsorbedWaterKgPerM3, 195, 1) {
			t.Errorf("吸水分 = %v", sent.Registered[i].AbsorbedWaterKgPerM3)
		}
		sent.Registered[i].AbsorbedWaterKgPerM3 = 0
	}
	if !slices.Equal(sent.Registered, want) {
		t.Errorf("学習に渡した登録 = %+v", sent.Registered)
	}
	if !result.Switched || len(result.Worse) != 0 || result.Model.Version != "2" || !result.Model.Active || result.Model.BatchCount != 2 ||
		result.Previous.Version != "1" || result.Previous.Active || result.Model.Description != "断熱コンクリートの架空の学習データ 42 配合と、登録した 1 配合で学習" {
		t.Errorf("学習し直した結果 = %+v", result)
	}
	if len(result.Mixes) != 1 || len(result.Mixes[0].Rows) != 6 ||
		result.Mixes[0].Rows[0] != (RetrainedRow{CuringConditionID: 1, AgeDays: 28, PropertyID: 1, Measured: 1.15, Before: PredictionSpan{1, 0.9, 1.1}, After: PredictionSpan{2.85, 2.75, 2.95}}) {
		t.Errorf("予測の前と後 = %+v", result.Mixes)
	}
	e.wantStrength(t, "学習し直したあと", "2", 2.85)
	// 断熱の 4 配合（id 1〜4）の 12 個を、前の版の分も残す
	saved := []string{"1:1:12:気乾/湿潤/絶乾", "1:2:12:気乾/湿潤/絶乾", "1:3:12:気乾/湿潤/絶乾", "1:4:12:気乾/湿潤/絶乾",
		"2:1:12:気乾/湿潤/絶乾", "2:2:12:気乾/湿潤/絶乾", "2:3:12:気乾/湿潤/絶乾", "2:4:12:気乾/湿潤/絶乾"}
	if got := e.savedPredictions(t); !slices.Equal(got, saved) {
		t.Errorf("残した予測 = %v", got)
	}
	if got := e.must(t, http.StatusConflict, e.send(http.MethodPost, "/api/prediction-models", "good", "")); !strings.Contains(got, `"code":"unchanged"`) {
		t.Errorf("変わっていないときの学習し直し = %s", got)
	}

	e.must(t, http.StatusNoContent, e.send(http.MethodPost, "/api/prediction-models/1/activate", "good", ""))
	e.wantStrength(t, "前の版に戻したあと", "1", 1)
	if got := e.list(t); got.Models[0].Active || !got.Models[1].Active || got.Pending != 2 {
		t.Errorf("戻したあとの一覧 = %+v", got)
	}
	e.must(t, http.StatusNoContent, e.send(http.MethodPost, "/api/prediction-models/2/activate", "good", ""))
	for _, id := range []string{"9", "x"} {
		e.must(t, http.StatusNotFound, e.send(http.MethodPost, "/api/prediction-models/"+id+"/activate", "good", ""))
	}

	for _, id := range []string{"8", "9"} {
		e.must(t, http.StatusNoContent, e.send(http.MethodDelete, "/api/measurements/"+id, "good", ""))
	}
	e.wantStrength(t, "取り消しただけ", "2", 2.85)
	if got := e.retrain(t); got.Model.Version != "3" || got.Model.BatchCount != 0 || !got.Switched || len(got.Mixes) != 0 {
		t.Errorf("取り消したあとの学習し直し = %+v", got)
	}
	e.wantStrength(t, "取り消して学習し直したあと", "3", 1)
}

// 使っている版より誤差が悪くなった物性があれば、保存だけして切り替えない。それでも、あとから手で切り替えられる。
func TestRetrainKeepsTheModelWhenWorse(t *testing.T) {
	e := newRetrainEnv(t)
	e.wantStrength(t, "最初", "1", 1)
	e.must(t, http.StatusCreated, e.register(t, perliteBody(1)))
	e.strengthErrorPct = 6 // 5.8 から、ちょうど 0.2 増えた
	result := e.retrain(t)
	if result.Switched || !slices.Equal(result.Worse, []int{1}) || result.Model.Active || !result.Previous.Active {
		t.Errorf("悪くなった結果 = %+v", result)
	}
	e.wantStrength(t, "切り替えなかったあと", "1", 1)
	if got := e.list(t); len(got.Models) != 2 || got.Pending != 1 {
		t.Errorf("一覧 = %+v", got)
	}
	e.must(t, http.StatusNoContent, e.send(http.MethodPost, "/api/prediction-models/2/activate", "good", ""))
	e.wantStrength(t, "手で切り替えたあと", "2", 2.1)

	// 悪くなったかは、最初の版でなく、使っている版と比べる
	e.must(t, http.StatusCreated, e.register(t, perliteBody(2)))
	e.strengthErrorPct = 6.1
	if got := e.retrain(t); !got.Switched || got.Previous.Version != "2" {
		t.Errorf("使っている版との比較 = %+v", got)
	}
}

// 新しい配合を登録して学習したあとも、取り消せる（残した予測も一緒に消える）。普通コンクリートへの登録は、学習に入れない。
func TestRetrainThenCancelNewMix(t *testing.T) {
	e := newRetrainEnv(t)
	before := e.screen(t)
	e.must(t, http.StatusCreated, e.register(t, newMixBody(1)))
	if got := e.retrain(t); len(got.Mixes) != 1 || got.Mixes[0].MixID != 8 || len(got.Mixes[0].Rows) != 3 {
		t.Errorf("学習し直した結果 = %+v", got)
	}
	if got := e.savedPredictions(t); !slices.Contains(got, "2:8:12:気乾/湿潤/絶乾") {
		t.Errorf("残した予測 = %v", got)
	}
	e.must(t, http.StatusNoContent, e.send(http.MethodDelete, "/api/measurements/8", "good", ""))
	if e.screen(t) != before {
		t.Error("取り消したあとの GET の応答が、登録の前と違います")
	}
	if got := e.savedPredictions(t); len(got) != 8 {
		t.Errorf("サンプルの配合の予測まで消えた: %v", got)
	}

	// 普通コンクリートの記録（サンプルと同じ値で、画面から登録した物）
	if _, err := e.conn.Exec(t.Context(), `
		UPDATE batches SET entry_id = gen_random_uuid() WHERE mix_id = (SELECT min(id) FROM mixes WHERE mix_type_id <> $1)`, guideTypeID); err != nil {
		t.Fatal(err)
	}
	if got := e.retrain(t); got.Model.BatchCount != 0 || len(got.Mixes) != 0 {
		t.Errorf("普通コンクリートの登録 = %+v", got)
	}
}

// 同時に 2 回押しても、学習は 1 回。失敗した学習は、版を残さず、もう一度押せる。
func TestRetrainRunsOnce(t *testing.T) {
	e := newRetrainEnv(t)
	e.must(t, http.StatusCreated, e.register(t, perliteBody(1)))
	e.wantStrength(t, "最初", "1", 1)

	started, release := make(chan struct{}), make(chan struct{})
	train := e.fake.respond["/train"]
	e.fake.respond["/train"] = func(body string) string {
		close(started)
		<-release
		return train(body)
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- e.send(http.MethodPost, "/api/prediction-models", "good", "") }()
	<-started
	if got := e.must(t, http.StatusConflict, e.send(http.MethodPost, "/api/prediction-models", "good", "")); !strings.Contains(got, `"code":"training"`) {
		t.Errorf("学習中の 2 回目 = %s", got)
	}
	// 学習の途中の切り替えも断る（学習の完了が、選んだ版を上書きするため）
	if got := e.must(t, http.StatusConflict, e.send(http.MethodPost, "/api/prediction-models/1/activate", "good", "")); !strings.Contains(got, `"code":"training"`) {
		t.Errorf("学習中の切り替え = %s", got)
	}
	close(release)
	e.must(t, http.StatusCreated, <-first)
	if e.fake.calls["/train"] != 2 || len(e.list(t).Models) != 2 { // 最初の版と、学習し直しの 1 回
		t.Errorf("学習 %d 回, 版 %d 個", e.fake.calls["/train"], len(e.list(t).Models))
	}
	e.fake.respond["/train"] = train

	e.must(t, http.StatusCreated, e.register(t, perliteBody(2)))
	for _, path := range []string{"/train", "/predict"} {
		e.fake.status[path] = http.StatusInternalServerError
		e.must(t, http.StatusServiceUnavailable, e.send(http.MethodPost, "/api/prediction-models", "good", ""))
		e.fake.status[path] = 0
	}
	if got := e.list(t); len(got.Models) != 2 || got.Pending != 1 {
		t.Errorf("失敗のあとの一覧 = %+v", got)
	}
	e.retrain(t)
}

// 学習を保存する間に、登録した新しい配合が取り消されても、版は残る（その配合の予測だけを飛ばす）。
func TestRetrainSkipsAMixCancelledMeanwhile(t *testing.T) {
	e := newRetrainEnv(t)
	e.must(t, http.StatusCreated, e.register(t, newMixBody(1)))
	e.wantStrength(t, "最初", "1", 1)

	// DeleteMeasurement と同じ行を消して、確定の前で止める
	tx, err := e.conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"SELECT 1 FROM mixes WHERE id = 8 FOR UPDATE",
		"DELETE FROM test_results WHERE specimen_id IN (SELECT id FROM specimens WHERE batch_id = 8)",
		"DELETE FROM specimens WHERE batch_id = 8", "DELETE FROM batch_results WHERE batch_id = 8", "DELETE FROM batch_materials WHERE batch_id = 8",
		"DELETE FROM batches WHERE id = 8", "DELETE FROM mix_materials WHERE mix_id = 8", "DELETE FROM mixes WHERE id = 8",
	} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.send(http.MethodPost, "/api/prediction-models", "good", "") }()
	for waiting := 0; waiting == 0; {
		if len(done) > 0 {
			t.Fatalf("取り消しを待たずに終わった: %s", (<-done).Body)
		}
		if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM pg_locks WHERE NOT granted").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.must(t, http.StatusCreated, <-done)
	if got := e.savedPredictions(t); len(got) != 8 {
		t.Errorf("残した予測 = %v", got)
	}
}
