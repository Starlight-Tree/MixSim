package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// fakePredictor は、predictor（Python）の代わりの HTTP サーバー。呼ばれた経路と、最後の本文を覚える。
type fakePredictor struct {
	mu     sync.Mutex
	calls  map[string]int
	bodies map[string]string
	// path ごとの応答の状態（0 は 200）と、本文の差し替え
	status  map[string]int
	replies map[string]string
	// path ごとに、本文から応答を作る（あれば replies より先）
	respond map[string]func(body string) string
}

const (
	fakeTrained = `{"model":{"format":1,"mixes":[]},"scores":{
		"gravity":{"count":168,"error":0.00872,"error_pct":1.62,"in_range_pct":94.05,"linear_error":0.014},
		"conductivity":{"count":168,"error":0.00411,"error_pct":3.5,"in_range_pct":89.9,"linear_error":0.0079},
		"strength":{"count":168,"error":0.0923,"error_pct":5.8,"in_range_pct":93.5,"linear_error":0.4}}}`
	fakePredicted = `{"out_of_range":[{"item":"air_pct","value":40,"low":5.12345,"high":31}],"predictions":[
		{"curing":"20℃ 水中","age_days":28,"property":"gravity","value":0.4804,"low":0.46949,"high":0.4916},
		{"curing":"20℃ 60%RH 気中","age_days":7,"property":"strength","value":1.2,"low":1,"high":1.4}]}`
	validPrediction = `{"aggregate_id":5,"cement_id":1,"volume_ratio":5,"water_cement_pct":52,"air_content_pct":18.7}`
)

func newFakePredictor(t *testing.T) (*fakePredictor, *predictorClient) {
	t.Helper()
	fake := &fakePredictor{calls: map[string]int{}, bodies: map[string]string{}, status: map[string]int{}, respond: map[string]func(string) string{},
		replies: map[string]string{"/train": fakeTrained, "/predict": fakePredicted}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.calls[r.URL.Path]++
		fake.bodies[r.URL.Path] = string(body)
		if status := fake.status[r.URL.Path]; status != 0 {
			w.WriteHeader(status)
		}
		reply := fake.replies[r.URL.Path]
		if respond := fake.respond[r.URL.Path]; respond != nil {
			reply = respond(string(body))
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	return fake, newPredictorClient(server.URL)
}

func openTestPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := openPool(context.Background(), url, defaultMaxConns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func predictionAPI(t *testing.T, s store, predictions *predictionService) http.Handler {
	t.Helper()
	return newFullServer(newCachedStore(s), fakeAuth{}, testRegistrants, t.Logf, nil, predictions)
}

func postPrediction(api http.Handler, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/predictions", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return serve(api, r)
}

func TestPredictionTrainsOnceAndKeepsTheModel(t *testing.T) {
	pool := openTestPool(t, newSeededDB(t))
	fake, client := newFakePredictor(t)
	db := pgStore{pool: pool}

	const want = `{"model":{"id":1,"name":"ガウス過程","version":"1","description":"断熱コンクリートの架空の学習データ 42 配合で学習","targets":[` +
		`{"property_id":1,"mean_error":0.0923,"mean_error_pct":5.8,"in_range_pct":93.5},` +
		`{"property_id":2,"mean_error":0.0041,"mean_error_pct":3.5,"in_range_pct":89.9},` +
		`{"property_id":3,"mean_error":0.0087,"mean_error_pct":1.6,"in_range_pct":94.1}]},` +
		`"out_of_range":[{"item":"air_content_pct","value":40,"low":5.123,"high":31}],` +
		`"predictions":[{"curing_condition_id":1,"property_id":3,"age_days":28,"value":0.48,"low":0.469,"high":0.492},` +
		`{"curing_condition_id":2,"property_id":1,"age_days":7,"value":1.2,"low":1,"high":1.4}]}`
	// 2 つ目の API は、作り直したプロセスの代わり（DB のモデルを使い、学習し直さない）。同じ条件の 2 回目は、覚えた結果を返す
	for range 2 {
		api := predictionAPI(t, db, newPredictionService(db, client, t.Logf))
		for range 2 {
			if got := postPrediction(api, validPrediction); got.Code != http.StatusOK || got.Body.String() != want {
				t.Fatalf("予測 = %d %s", got.Code, got.Body)
			}
		}
	}
	if fake.calls["/train"] != 1 || fake.calls["/predict"] != 2 {
		t.Errorf("呼び出し = %v", fake.calls)
	}

	// 学習データは、predictor/data/training.csv と同じ列で、168 行とも渡す
	var sent struct{ Rows []map[string]any }
	if err := json.Unmarshal([]byte(fake.bodies["/train"]), &sent); err != nil || len(sent.Rows) != 168 {
		t.Fatalf("学習データ = %d 行, %v", len(sent.Rows), err)
	}
	first := map[string]any{"mix_no": 1.0, "aggregate": "真珠岩パーライト", "cement": "普通ポルトランドセメント", "volume_ratio": 4.5,
		"water_cement_pct": 59.0, "air_pct": 23.5, "absorbed_water_kg_per_m3": 123.2, "curing": "20℃ 水中", "age_days": 7.0,
		"gravity": 0.479, "conductivity": 0.096, "strength": 0.98}
	for key, value := range first {
		if sent.Rows[0][key] != value || len(sent.Rows[0]) != len(first) {
			t.Errorf("1 行目の %s = %v, want %v", key, sent.Rows[0][key], value)
		}
	}
	var asked struct {
		Model struct{ Format int }
		Mix   predictorMix
	}
	if err := json.Unmarshal([]byte(fake.bodies["/predict"]), &asked); err != nil || asked.Model.Format != 1 ||
		asked.Mix != (predictorMix{"真珠岩パーライト", "普通ポルトランドセメント", 5, 52, 18.7}) {
		t.Errorf("予測の本文 = %+v, %v", asked, err)
	}

	// もう 1 つのプロセスが後から同じ版を保存しようとしたら、重複で分かる
	if err := db.SavePredictionModel(t.Context(), newPredictionModel{Name: predictionModelName, Version: predictionFirstVersion,
		MixTypeID: guideTypeID, Model: json.RawMessage(`{}`)}); !errors.Is(err, errDuplicate) {
		t.Errorf("同じ版の保存 = %v", err)
	}
}

// memoryPredictions は、DB の代わり。読んだ回数を数える。
type memoryPredictions struct {
	basis predictionBasis
	reads int
	// racing があれば、保存の前に、ほかのプロセスが保存したことにする
	racing *PredictionModel
}

func (m *memoryPredictions) PredictionBasis(context.Context) (predictionBasis, error) {
	m.reads++
	return m.basis, nil
}

func (m *memoryPredictions) SavePredictionModel(_ context.Context, model newPredictionModel) error {
	if m.racing != nil {
		m.basis.Model = m.racing
		return errDuplicate
	}
	m.basis.Model = &PredictionModel{ID: 1, Name: model.Name, Version: model.Version, Model: model.Model}
	return nil
}

func (m *memoryPredictions) PredictionVersions(context.Context) ([]PredictionVersion, registeredValues, error) {
	return nil, registeredValues{}, errors.New("このテストでは使わない")
}

func (m *memoryPredictions) ActivatePredictionModel(context.Context, int) error {
	return errors.New("このテストでは使わない")
}

func TestPredictionUsesTheModelSavedByAnotherProcess(t *testing.T) {
	_, client := newFakePredictor(t)
	db := &memoryPredictions{basis: predictionBasis{Rows: []TrainingRow{{MixNo: 1}}}, racing: &PredictionModel{ID: 9}}
	api := predictionAPI(t, newFixtureStore(t), newPredictionService(db, client, t.Logf))
	if got := postPrediction(api, validPrediction); got.Code != http.StatusOK || !strings.HasPrefix(got.Body.String(), `{"model":{"id":9,`) {
		t.Errorf("予測 = %d %s", got.Code, got.Body)
	}
}

// モデルが替わったら、前のモデルで計算した結果は、覚えていても使わない（提案の表と、開いた予測が食い違わないように）。
func TestPredictionFollowsTheModel(t *testing.T) {
	fake, client := newFakePredictor(t)
	clock := &fakeClock{now: time.Date(2026, 12, 2, 12, 0, 0, 0, japanTime)}
	db := &memoryPredictions{basis: predictionBasis{Model: &PredictionModel{ID: 1, Model: json.RawMessage(`{}`)}}}
	service := newPredictionService(db, client, t.Logf)
	service.now, service.limiter = clock.Now, newPredictionLimiter(clock.Now)
	api := predictionAPI(t, newFixtureStore(t), service)
	ask := func(when, body string, model, calls int) {
		t.Helper()
		got := postPrediction(api, body)
		if got.Code != http.StatusOK || !strings.HasPrefix(got.Body.String(), `{"model":{"id":`+itoa(model)+`,`) || fake.calls["/predict"] != calls {
			t.Errorf("%s = %d %s、計算 %d 回。期待はモデル %d・%d 回", when, got.Code, got.Body, fake.calls["/predict"], model, calls)
		}
	}
	ask("モデルを読む", strings.Replace(validPrediction, "52", "61", 1), 1, 1)
	clock.advance(cacheTTL - 10*time.Minute)
	ask("別の条件", validPrediction, 1, 2)
	db.basis.Model = &PredictionModel{ID: 2, Model: json.RawMessage(`{}`)}
	ask("モデルを覚えている間", validPrediction, 1, 2)
	clock.advance(10 * time.Minute)
	ask("モデルが替わったあと", validPrediction, 2, 3)
	ask("替わったあとの 2 回目", validPrediction, 2, 3)
}

// predictor が使えないときは 503。ほかの経路は動き、続けて呼ばれても DB は 1 回しか読まない。直ったら、そのまま使える。
func TestPredictionWithoutPredictor(t *testing.T) {
	for name, breakIt := range map[string]func(*fakePredictor, *predictorClient) (repair func()){
		"止まっている": func(_ *fakePredictor, c *predictorClient) func() {
			url := c.baseURL
			c.baseURL = "http://127.0.0.1:1"
			return func() { c.baseURL = url }
		},
		"学習で失敗する": func(f *fakePredictor, _ *predictorClient) func() {
			f.status["/train"] = http.StatusUnprocessableEntity
			return func() { f.status["/train"] = 0 }
		},
		"予測で失敗する": func(f *fakePredictor, _ *predictorClient) func() {
			f.status["/predict"] = http.StatusInternalServerError
			return func() { f.status["/predict"] = 0 }
		},
		"応答が JSON でない": func(f *fakePredictor, _ *predictorClient) func() {
			f.replies["/train"] = "<html>"
			return func() { f.replies["/train"] = fakeTrained }
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake, client := newFakePredictor(t)
			db := &memoryPredictions{basis: predictionBasis{Rows: []TrainingRow{{MixNo: 1}}}}
			api := predictionAPI(t, newFixtureStore(t), newPredictionService(db, client, t.Logf))
			repair := breakIt(fake, client)
			for range 3 {
				if got := postPrediction(api, validPrediction); got.Code != http.StatusServiceUnavailable || !strings.HasPrefix(got.Body.String(), `{"detail":`) {
					t.Fatalf("予測 = %d %s", got.Code, got.Body)
				}
			}
			get200(t, api, screenPaths...)
			// 学習のあとの読み直しを入れても 2 回まで
			if db.reads > 2 {
				t.Errorf("DB の読み取り = %d 回", db.reads)
			}
			repair()
			if got := postPrediction(api, validPrediction); got.Code != http.StatusOK {
				t.Errorf("直ったあとの予測 = %d %s", got.Code, got.Body)
			}
		})
	}

	t.Run("学習データがない", func(t *testing.T) {
		_, client := newFakePredictor(t)
		api := predictionAPI(t, newFixtureStore(t), newPredictionService(&memoryPredictions{}, client, t.Logf))
		if got := postPrediction(api, validPrediction); got.Code != http.StatusServiceUnavailable {
			t.Errorf("予測 = %d %s", got.Code, got.Body)
		}
	})
	t.Run("URL が未設定", func(t *testing.T) {
		if newPredictionsFromEnv(func(string) string { return "" }, nil, t.Logf) != nil {
			t.Error("未設定なら nil のはず")
		}
		if got := postPrediction(predictionAPI(t, newFixtureStore(t), nil), validPrediction); got.Code != http.StatusServiceUnavailable {
			t.Errorf("予測 = %d %s", got.Code, got.Body)
		}
	})
}

// Cloud Run の predictor は API だけが呼べるので、本番では ID トークンを付ける。手元では付けない。
func TestPredictorIsCalledWithAnIDTokenOnlyOnCloudRun(t *testing.T) {
	var audience, authorization string
	metadataStatus := http.StatusOK
	metadataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audience = r.URL.Query().Get("audience")
		if r.URL.Path != "/computeMetadata/v1/instance/service-accounts/default/identity" {
			t.Errorf("メタデータの経路 = %s", r.URL.Path)
		}
		w.WriteHeader(metadataStatus)
		_, _ = io.WriteString(w, "id-token")
	}))
	t.Cleanup(metadataServer.Close)
	t.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(metadataServer.URL, "http://"))
	predictor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, fakePredicted)
	}))
	t.Cleanup(predictor.Close)

	call := func(service string) error {
		audience, authorization = "", ""
		env := map[string]string{"PREDICTOR_URL": predictor.URL, "K_SERVICE": service}
		_, err := newPredictionsFromEnv(func(name string) string { return env[name] }, nil, t.Logf).predictor.predict(context.Background(), json.RawMessage(`{}`), predictorMix{})
		return err
	}
	if err := call("mixsim-api-v2"); err != nil || audience != predictor.URL || authorization != "Bearer id-token" {
		t.Errorf("Cloud Run: err=%v audience=%q authorization=%q", err, audience, authorization)
	}
	if err := call(""); err != nil || audience != "" || authorization != "" {
		t.Errorf("手元: err=%v audience=%q authorization=%q", err, audience, authorization)
	}
	metadataStatus = http.StatusNotFound
	if err := call("mixsim-api-v2"); !errors.Is(err, errPredictionUnavailable) || authorization != "" {
		t.Errorf("トークンが取れないときは、呼ばずに失敗するはず: err=%v authorization=%q", err, authorization)
	}
}

func TestPredictionRejectsBadInput(t *testing.T) {
	fake, client := newFakePredictor(t)
	db := &memoryPredictions{basis: predictionBasis{Model: &PredictionModel{ID: 1, Model: json.RawMessage(`{}`)}}}
	api := predictionAPI(t, newFixtureStore(t), newPredictionService(db, client, t.Logf))
	with := func(old, new string) string { return strings.Replace(validPrediction, old, new, 1) }
	for name, body := range map[string]string{
		"壊れた JSON":     `{`,
		"項目が足りない":      `{"aggregate_id":5,"cement_id":1,"volume_ratio":5,"water_cement_pct":52}`,
		"知らない項目":       with(`{`, `{"age_days":28,`),
		"後ろに続きがある":     validPrediction + `{}`,
		"文字の数値":        with(`18.7`, `"18.7"`),
		"容積比が 0":       with(`"volume_ratio":5`, `"volume_ratio":0`),
		"水セメント比が負":     with(`52`, `-1`),
		"空気量が 100":     with(`18.7`, `100`),
		"知らない材料":       with(`"aggregate_id":5`, `"aggregate_id":999`),
		"軽量骨材でない材料（砂）": with(`"aggregate_id":5`, `"aggregate_id":3`),
		"セメントでない材料（水）": with(`"cement_id":1`, `"cement_id":2`),
	} {
		if got := postPrediction(api, body); got.Code != http.StatusBadRequest || !strings.HasPrefix(got.Body.String(), `{"detail":`) {
			t.Errorf("%s = %d %s", name, got.Code, got.Body)
		}
	}
	if len(fake.calls) != 0 {
		t.Errorf("predictor を呼んだ: %v", fake.calls)
	}
	// 材料の分類は合っていても、学習していない材料は predictor が断る
	fake.status["/predict"] = http.StatusBadRequest
	if got := postPrediction(api, validPrediction); got.Code != http.StatusBadRequest {
		t.Errorf("学習していない材料 = %d %s", got.Code, got.Body)
	}

	r := httptest.NewRequest(http.MethodPost, "/api/predictions", strings.NewReader(validPrediction))
	if got := serve(api, r); got.Code != http.StatusUnsupportedMediaType {
		t.Errorf("Content-Type なし = %d", got.Code)
	}
	if got := request(t, api, http.MethodGet, "/api/predictions"); got.Code != http.StatusMethodNotAllowed || got.Header().Get("Allow") != "POST" {
		t.Errorf("GET = %d %q", got.Code, got.Header().Get("Allow"))
	}
}
