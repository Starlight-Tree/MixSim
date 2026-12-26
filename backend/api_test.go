package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mixsim/api/internal/auth"
)

func newTestAPI(t *testing.T) http.Handler {
	t.Helper()
	url := newSeededDB(t)
	pool, err := openPool(context.Background(), url, defaultMaxConns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	return newServer(newCachedStore(pgStore{pool: pool}), fakeAuth{}, testRegistrants, t.Logf)
}

const writerEmail = "writer@example.test"

var testRegistrants = parseRegistrants(writerEmail)

// fakeAuth は、"good"（許可した人）・"stranger"（一覧にない人）・"unverified"（メール未確認）を受け付ける。"down" は鍵を取れないとき。
// 本物の検証は internal/auth と auth_api_test.go。
type fakeAuth struct{}

func (fakeAuth) Verify(token string) (auth.Identity, error) {
	person := func(email string, verified bool) (auth.Identity, error) {
		return auth.Identity{Sub: "user-0001", Email: &email, EmailVerified: verified}, nil
	}
	switch token {
	case "good":
		return person(writerEmail, true)
	case "stranger":
		return person("stranger@example.test", true)
	case "unverified":
		return person(writerEmail, false)
	case "down":
		return auth.Identity{}, auth.ErrUnavailable
	}
	return auth.Identity{}, auth.ErrInvalidToken
}

func request(t *testing.T, handler http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder
}

func getJSON[T any](t *testing.T, handler http.Handler, path string) T {
	t.Helper()
	response := request(t, handler, http.MethodGet, path)
	if response.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, response.Code, response.Body)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("%s: Content-Type = %q", path, got)
	}
	var body T
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return body
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

func TestEndpoints(t *testing.T) {
	api := newTestAPI(t)

	t.Run("health", func(t *testing.T) {
		if got := getJSON[map[string]string](t, api, "/health")["status"]; got != "ok" {
			t.Errorf("status = %q", got)
		}
	})

	t.Run("reference data", func(t *testing.T) {
		data := getJSON[ReferenceData](t, api, "/api/reference-data")
		counts := []int{len(data.Companies), len(data.SpecItems), len(data.MixDomains), len(data.MixTypes),
			len(data.CuringConditions), len(data.Properties), len(data.DomainProperties), len(data.TestMethods)}
		want := []int{5, 4, 2, 3, 3, 11, 6, 11}
		for i := range want {
			if counts[i] != want[i] {
				t.Errorf("件数[%d] = %d, want %d", i, counts[i], want[i])
			}
		}
		if steps := data.CuringConditions[2].Steps; len(steps) != 2 || steps[1].Method != "気中" || steps[1].DurationDays != nil {
			t.Errorf("養生 3 の段階 = %+v", steps)
		}
	})

	t.Run("materials", func(t *testing.T) {
		list := getJSON[struct{ Materials []Material }](t, api, "/api/materials").Materials
		if len(list) != 12 {
			t.Fatalf("材料 = %d 件", len(list))
		}
		for i, m := range list {
			if m.ID != i+1 {
				t.Errorf("並びが id 順でない: %d 番目が %d", i, m.ID)
			}
		}
		sand := list[2]
		if sand.GradingSummary == nil || sand.GradingSummary.MaxSizeMm == nil || *sand.GradingSummary.MaxSizeMm != 5 {
			t.Errorf("砂の最大寸法 = %+v", sand.GradingSummary)
		}
		if got := *sand.Packages[0].YenPerKg; !near(got, 5000.0/1730.0, 1e-5) {
			t.Errorf("砂の kg 単価 = %v", got)
		}
		one := getJSON[Material](t, api, "/api/materials/3")
		if one.Name != sand.Name || len(one.Packages) != len(sand.Packages) || len(one.Gradings) != len(sand.Gradings) {
			t.Errorf("詳細が一覧と違う: %+v", one)
		}
	})

	t.Run("mixes", func(t *testing.T) {
		list := getJSON[struct{ Mixes []Mix }](t, api, "/api/mixes").Mixes
		names := make([]string, len(list))
		for i, m := range list {
			names[i] = m.Name
			if m.ID != i+1 || len(m.Batches) != 1 {
				t.Errorf("配合 %d: id %d, 練混ぜ %d 件", i, m.ID, len(m.Batches))
			}
		}
		want := "パーライトコンクリート（P:C=6:1）,パーライトコンクリート（P:C=4.5:1）,パーライトコンクリート（P:C=3:1）," +
			"ビーズコンクリート（B:C=4.5:1）,呼び強度 24,呼び強度 30,呼び強度 50"
		if got := strings.Join(names, ","); got != want {
			t.Errorf("配合の並び = %s", got)
		}
		// 吸水分（kg/m³）= 吸った水 ÷ 練り上がりの体積。画面のガイドが出す値
		for index, absorbed := range []float64{195.0, 140.2, 173.0, 0, 0, 0, 0} {
			batch := list[index].Batches[0]
			if batch.AbsorbedWaterKg == nil || batch.FreshVolumeL == nil {
				t.Fatalf("配合 %d: 吸水分か体積がない", index+1)
			}
			if got := *batch.AbsorbedWaterKg * 1000 / *batch.FreshVolumeL; !near(got, absorbed, 0.05) {
				t.Errorf("配合 %d の吸水分 = %.3f, want %.1f", index+1, got, absorbed)
			}
		}
		first := getJSON[Mix](t, api, "/api/mixes/1")
		if first.BaseMixID == nil || *first.BaseMixID != 2 || first.Description != nil {
			t.Errorf("配合 1 = %+v", first)
		}
		if got := *first.Materials[0].UnitKgPerM3; !near(got, 9.997*25, 1e-6) {
			t.Errorf("配合 1 のセメント = %v", got)
		}
	})

	t.Run("test results", func(t *testing.T) {
		rows := getJSON[struct {
			TestResults []TestResult `json:"test_results"`
		}](t, api, "/api/test-results").TestResults
		if len(rows) != 175 {
			t.Fatalf("測定結果 = %d 件", len(rows))
		}
	})

	t.Run("insulation", func(t *testing.T) {
		data := getJSON[Insulation](t, api, "/api/insulation-products")
		values := 0
		for _, product := range data.Products {
			values += len(product.Values)
		}
		if len(data.Types) != 3 || len(data.Items) != 15 || len(data.Products) != 13 || values != 93 {
			t.Errorf("種類 %d・項目 %d・製品 %d・値 %d", len(data.Types), len(data.Items), len(data.Products), values)
		}
	})

	t.Run("null is not omitted", func(t *testing.T) {
		body := request(t, api, http.MethodGet, "/api/materials/2").Body.String()
		for _, want := range []string{`"manufacturer_id":null`, `"bulk_density_kg_per_l":null`, `"packages":[]`, `"grading_summary":null`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s がない: %s", want, body)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		for _, c := range []struct {
			method, path string
			status       int
		}{
			{http.MethodGet, "/api/materials/999", http.StatusNotFound},
			{http.MethodGet, "/api/mixes/0", http.StatusNotFound},
			{http.MethodGet, "/api/mixes/abc", http.StatusNotFound},
			{http.MethodGet, "/api/mixes/99999999999", http.StatusNotFound},
			{http.MethodGet, "/api/unknown", http.StatusNotFound},
			{http.MethodPost, "/api/mixes", http.StatusMethodNotAllowed},
			{http.MethodDelete, "/api/materials/1", http.StatusMethodNotAllowed},
		} {
			response := request(t, api, c.method, c.path)
			if response.Code != c.status || !strings.HasPrefix(response.Body.String(), `{"detail":`) {
				t.Errorf("%s %s = %d %s", c.method, c.path, response.Code, response.Body)
			}
		}
	})
}

func post(handler http.Handler, contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/materials", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Authorization", "Bearer good")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, r)
	return recorder
}

func TestCreateMaterial(t *testing.T) {
	api := newTestAPI(t)
	const valid = `{"name":" 高炉セメントB種 ","category":"セメント","name_kana":"こうろせめんと"}`

	// 先に読んで覚えさせる（登録の後に、読み直されることを確かめる）
	if list := getJSON[struct{ Materials []Material }](t, api, "/api/materials").Materials; len(list) != 12 {
		t.Fatalf("登録の前の材料 = %d 件", len(list))
	}
	if got := request(t, api, http.MethodGet, "/api/materials/13"); got.Code != http.StatusNotFound {
		t.Fatalf("登録の前の 13 = %d %s", got.Code, got.Body)
	}

	created := post(api, "application/json; charset=utf-8", valid)
	if created.Code != http.StatusCreated || created.Body.String() != `{"id":13}` ||
		created.Header().Get("Location") != "/api/materials/13" {
		t.Fatalf("登録 = %d %s %q", created.Code, created.Body, created.Header().Get("Location"))
	}
	got := getJSON[Material](t, api, "/api/materials/13")
	if got.Name != "高炉セメントB種" || got.Category != "セメント" || got.NameKana != "こうろせめんと" {
		t.Errorf("読み返し = %+v", got)
	}

	for _, c := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"同じ名前", "application/json", valid, http.StatusConflict},
		{"JSON でない形式", "text/plain", valid, http.StatusUnsupportedMediaType},
		{"形式の指定なし", "", valid, http.StatusUnsupportedMediaType},
		{"壊れた JSON", "application/json", `{"name":`, http.StatusBadRequest},
		{"項目が足りない", "application/json", `{"name":"a","category":"b"}`, http.StatusBadRequest},
		{"空白だけ", "application/json", `{"name":" ","category":"b","name_kana":"c"}`, http.StatusBadRequest},
		{"知らない項目", "application/json", `{"id":99,"name":"a","category":"b","name_kana":"c"}`, http.StatusBadRequest},
		{"後ろに続きがある", "application/json", `{"name":"a","category":"b","name_kana":"c"}{}`, http.StatusBadRequest},
		{"制御文字", "application/json", `{"name":"a\u0000","category":"b","name_kana":"c"}`, http.StatusBadRequest},
		{"長すぎる", "application/json", `{"name":"` + strings.Repeat("あ", 101) + `","category":"b","name_kana":"c"}`, http.StatusBadRequest},
		{"本文が大きすぎる", "application/json", strings.Repeat(" ", 5000) + valid, http.StatusBadRequest},
	} {
		response := post(api, c.contentType, c.body)
		if response.Code != c.status || !strings.HasPrefix(response.Body.String(), `{"detail":`) {
			t.Errorf("%s = %d %s", c.name, response.Code, response.Body)
		}
	}
	if list := getJSON[struct{ Materials []Material }](t, api, "/api/materials").Materials; len(list) != 13 {
		t.Errorf("材料 = %d 件", len(list))
	}

	denied := request(t, api, http.MethodPut, "/api/materials")
	if denied.Code != http.StatusMethodNotAllowed || denied.Header().Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("PUT = %d %q", denied.Code, denied.Header().Get("Allow"))
	}
}

// ログインできていない要求は、本文を調べる前に断り、何も登録しない。
func TestCreateMaterialNeedsLogin(t *testing.T) {
	url := newSeededDB(t)
	pool, err := openPool(context.Background(), url, defaultMaxConns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	const valid = `{"name":"a","category":"b","name_kana":"c"}`
	for _, c := range []struct {
		name   string
		authn  authenticator
		header string
		status int
	}{
		{"ヘッダーなし", fakeAuth{}, "", http.StatusUnauthorized},
		{"Bearer でない", fakeAuth{}, "Basic good", http.StatusUnauthorized},
		{"空のトークン", fakeAuth{}, "Bearer ", http.StatusUnauthorized},
		{"受け付けないトークン", fakeAuth{}, "Bearer bad", http.StatusUnauthorized},
		{"許可していない人", fakeAuth{}, "Bearer stranger", http.StatusForbidden},
		{"メールが未確認", fakeAuth{}, "Bearer unverified", http.StatusForbidden},
		{"鍵を取れない", fakeAuth{}, "Bearer down", http.StatusServiceUnavailable},
		{"ログインが未設定", nil, "Bearer good", http.StatusServiceUnavailable},
	} {
		api := newServer(pgStore{pool: pool}, c.authn, testRegistrants, t.Logf)
		for _, body := range []string{valid, `{`} {
			r := httptest.NewRequest(http.MethodPost, "/api/materials", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if c.header != "" {
				r.Header.Set("Authorization", c.header)
			}
			response := httptest.NewRecorder()
			api.ServeHTTP(response, r)
			if response.Code != c.status || !strings.HasPrefix(response.Body.String(), `{"detail":`) {
				t.Errorf("%s = %d %s", c.name, response.Code, response.Body)
			}
			challenge := response.Header().Get("WWW-Authenticate")
			if (c.status == http.StatusUnauthorized) != (challenge == "Bearer") {
				t.Errorf("%s: WWW-Authenticate = %q", c.name, challenge)
			}
		}
		// 読み取りは、ログインがなくても使える
		if got := request(t, api, http.MethodGet, "/api/materials"); got.Code != http.StatusOK {
			t.Errorf("%s: GET = %d", c.name, got.Code)
		}
	}
	// 一覧が空なら、ログインできてもだれも登録できない
	nobody := newServer(pgStore{pool: pool}, fakeAuth{}, parseRegistrants(""), t.Logf)
	r := httptest.NewRequest(http.MethodPost, "/api/materials", strings.NewReader(valid))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer good")
	response := httptest.NewRecorder()
	nobody.ServeHTTP(response, r)
	if response.Code != http.StatusForbidden {
		t.Errorf("空の一覧 = %d %s", response.Code, response.Body)
	}
	var count int
	if err := connect(t, url).QueryRow(context.Background(), "SELECT count(*) FROM materials").Scan(&count); err != nil || count != 12 {
		t.Errorf("材料 = %d 件, %v", count, err)
	}
}

// brokenStore は、どの読み書きも失敗する。応答に例外の文を含めないことを確かめる。
type brokenStore struct{ pgStore }

var errSecret = errors.New("password=secret host=db")

func (brokenStore) ReferenceData(context.Context) (ReferenceData, error) {
	return ReferenceData{}, errSecret
}
func (brokenStore) Materials(context.Context, *int) ([]Material, error) { return nil, errSecret }
func (brokenStore) CreateMaterial(context.Context, NewMaterial) (int, error) {
	return 0, errSecret
}
func (brokenStore) DeleteMeasurement(context.Context, int) error { return errSecret }

func TestFailuresDoNotLeak(t *testing.T) {
	var logged strings.Builder
	api := newServer(brokenStore{}, fakeAuth{}, testRegistrants, func(format string, args ...any) {
		logged.WriteString(strings.TrimSpace(format))
		for _, a := range args {
			if s, ok := a.(string); ok {
				logged.WriteString(" " + s)
			}
		}
	})
	for path, status := range map[string]int{"/api/reference-data": 500, "/api/materials": 500} {
		response := request(t, api, http.MethodGet, path)
		if response.Code != status || strings.Contains(response.Body.String(), "secret") {
			t.Errorf("%s = %d %s", path, response.Code, response.Body)
		}
	}
	response := post(api, "application/json", `{"name":"a","category":"b","name_kana":"c"}`)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "secret") {
		t.Errorf("POST = %d %s", response.Code, response.Body)
	}
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/api/measurements", strings.NewReader(`{"mix_id":1}`)),
		httptest.NewRequest(http.MethodDelete, "/api/measurements/8", nil),
	} {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer good")
		if got := serve(api, r); got.Code != http.StatusInternalServerError || strings.Contains(got.Body.String(), "secret") {
			t.Errorf("%s = %d %s", r.Method, got.Code, got.Body)
		}
	}
	if strings.Contains(logged.String(), "secret") {
		t.Errorf("ログに例外の文が出た: %s", logged.String())
	}
}
