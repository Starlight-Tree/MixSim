package main

// 測定値の登録と取り消し、登録できる人かの確認（docs/api.md「測定値の登録」）。

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// measureEnv は、サンプルデータの DB とつないだ API。予測は、本物の範囲を持つモデルと、偽の predictor。
type measureEnv struct {
	api   http.Handler
	conn  *pgx.Conn
	fake  *fakePredictor
	clock *fakeClock
}

func newMeasureEnv(t *testing.T) *measureEnv {
	t.Helper()
	url := newSeededDB(t)
	fake, client := newFakePredictor(t)
	fake.replies["/predict"] = predictedInside
	mixes := `["真珠岩パーライト","普通ポルトランドセメント",5,55,20],["黒曜石パーライト","早強ポルトランドセメント",3,50,10],["発泡スチロールビーズ（50倍）","普通ポルトランドセメント",4.5,34,18]`
	model := &PredictionModel{ID: 1, Model: json.RawMessage(`{"mixes":[` + mixes + `],"ranges":` + learnedRangesJSON + `}`),
		Targets: []PredictionTarget{{PropertyID: 1}, {PropertyID: 2}, {PropertyID: 3}}}
	service := newPredictionService(&memoryPredictions{basis: predictionBasis{Model: model}}, client, t.Logf)
	clock := &fakeClock{now: time.Date(2026, 12, 2, 12, 0, 0, 0, japanTime)}
	service.now, service.limiter = clock.Now, newPredictionLimiter(clock.Now)
	store := newCachedStore(pgStore{pool: openTestPool(t, url)})
	return &measureEnv{
		api:  newFullServer(store, fakeAuth{}, testRegistrants, t.Logf, nil, service),
		conn: connect(t, url), fake: fake, clock: clock,
	}
}

func (e *measureEnv) send(method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return serve(e.api, r)
}

func (e *measureEnv) register(t *testing.T, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(http.MethodPost, "/api/measurements", "good", mustJSON(t, body))
}

// counts は、登録が書く表の件数。
func (e *measureEnv) counts(t *testing.T) string {
	t.Helper()
	var out string
	if err := e.conn.QueryRow(context.Background(), `SELECT concat_ws(' ',
		(SELECT count(*) FROM mixes), (SELECT count(*) FROM mix_materials), (SELECT count(*) FROM batches), (SELECT count(*) FROM batch_materials),
		(SELECT count(*) FROM batch_results), (SELECT count(*) FROM specimens), (SELECT count(*) FROM test_results))`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

const seedCounts = "7 31 7 31 21 91 175"

func (e *measureEnv) screen(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	for _, path := range screenPaths {
		got := request(t, e.api, http.MethodGet, path)
		if got.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, got.Code, got.Body)
		}
		all.WriteString(got.Body.String() + "\n")
	}
	return all.String()
}

// chatData は、いまの GET の応答から作る、チャットのデータ（平均の値を見る）。
func (e *measureEnv) chatData(t *testing.T) *chatData {
	t.Helper()
	d, err := newChatData(getJSON[ReferenceData](t, e.api, "/api/reference-data"),
		getJSON[struct{ Materials []Material }](t, e.api, "/api/materials").Materials, getJSON[struct{ Mixes []Mix }](t, e.api, "/api/mixes").Mixes,
		getJSON[struct {
			TestResults []TestResult `json:"test_results"`
		}](t, e.api, "/api/test-results").TestResults)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func entryID(n int) string { return fmt.Sprintf("0b9c0000-0000-4000-8000-%012d", n) }

// perliteBody は、見本の値（P:C=6:1。40 L）。
func perliteBody(entry int) map[string]any {
	return map[string]any{
		"entry_id": entryID(entry), "mix_id": 1,
		"batch": map[string]any{
			"mixed_on": "2026-11-20", "fresh_volume_l": 40, "slump_cm": 15, "air_content_pct": 24.9,
			"amounts": []any{amountOf(5, 4.399), amountOf(1, 9.997), amountOf(2, 12.8), amountOf(6, 4.806)},
		},
		"tests": []any{testOf(1, 28, 0.434, 0.092, 1.12, 1.08, 1.10)},
	}
}

// newMixBody は、新しい配合の見本の値（P:C=5:1・水セメント比 61%・空気量 20%。40 L）。
func newMixBody(entry int) map[string]any {
	return map[string]any{
		"entry_id": entryID(entry),
		"new_mix":  map[string]any{"name": " パーライトコンクリート（P:C=5:1） ", "aggregate_id": 5, "cement_id": 1, "ratio": 5, "water_cement_pct": 61, "air_content_pct": 20},
		"batch": map[string]any{"mixed_on": "2026-11-20", "fresh_volume_l": 40,
			"amounts": []any{amountOf(5, 4.245), amountOf(1, 11.624), amountOf(2, 13.1), amountOf(6, 5.588)}},
		"tests": []any{testOf(1, 28, 0.482, 0.101, 1.46)},
	}
}

func amountOf(material int, amount float64) map[string]any {
	return map[string]any{"material_id": material, "amount": amount}
}

func testOf(curing, age int, gravity, conductivity float64, strengths ...float64) map[string]any {
	return map[string]any{"curing_id": curing, "age_days": age, "strengths": strengths, "dry_gravity": gravity, "conductivity": conductivity}
}

func part(body map[string]any, name string) map[string]any { return body[name].(map[string]any) }

func amountsWith(body map[string]any, index int, amount float64) {
	part(body, "batch")["amounts"].([]any)[index].(map[string]any)["amount"] = amount
}

func firstTest(body map[string]any) map[string]any {
	return body["tests"].([]any)[0].(map[string]any)
}

/* ---------- 許可 ---------- */

func TestMeasurementsNeedARegistrant(t *testing.T) {
	e := newMeasureEnv(t)
	body := mustJSON(t, perliteBody(1))
	for _, c := range []struct {
		token          string
		status, meCode int
		me             string
	}{
		{"", 401, 401, ""}, {"bad", 401, 401, ""}, {"down", 503, 503, ""},
		{"stranger", 403, 200, `{"can_register":false}`}, {"unverified", 403, 200, `{"can_register":false}`},
	} {
		// 本文を読む前に断る（壊れた本文でも、同じ応答）
		for _, sent := range []string{body, "{"} {
			if got := e.send(http.MethodPost, "/api/measurements", c.token, sent); got.Code != c.status || !strings.HasPrefix(got.Body.String(), `{"detail":`) {
				t.Errorf("%q の登録 = %d %s", c.token, got.Code, got.Body)
			}
		}
		if got := e.send(http.MethodDelete, "/api/measurements/1", c.token, ""); got.Code != c.status {
			t.Errorf("%q の取り消し = %d %s", c.token, got.Code, got.Body)
		}
		if got := e.send(http.MethodGet, "/api/me", c.token, ""); got.Code != c.meCode || (c.me != "" && got.Body.String() != c.me) {
			t.Errorf("%q の me = %d %s", c.token, got.Code, got.Body)
		}
	}
	if got := e.send(http.MethodPost, "/api/measurements", "stranger", body).Body.String(); got != problemJSON(403, `"detail":"登録する権限がありません"`) {
		t.Errorf("断る文 = %s", got)
	}
	if got := e.send(http.MethodGet, "/api/me", "good", "").Body.String(); got != `{"can_register":true}` {
		t.Errorf("許可した人の me = %s", got)
	}
	// ログインが未設定・許可の一覧が空
	pool := pgStore{}
	if got := serve(newServer(pool, nil, testRegistrants, t.Logf), httptest.NewRequest(http.MethodGet, "/api/me", nil)); got.Code != http.StatusServiceUnavailable {
		t.Errorf("ログインが未設定の me = %d", got.Code)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/measurements", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer good")
	if got := serve(newServer(pool, fakeAuth{}, parseRegistrants(""), t.Logf), r); got.Code != http.StatusForbidden {
		t.Errorf("空の一覧 = %d", got.Code)
	}
	for _, c := range [][3]string{{http.MethodGet, "/api/measurements", "POST"}, {http.MethodPost, "/api/measurements/1", "DELETE"}, {http.MethodPost, "/api/me", "GET, HEAD"}} {
		if got := e.send(c[0], c[1], "good", ""); got.Code != http.StatusMethodNotAllowed || got.Header().Get("Allow") != c[2] {
			t.Errorf("%s %s = %d %q", c[0], c[1], got.Code, got.Header().Get("Allow"))
		}
	}
	if got := e.counts(t); got != seedCounts {
		t.Errorf("件数 = %s", got)
	}
}

/* ---------- 登録と取り消し ---------- */

// 見本の値を登録すると平均が変わり、取り消すと、GET の応答が 1 文字も違わず元に戻る。
func TestMeasurementRoundTrip(t *testing.T) {
	e := newMeasureEnv(t)
	water28 := chatResultKey{mixID: 1, curingID: 1, age: 28}
	values := func(key chatResultKey) [3]float64 {
		r := e.chatData(t).results[key]
		return [3]float64{num(r.strength), num(r.gravity), num(r.conductivity)}
	}
	before := e.screen(t)
	if got := values(water28); got != [3]float64{1, 0.43, 0.09} {
		t.Fatalf("登録の前の平均 = %v", got)
	}
	if strings.Contains(before, "registered") {
		t.Error("サンプルデータだけなのに、registered が出ています")
	}

	got := e.register(t, perliteBody(1))
	if got.Code != http.StatusCreated || got.Body.String() != `{"mix_id":1,"batch_id":8,"batch_no":2}` || got.Header().Get("Location") != "/api/mixes/1" {
		t.Fatalf("登録 = %d %s %q", got.Code, got.Body, got.Header().Get("Location"))
	}
	if got := values(water28); got != [3]float64{1.06, 0.432, 0.091} {
		t.Errorf("登録の後の平均 = %v", got)
	}
	mix := getJSON[Mix](t, e.api, "/api/mixes/1")
	if len(mix.Batches) != 2 || mix.Batches[0].Registered || !mix.Batches[1].Registered {
		t.Fatalf("練混ぜ = %+v", mix.Batches)
	}
	want := `{"id":8,"batch_no":2,"mixed_on":"2026-11-20","room_temperature_c":null,"fresh_volume_l":40,"absorbed_water_kg":7.802,` +
		`"materials":[{"material_id":1,"amount":9.997,"unit":"kg","mass_kg":9.997,"moisture_pct":null},{"material_id":2,"amount":12.8,"unit":"kg","mass_kg":12.8,"moisture_pct":null},` +
		`{"material_id":5,"amount":4.399,"unit":"kg","mass_kg":4.399,"moisture_pct":0},{"material_id":6,"amount":4.806,"unit":"ml","mass_kg":0.004998,"moisture_pct":null}],` +
		`"results":[{"test_method_id":4,"value":15},{"test_method_id":5,"value":24.9},{"test_method_id":6,"value":0.68}],` +
		`"specimens":[{"id":92,"curing_condition_id":1,"specimen_no":1,"shape":"円柱 φ100×200 mm"},{"id":93,"curing_condition_id":1,"specimen_no":2,"shape":"円柱 φ100×200 mm"},` +
		`{"id":94,"curing_condition_id":1,"specimen_no":3,"shape":"円柱 φ100×200 mm"},{"id":95,"curing_condition_id":1,"specimen_no":4,"shape":"平板 300×300×50 mm"}],"registered":true}`
	if text := mustJSON(t, mix.Batches[1]); text != want {
		t.Errorf("記録 = %s\nwant %s", text, want)
	}
	checkDataIsConsistent(t, e.conn)

	// チャットの回答にも、すぐに出る
	turn := decodeChat(t, serve(e.api, newJSONRequest(opTurn(map[string]any{"type": opLookupMixes, "mix_ids": []int{1}, "asked": askedStrength}), "")))
	if !strings.Contains(mustJSON(t, turn), "1.06") {
		t.Errorf("チャットの回答 = %s", replyText(turn))
	}

	if got := e.send(http.MethodDelete, "/api/measurements/8", "good", ""); got.Code != http.StatusNoContent || got.Body.Len() != 0 {
		t.Fatalf("取り消し = %d %s", got.Code, got.Body)
	}
	if after := e.screen(t); after != before {
		t.Error("取り消したあとの GET の応答が、登録の前と違います")
	}
	if got := e.counts(t); got != seedCounts {
		t.Errorf("件数 = %s", got)
	}
	if got := e.send(http.MethodDelete, "/api/measurements/8", "good", ""); got.Code != http.StatusNotFound {
		t.Errorf("2 回目の取り消し = %d", got.Code)
	}
}

// どの配合にも、サンプルデータと同じ量で登録できる。養生と材齢の 4 組・含水状態・平均温度・含水率も、サンプルデータと同じ形になる。
func TestMeasurementOfEveryMix(t *testing.T) {
	e := newMeasureEnv(t)
	mixes := getJSON[struct{ Mixes []Mix }](t, e.api, "/api/mixes").Mixes
	for i, mix := range mixes {
		var amounts []any
		for _, m := range mix.Batches[0].Materials {
			amounts = append(amounts, amountOf(m.MaterialID, m.Amount))
		}
		body := map[string]any{"entry_id": entryID(i + 1), "mix_id": mix.ID,
			"batch": map[string]any{"mixed_on": "2026-10-20", "fresh_volume_l": 40, "amounts": amounts},
			"tests": []any{testOf(1, 7, 0.4, 0.1, 1), testOf(2, 7, 0.4, 0.1, 1), testOf(1, 28, 0.4, 0.1, 1, 2), testOf(2, 28, 0.4, 0.1, 1, 2, 3)}}
		if got := e.register(t, body); got.Code != http.StatusCreated {
			t.Fatalf("%s = %d %s", mix.Name, got.Code, got.Body)
		}
		after := getJSON[Mix](t, e.api, "/api/mixes/"+itoa(mix.ID))
		old, added := mix.Batches[0], after.Batches[1]
		if !near(*added.AbsorbedWaterKg, *old.AbsorbedWaterKg, 0.0011) {
			t.Errorf("%s の吸水分 = %v, サンプルは %v", mix.Name, *added.AbsorbedWaterKg, *old.AbsorbedWaterKg)
		}
		// 生比重（単位容積質量。測定方法 6）は、サンプルの値と 0.002 以内
		if len(added.Results) != 1 || added.Results[0].TestMethodID != 6 || !near(added.Results[0].Value, old.Results[2].Value, 0.0021) {
			t.Errorf("%s の練った直後 = %+v, サンプルは %+v", mix.Name, added.Results, old.Results)
		}
		for j, m := range added.Materials {
			if m.Unit != old.Materials[j].Unit || mustJSON(t, m.MoisturePct) != mustJSON(t, old.Materials[j].MoisturePct) {
				t.Errorf("%s の計量 = %s, サンプルは %s", mix.Name, mustJSON(t, m), mustJSON(t, old.Materials[j]))
			}
		}
	}
	checkDataIsConsistent(t, e.conn)
	if d := e.chatData(t); d.conductivityTemperature != measuredTemperatureC || !slices.Equal(d.ages, measuredAges) {
		t.Errorf("平均温度 %v・材齢 %v", d.conductivityTemperature, d.ages)
	}
}

/* ---------- 断る入力 ---------- */

func TestMeasurementRejects(t *testing.T) {
	e := newMeasureEnv(t)
	today := time.Now().In(japanTime)
	batch := func(name string, value any) func(map[string]any) {
		return func(b map[string]any) { part(b, "batch")[name] = value }
	}
	test := func(name string, value any) func(map[string]any) {
		return func(b map[string]any) { firstTest(b)[name] = value }
	}
	amount := func(index int, value float64) func(map[string]any) {
		return func(b map[string]any) { amountsWith(b, index, value) }
	}
	set := func(name string, value any) func(map[string]any) {
		return func(b map[string]any) { b[name] = value }
	}
	newMix := func(name string, value any) func(map[string]any) {
		return func(b map[string]any) { part(b, "new_mix")[name] = value }
	}
	drop := func(b map[string]any) {
		list := part(b, "batch")["amounts"].([]any)
		part(b, "batch")["amounts"] = list[:len(list)-1]
	}
	for _, c := range []struct {
		name, field, text string
		body              func(int) map[string]any
		change            func(map[string]any)
	}{
		{"番号の形", "entry_id", "UUID", perliteBody, set("entry_id", "abc")},
		{"配合がない", "mix_id", "どちらか 1 つ", perliteBody, set("mix_id", nil)},
		{"配合が両方", "mix_id", "どちらか 1 つ", newMixBody, set("mix_id", 1)},
		{"日付の形", "batch.mixed_on", "2020年1月1日以後", perliteBody, batch("mixed_on", "2026-2-3")},
		{"ない日付", "batch.mixed_on", "2020年1月1日以後", perliteBody, batch("mixed_on", "2026-02-30")},
		{"古すぎる日付", "batch.mixed_on", "2020年1月1日以後", perliteBody, batch("mixed_on", "2019-12-31")},
		{"材齢に届かない日付", "batch.mixed_on", "材齢 28 日に届く日付", perliteBody, batch("mixed_on", today.AddDate(0, 0, -20).Format(time.DateOnly))},
		{"体積が 0", "batch.fresh_volume_l", "1〜1,000", perliteBody, batch("fresh_volume_l", 0)},
		{"体積が大きい", "batch.fresh_volume_l", "1〜1,000", perliteBody, batch("fresh_volume_l", 1000.1)},
		{"体積の桁", "batch.fresh_volume_l", "1 桁", perliteBody, batch("fresh_volume_l", 40.05)},
		{"スランプ", "batch.slump_cm", "0〜30", perliteBody, batch("slump_cm", 30.5)},
		{"空気量", "batch.air_content_pct", "0〜50", perliteBody, batch("air_content_pct", -1)},
		{"量が 0", "batch.amounts[1].amount", "0.001〜10,000", perliteBody, amount(1, 0)},
		{"量の桁", "batch.amounts[0].amount", "3 桁", perliteBody, amount(0, 4.3991)},
		{"比率から 5% を超える", "batch.amounts[0].amount", "4.399 kg", perliteBody, amount(0, 4.62)},
		{"AE剤の比率から 5% を超える", "batch.amounts[3].amount", "4.806 ml", perliteBody, amount(3, 4.5)},
		{"材料が足りない", "batch.amounts", "AE剤", perliteBody, drop},
		{"ほかの材料", "batch.amounts[4].material_id", "この配合の材料", perliteBody, func(b map[string]any) {
			part(b, "batch")["amounts"] = append(part(b, "batch")["amounts"].([]any), amountOf(3, 1))
		}},
		{"同じ材料が 2 つ", "batch.amounts[4].material_id", "1 つずつ", perliteBody, func(b map[string]any) {
			part(b, "batch")["amounts"] = append(part(b, "batch")["amounts"].([]any), amountOf(5, 4.399))
		}},
		{"水が足りない", "batch.amounts[2].amount", "4.999 kg 以上", perliteBody, amount(2, 4.94)},
		{"軽量骨材のない配合の水が多い", "batch.amounts[1].amount", "1% まで", func(n int) map[string]any {
			b := perliteBody(n)
			b["mix_id"] = 5
			part(b, "batch")["amounts"] = []any{amountOf(1, 12.477), amountOf(2, 7.2), amountOf(3, 32.44), amountOf(9, 39.926), amountOf(12, 0.087)}
			return b
		}, func(map[string]any) {}},
		{"測定がない", "tests", "1〜4 個", perliteBody, set("tests", []any{})},
		{"測定が多い", "tests", "1〜4 個", perliteBody, func(b map[string]any) {
			b["tests"] = slices.Repeat(b["tests"].([]any), 5)
		}},
		{"同じ組が 2 つ", "tests[1].age_days", "もうあります", perliteBody, func(b map[string]any) {
			b["tests"] = slices.Repeat(b["tests"].([]any), 2)
		}},
		{"ほかの養生", "tests[0].curing_id", "水中か気中", perliteBody, test("curing_id", 3)},
		{"ほかの材齢", "tests[0].age_days", "7 日か 28 日", perliteBody, test("age_days", 14)},
		{"強度がない", "tests[0].strengths", "1〜3 本", perliteBody, test("strengths", []float64{})},
		{"強度が 4 本", "tests[0].strengths", "1〜3 本", perliteBody, test("strengths", []float64{1, 1, 1, 1})},
		{"強度が小さい", "tests[0].strengths[1]", "0.01〜150", perliteBody, test("strengths", []float64{1, 0.009})},
		{"強度が大きい", "tests[0].strengths[0]", "0.01〜150", perliteBody, test("strengths", []float64{150.1})},
		{"強度の桁", "tests[0].strengths[0]", "3 桁", perliteBody, test("strengths", []float64{1.2345})},
		{"比重の桁の打ち間違い", "tests[0].dry_gravity", "生比重 0.68 より小さい値", perliteBody, test("dry_gravity", 4.34)},
		{"比重が生比重と同じ", "tests[0].dry_gravity", "生比重 0.68 より小さい値", perliteBody, test("dry_gravity", 0.68)},
		{"比重が 0", "tests[0].dry_gravity", "0.001", perliteBody, test("dry_gravity", 0)},
		{"熱伝導率が小さい", "tests[0].conductivity", "0.02〜3", perliteBody, test("conductivity", 0.019)},
		{"熱伝導率が大きい", "tests[0].conductivity", "0.02〜3", perliteBody, test("conductivity", 3.1)},
		{"名前が空", "new_mix.name", "100 文字まで", newMixBody, newMix("name", "  ")},
		{"名前が長い", "new_mix.name", "100 文字まで", newMixBody, newMix("name", strings.Repeat("あ", 101))},
		{"名前が 2 行", "new_mix.name", "1 行", newMixBody, newMix("name", "a\nb")},
		{"軽量骨材でない", "new_mix.aggregate_id", "軽量骨材", newMixBody, newMix("aggregate_id", 3)},
		{"セメントでない", "new_mix.cement_id", "セメント", newMixBody, newMix("cement_id", 2)},
		{"比が範囲の外", "new_mix.ratio", "3.6〜6.7", newMixBody, newMix("ratio", 6.8)},
		{"比の桁", "new_mix.ratio", "1 桁", newMixBody, newMix("ratio", 5.05)},
		{"水セメント比が範囲の外", "new_mix.water_cement_pct", "45〜64", newMixBody, newMix("water_cement_pct", 65)},
		{"空気量が範囲の外", "new_mix.air_content_pct", "〜", newMixBody, newMix("air_content_pct", 31.5)},
	} {
		body := c.body(1)
		c.change(body)
		got := e.register(t, body)
		var answer struct {
			Detail string
			Fields map[string]string
		}
		if err := json.Unmarshal(got.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Code != http.StatusBadRequest || answer.Detail != "入力が正しくありません" || (len(answer.Fields) != 1 && c.name != "測定が多い") || !strings.Contains(answer.Fields[c.field], c.text) {
			t.Errorf("%s = %d %s（%s に「%s」のはず）", c.name, got.Code, got.Body, c.field, c.text)
		}
	}

	valid := mustJSON(t, perliteBody(1))
	for name, body := range map[string]string{
		"壊れた JSON": "{", "知らない項目": strings.Replace(valid, `{`, `{"test_temperature_c":23,`, 1), "後ろに続きがある": valid + "{}",
		"文字の数値": strings.Replace(valid, "12.8", `"12.8"`, 1), "大きすぎる": strings.Repeat(" ", maxMeasurementBody) + valid,
	} {
		if got := e.send(http.MethodPost, "/api/measurements", "good", body); got.Code != http.StatusBadRequest || got.Body.String() != problemJSON(400, `"detail":"入力が正しくありません"`) {
			t.Errorf("%s = %d %s", name, got.Code, got.Body)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/measurements", strings.NewReader(valid))
	r.Header.Set("Authorization", "Bearer good")
	if got := serve(e.api, r); got.Code != http.StatusUnsupportedMediaType {
		t.Errorf("Content-Type なし = %d", got.Code)
	}
	missing := perliteBody(1)
	missing["mix_id"] = 99
	if got := e.register(t, missing); got.Code != http.StatusNotFound {
		t.Errorf("ない配合 = %d %s", got.Code, got.Body)
	}
	for path, status := range map[string]int{"/api/measurements/99": 404, "/api/measurements/abc": 404, "/api/measurements/1": 409} {
		if got := e.send(http.MethodDelete, path, "good", ""); got.Code != status {
			t.Errorf("DELETE %s = %d %s", path, got.Code, got.Body)
		}
	}
	if got := e.counts(t); got != seedCounts {
		t.Errorf("件数 = %s", got)
	}
}

// 範囲の端は通る。日付の端は、日本時間の今日から材齢の日数を引いた日。
func TestMeasurementLimitsAreInclusive(t *testing.T) {
	today := time.Date(2026, 12, 26, 0, 30, 0, 0, japanTime)
	parse := func(body map[string]any) *NewMeasurement {
		var in NewMeasurement
		if err := json.Unmarshal([]byte(mustJSON(t, body)), &in); err != nil {
			t.Fatal(err)
		}
		return &in
	}
	body := perliteBody(1)
	body["tests"] = []any{testOf(1, 7, 0.4, 0.02, 0.01, 150), testOf(2, 28, 0.4, 3, 1)}
	maps.Copy(part(body, "batch"), map[string]any{"mixed_on": "2026-11-28", "slump_cm": 0, "air_content_pct": 50, "fresh_volume_l": 1000})
	if e := parse(body).problems(today.UTC()); len(e) > 0 {
		t.Errorf("端の値 = %v", e)
	}
	part(body, "batch")["mixed_on"] = "2026-11-29"
	if e := parse(body).problems(today); e["batch.mixed_on"] != "材齢 28 日に届く日付（2026年11月28日以前）を入れてください。" || len(e) != 1 {
		t.Errorf("1 日足りない日付 = %v", e)
	}
	body["tests"] = []any{testOf(1, 7, 0.4, 0.1, 1)}
	part(body, "batch")["mixed_on"] = "2026-12-19"
	if e := parse(body).problems(today); len(e) > 0 {
		t.Errorf("7 日だけ = %v", e)
	}

	// 比率からのずれは 5% まで、水の不足は有効水量（4.9985 kg）の 1% まで
	d := loadChatFixtureData(t)
	recipe := d.recipeOf(d.mixByID[1])
	for _, c := range []struct {
		light, water float64
		ok           bool
	}{{4.618, 4.949, true}, {4.619, 4.949, false}, {4.179, 4.949, true}, {4.178, 4.949, false}, {4.399, 4.948, false}} {
		body := perliteBody(1)
		amountsWith(body, 0, c.light)
		amountsWith(body, 2, c.water)
		e := fieldErrors{}
		_, absorbed, fresh := weigh(recipe, nil, parse(body).Batch, e)
		if (len(e) == 0) != c.ok || absorbed > 0 || fresh == 0 {
			t.Errorf("パーライト %v・水 %v = %v（吸水分 %v・生比重 %v）", c.light, c.water, e, absorbed, fresh)
		}
	}

	// 小さい体積では、混和剤を小数 3 桁に丸めるだけで 5% を超える（呼び強度 24 の 1 L は 0.00217 kg）。1 目盛りまでは通す
	for _, c := range []struct {
		admixture float64
		ok        bool
	}{{0.001, false}, {0.002, true}, {0.003, true}, {0.004, false}} {
		recipe, body := d.recipeOf(d.mixByID[5]), perliteBody(5)
		var amounts []any
		for _, r := range recipe {
			value := round3(0.312 * r.ratio / 100)
			if r.material.Category == "混和剤" {
				value = c.admixture
			}
			amounts = append(amounts, amountOf(r.material.ID, value))
		}
		maps.Copy(part(body, "batch"), map[string]any{"fresh_volume_l": 1, "amounts": amounts})
		e := fieldErrors{}
		if weigh(recipe, nil, parse(body).Batch, e); (len(e) == 0) != c.ok {
			t.Errorf("1 L の混和剤 %v kg = %v", c.admixture, e)
		}
	}
}

/* ---------- 重複・失敗・同時 ---------- */

func TestMeasurementConflicts(t *testing.T) {
	e := newMeasureEnv(t)
	expect := func(name string, got *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if got.Code != status || got.Body.String() != body {
			t.Errorf("%s = %d %s, want %d %s", name, got.Code, got.Body, status, body)
		}
	}
	expect("登録", e.register(t, perliteBody(1)), 201, `{"mix_id":1,"batch_id":8,"batch_no":2}`)
	expect("押し直し", e.register(t, perliteBody(1)), 409, problemJSON(409, `"code":"already_registered","detail":"もう登録されています","mix_id":1`))
	expect("新しい配合", e.register(t, newMixBody(2)), 201, `{"mix_id":8,"batch_id":9,"batch_no":1}`)
	expect("新しい配合の押し直し", e.register(t, newMixBody(2)), 409, problemJSON(409, `"code":"already_registered","detail":"もう登録されています","mix_id":8`))
	expect("同じ配合", e.register(t, newMixBody(3)), 409, problemJSON(409, `"code":"same_mix","detail":"同じ配合がもうあります","mix_id":8`))
	// サンプルデータの配合とも比べる（P:C=6:1・50%・24.6%）
	same := newMixBody(4)
	maps.Copy(part(same, "new_mix"), map[string]any{"ratio": 6, "water_cement_pct": 50, "air_content_pct": 24.6})
	part(same, "batch")["amounts"] = []any{amountOf(5, 4.382), amountOf(1, 10), amountOf(2, 12.8), amountOf(6, 4.808)}
	expect("サンプルと同じ配合", e.register(t, same), 409, problemJSON(409, `"code":"same_mix","detail":"同じ配合がもうあります","mix_id":1`))
	if got := e.counts(t); got != "8 35 9 39 25 97 183" {
		t.Errorf("件数 = %s", got)
	}
	// 同じ配合の 2 回目を足してから、1 回目を取り消しても、配合は残る。最後の記録を取り消すと、配合も消える
	second := perliteBody(5)
	second["mix_id"] = 8
	second["batch"], second["tests"] = newMixBody(5)["batch"], newMixBody(5)["tests"]
	expect("2 回目", e.register(t, second), 201, `{"mix_id":8,"batch_id":10,"batch_no":2}`)
	expect("1 回目の取り消し", e.send(http.MethodDelete, "/api/measurements/9", "good", ""), 204, "")
	if got := request(t, e.api, http.MethodGet, "/api/mixes/8"); got.Code != http.StatusOK {
		t.Errorf("記録が残る配合 = %d", got.Code)
	}
	expect("最後の取り消し", e.send(http.MethodDelete, "/api/measurements/10", "good", ""), 204, "")
	if got := request(t, e.api, http.MethodGet, "/api/mixes/8"); got.Code != http.StatusNotFound {
		t.Errorf("記録のない、画面からの配合 = %d", got.Code)
	}
	expect("サンプルの配合の記録の取り消し", e.send(http.MethodDelete, "/api/measurements/8", "good", ""), 204, "")
	if got := e.counts(t); got != seedCounts {
		t.Errorf("件数 = %s", got)
	}
}

// 最後の表（test_results）で失敗しても、どの表にも残らない。例外の文も出さない。取り消しの途中の失敗も同じ。
func TestMeasurementFailureLeavesNothing(t *testing.T) {
	e := newMeasureEnv(t)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := e.conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'secret'; END $$`)
	exec(`CREATE TRIGGER refuse_insert BEFORE INSERT ON test_results FOR EACH ROW WHEN (NEW.test_temperature_c IS NOT NULL) EXECUTE FUNCTION refuse()`)
	for name, body := range map[string]map[string]any{"登録済みの配合": perliteBody(1), "新しい配合": newMixBody(2)} {
		if got := e.register(t, body); got.Code != http.StatusInternalServerError || got.Body.String() != problemJSON(500, `"detail":"内部でエラーが起きました"`) {
			t.Errorf("%s = %d %s", name, got.Code, got.Body)
		}
		if got := e.counts(t); got != seedCounts {
			t.Errorf("%s: 件数 = %s", name, got)
		}
	}
	exec(`DROP TRIGGER refuse_insert ON test_results`)
	// 同じ番号で、もう一度押せば登録できる
	if got := e.register(t, newMixBody(2)); got.Code != http.StatusCreated {
		t.Fatalf("やり直し = %d %s", got.Code, got.Body)
	}
	added := e.counts(t)
	exec(`CREATE TRIGGER refuse_delete BEFORE DELETE ON batches FOR EACH ROW EXECUTE FUNCTION refuse()`)
	var batchID int
	if err := e.conn.QueryRow(ctx, "SELECT id FROM batches WHERE entry_id IS NOT NULL").Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	if got := e.send(http.MethodDelete, "/api/measurements/"+itoa(batchID), "good", ""); got.Code != http.StatusInternalServerError {
		t.Errorf("取り消しの失敗 = %d %s", got.Code, got.Body)
	}
	if got := e.counts(t); got != added {
		t.Errorf("取り消しの失敗のあと = %s, want %s", got, added)
	}
}

// 同じ番号を同時に送っても 1 件。違う番号なら、回の番号は 2 と 3。
func TestMeasurementsAtTheSameTime(t *testing.T) {
	for _, c := range []struct {
		name   string
		bodies [2]map[string]any
		want   []string
		counts string
	}{
		{"同じ番号", [2]map[string]any{perliteBody(1), perliteBody(1)}, []string{"201 1 2", "409 1 0"}, "7 31 8 35 24 95 180"},
		{"違う番号", [2]map[string]any{perliteBody(1), perliteBody(2)}, []string{"201 1 2", "201 1 3"}, "7 31 9 39 27 99 185"},
		{"新しい配合の同じ番号", [2]map[string]any{newMixBody(1), newMixBody(1)}, []string{"201 8 1", "409 8 0"}, "8 35 8 35 22 93 178"},
		{"新しい配合の違う番号", [2]map[string]any{newMixBody(1), newMixBody(2)}, []string{"201 8 1", "409 8 0"}, "8 35 8 35 22 93 178"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newMeasureEnv(t)
			e.screen(t) // 先に覚えさせて、DB への書き込みを重ねる
			var group sync.WaitGroup
			got := make([]string, len(c.bodies))
			for i, body := range c.bodies {
				text := mustJSON(t, body)
				group.Go(func() {
					response := e.send(http.MethodPost, "/api/measurements", "good", text)
					var created CreatedMeasurement
					_ = json.Unmarshal(response.Body.Bytes(), &created)
					got[i] = fmt.Sprint(response.Code, created.MixID, created.BatchNo)
				})
			}
			group.Wait()
			slices.Sort(got)
			if !slices.Equal(got, c.want) || e.counts(t) != c.counts {
				t.Errorf("応答 %v, want %v。件数 %s, want %s", got, c.want, e.counts(t), c.counts)
			}
		})
	}
}

/* ---------- 新しい配合 ---------- */

// 予測の回答の値（reply.new_mix）で登録すると、1 m³ の量と材料費が、予測の回答と同じ。ガイドに同じ比が 2 つ出ず、取り消すと元に戻る。
func TestNewMixFromPrediction(t *testing.T) {
	e := newMeasureEnv(t)
	predict := func(op map[string]any) chatResponse {
		t.Helper()
		e.clock.advance(time.Minute)
		return decodeChat(t, serve(e.api, newJSONRequest(predictOp(op), "")))
	}
	before := e.screen(t)
	guideBefore := planKeys(e.chatData(t).guideAllPlans(chatCondition{curingID: 1, age: 28}, nil))
	op := map[string]any{"ratio": 5, "water_cement_pct": 61, "air_content_pct": 20, "material_ids": []int{5, 1}}
	answer := predict(op)
	mix := answer.Reply.NewMix
	if mix == nil || len(mix.Materials) != 4 {
		t.Fatalf("登録の値がありません: %s", replyText(answer))
	}

	body := newMixBody(1)
	maps.Copy(part(body, "new_mix"), map[string]any{"aggregate_id": mix.AggregateID, "cement_id": mix.CementID, "ratio": mix.Ratio,
		"water_cement_pct": mix.WaterCementPct, "air_content_pct": mix.AirContentPct})
	if got := e.register(t, body); got.Code != http.StatusCreated {
		t.Fatalf("登録 = %d %s", got.Code, got.Body)
	}
	checkDataIsConsistent(t, e.conn)
	d := e.chatData(t)
	added := d.mixByID[8]
	if added.Name != "パーライトコンクリート（P:C=5:1）" || added.Status != "試験済み" || added.BaseMixID != nil || added.MixTypeID != guideTypeID || added.AirContentPct != 20 {
		t.Errorf("配合 = %+v", added)
	}
	if ratio := volumeRatio(d.recipeOf(added)); ratio == nil || round1(*ratio) != 5 {
		t.Errorf("比 = %v", ratio)
	}
	plan := d.registeredPlan(added, d.defaultCondition())
	shown, predicted := d.recipeTable(plan), blockByID(answer.Reply.Blocks, "mix_recipe")
	texts := func(b *chatBlock) (out []string) {
		for _, row := range b.Rows {
			for _, cell := range row {
				out = append(out, cell.T)
			}
		}
		return out
	}
	if predicted == nil || !slices.Equal(texts(&shown), texts(predicted)) {
		t.Errorf("1 m³ の量 = %v, 予測の回答は %v", texts(&shown), texts(predicted))
	}
	// 材料費は、量った量を 1 g に丸める分だけずれる（40 L の 1 g は 1 m³ の 25 g。パーライトは 1 kg で約 227 円）
	var units []chatUnit
	for _, m := range mix.Materials {
		units = append(units, chatUnit{material: d.materialIDs[m.MaterialID], kg: m.UnitKgPerM3})
	}
	cost, _ := costPerM3(units)
	if text := blockByID(answer.Reply.Blocks, "prediction_cost").Text; text != yenText(cost)+" 円/m³" || !near(plan.cost, cost, 4) {
		t.Errorf("材料費 = %v, 登録の値から %v, 予測の回答は %s", plan.cost, cost, text)
	}

	// もう登録がある配合には、登録の値を付けない。範囲の外・小数 2 桁の比も同じ
	for name, over := range map[string]map[string]any{
		"登録した配合": op, "サンプルの配合": {"ratio": 6, "water_cement_pct": 50, "air_content_pct": 24.6},
		"範囲の外": {"ratio": 8, "water_cement_pct": 61, "air_content_pct": 20}, "比が小数 2 桁": {"ratio": 5.05, "water_cement_pct": 61, "air_content_pct": 20},
	} {
		if got := predict(over); got.Reply.Kind != kindPrediction || got.Reply.NewMix != nil {
			t.Errorf("%s: %s %+v", name, got.Reply.Kind, got.Reply.NewMix)
		}
	}

	guideAfter := planKeys(d.guideAllPlans(d.defaultCondition(), nil))
	if want := len(guideBefore); len(guideAfter) != want || slices.Contains(guideAfter, "r5") || !slices.Contains(guideAfter, "m8") || !slices.Contains(guideBefore, "r5") {
		t.Errorf("ガイドの候補 = %v, 登録の前は %v", guideAfter, guideBefore)
	}
	if got := e.send(http.MethodDelete, "/api/measurements/8", "good", ""); got.Code != http.StatusNoContent {
		t.Fatalf("取り消し = %d %s", got.Code, got.Body)
	}
	if e.screen(t) != before {
		t.Error("取り消したあとの GET の応答が、登録の前と違います")
	}
}

// 予測のサービスが未設定・モデルを使えないときは、新しい配合だけが 503。登録済みの配合への登録は使える。
func TestNewMixNeedsTheModel(t *testing.T) {
	pool := openTestPool(t, newSeededDB(t))
	_, client := newFakePredictor(t)
	client.baseURL = "http://127.0.0.1:1"
	for name, service := range map[string]*predictionService{
		"未設定": nil, "止まっている": newPredictionService(&memoryPredictions{basis: predictionBasis{Rows: []TrainingRow{{MixNo: 1}}}}, client, t.Logf),
	} {
		e := &measureEnv{api: newFullServer(newCachedStore(pgStore{pool: pool}), fakeAuth{}, testRegistrants, t.Logf, nil, service)}
		if got := e.register(t, newMixBody(1)); got.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: 新しい配合 = %d %s", name, got.Code, got.Body)
		}
		got := e.register(t, perliteBody(1))
		if got.Code != http.StatusCreated {
			t.Fatalf("%s: 登録済みの配合 = %d %s", name, got.Code, got.Body)
		}
		var created CreatedMeasurement
		if err := json.Unmarshal(got.Body.Bytes(), &created); err != nil {
			t.Fatal(err)
		}
		if got := e.send(http.MethodDelete, "/api/measurements/"+itoa(created.BatchID), "good", ""); got.Code != http.StatusNoContent {
			t.Errorf("%s: 取り消し = %d", name, got.Code)
		}
	}
	// 学習していないセメント・骨材は、範囲がないので受け付けない
	e := newMeasureEnv(t)
	if _, err := e.conn.Exec(context.Background(), `INSERT INTO materials (name, category, specific_gravity, bulk_density_kg_per_l, name_kana)
		VALUES ('高炉セメント', 'セメント', 3.04, NULL, 'こうろ'), ('ほかのパーライト', '軽量骨材', 0.2, 0.11, 'ほか')`); err != nil {
		t.Fatal(err)
	}
	for field, id := range map[string]int{"cement_id": 13, "aggregate_id": 14} {
		body := newMixBody(1)
		part(body, "new_mix")[field] = id
		if got := e.register(t, body); got.Code != http.StatusBadRequest || !strings.Contains(got.Body.String(), `"new_mix.`+field+`":"`+textPredictionUnknown) {
			t.Errorf("学習していない %s = %d %s", field, got.Code, got.Body)
		}
	}
}
