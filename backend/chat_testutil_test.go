package main

// チャットのテストの共通の部品: 固定した API の応答を返す store、偽の提供元、偽のログイン、偽の回数の置き場。
// 偽の提供元は、ここ（_test.go）だけに置く。本番の実行ファイルに切り替え口は作らない。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mixsim/api/internal/auth"
)

// fixtureStore は、固定した API の応答（testdata/chat/api）を返す store。DB は要らない。
type fixtureStore struct {
	reference ReferenceData
	materials []Material
	mixes     []Mix
	results   []TestResult
}

func newFixtureStore(t *testing.T) *fixtureStore {
	t.Helper()
	materials := readFixture[struct{ Materials []Material }](t, "api/materials.json")
	mixes := readFixture[struct{ Mixes []Mix }](t, "api/mixes.json")
	results := readFixture[struct {
		TestResults []TestResult `json:"test_results"`
	}](t, "api/test-results.json")
	return &fixtureStore{
		reference: readFixture[ReferenceData](t, "api/reference-data.json"),
		materials: materials.Materials, mixes: mixes.Mixes, results: results.TestResults,
	}
}

func (s *fixtureStore) ReferenceData(context.Context) (ReferenceData, error) { return s.reference, nil }
func (s *fixtureStore) Materials(context.Context, *int) ([]Material, error)  { return s.materials, nil }
func (s *fixtureStore) Mixes(context.Context, *int) ([]Mix, error)           { return s.mixes, nil }
func (s *fixtureStore) TestResults(context.Context) ([]TestResult, error)    { return s.results, nil }
func (s *fixtureStore) Insulation(context.Context) (Insulation, error)       { return Insulation{}, nil }
func (s *fixtureStore) CreateMaterial(context.Context, NewMaterial) (int, error) {
	return 0, fmt.Errorf("テストでは使いません")
}
func (s *fixtureStore) CreateMeasurement(context.Context, measurementRecord) (CreatedMeasurement, error) {
	return CreatedMeasurement{}, fmt.Errorf("テストでは使いません")
}
func (s *fixtureStore) DeleteMeasurement(context.Context, int) error {
	return fmt.Errorf("テストでは使いません")
}

// chatFakeAuth は、トークン "u1"・"u2"・"u3" を別々の人として受け付ける。"down" は鍵を取れないとき。
type chatFakeAuth struct{}

func (chatFakeAuth) Verify(token string) (auth.Identity, error) {
	switch token {
	case "u1", "u2", "u3", "u4", "u5", "u6", "u7", "u8":
		return auth.Identity{Sub: "user-000" + token[1:], EmailVerified: true}, nil
	case "down":
		return auth.Identity{}, auth.ErrUnavailable
	}
	return auth.Identity{}, auth.ErrInvalidToken
}

// fakeInterpreter は、台本どおりの JSON を返す提供元。呼ばれた回数と、受け取った要求を覚える。
type fakeInterpreter struct {
	mu       sync.Mutex
	requests []InterpretRequest
	reply    func(InterpretRequest) (InterpretResult, error)
}

func (f *fakeInterpreter) Interpret(_ context.Context, in InterpretRequest) (InterpretResult, error) {
	f.mu.Lock()
	f.requests = append(f.requests, in)
	f.mu.Unlock()
	return f.reply(in)
}

func (f *fakeInterpreter) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// scripted は、毎回同じ JSON を返す。
func scripted(output []byte) *fakeInterpreter {
	return &fakeInterpreter{reply: func(InterpretRequest) (InterpretResult, error) {
		return InterpretResult{JSON: output, Usage: TokenUsage{Input: 1200, Output: 80, Thinking: 0}, Model: "fake-model"}, nil
	}}
}

func failing(err error) *fakeInterpreter {
	return &fakeInterpreter{reply: func(InterpretRequest) (InterpretResult, error) { return InterpretResult{}, err }}
}

// aiOutput は、AI の出力の JSON。使わない項目は「なし」にそろえる。over で上書きする。
func aiOutput(t *testing.T, over map[string]any) []byte {
	t.Helper()
	out := map[string]any{
		"action": "clarify", "mix_keys": []string{}, "material_keys": []string{}, "type_key": "none", "numbers": []any{},
		"level": "none", "curing": "none", "asked": "none", "sort_by": "none", "order": "none", "has_more": false,
	}
	for k, v := range over {
		out[k] = v
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func aiNumber(role string, value float64, unit, quote string) map[string]any {
	return map[string]any{"role": role, "value": value, "unit": unit, "quote": quote}
}

// memoryUsage は、DB の代わりの回数の置き場（本人・全体の上限をメモリーで守る。呼ばれた回数も数える）。
type memoryUsage struct {
	mu    sync.Mutex
	rows  map[string]int
	calls int
	err   error
}

func newMemoryUsage() *memoryUsage { return &memoryUsage{rows: map[string]int{}} }

func (m *memoryUsage) ReserveChatCall(_ context.Context, day time.Time, subject string, userLimit, allLimit int) (chatReservation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.err != nil {
		return chatReservation{}, m.err
	}
	var r chatReservation
	user, all := day.Format("2006-01-02")+"|"+subject, day.Format("2006-01-02")+"|*"
	if userLimit < 1 || m.rows[user] >= userLimit {
		return r, nil
	}
	m.rows[user]++
	r.UserCalls = intPtr(m.rows[user])
	if allLimit < 1 || m.rows[all] >= allLimit {
		return r, nil
	}
	m.rows[all]++
	r.AllCalls = intPtr(m.rows[all])
	return r, nil
}

// logBuffer は、ログの行を集める（本文・キーが出ていないことの確認用）。
type logBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (l *logBuffer) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logBuffer) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// chatEnv は、チャットの試験の組み立て。
type chatEnv struct {
	handler     http.Handler
	interpreter *fakeInterpreter
	usage       chatUsageStore
	logs        *logBuffer
	service     *chatService
	clock       *fakeClock
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// newChatEnv は、固定した API の応答の store と、偽の回数の置き場でつなぐ（DB は要らない）。interpreter が nil なら、提供元は未設定。
func newChatEnv(t *testing.T, interpreter *fakeInterpreter, userLimit, allLimit int) *chatEnv {
	t.Helper()
	usage := newMemoryUsage()
	return buildChatEnv(t, newFixtureStore(t), interpreter, usage, userLimit, allLimit)
}

func buildChatEnv(t *testing.T, st store, interpreter *fakeInterpreter, usage chatUsageStore, userLimit, allLimit int) *chatEnv {
	t.Helper()
	logs := &logBuffer{}
	clock := &fakeClock{now: time.Date(2026, 12, 2, 12, 0, 0, 0, japanTime)}
	var provider Interpreter
	if interpreter != nil {
		provider = interpreter
	}
	service := newChatService(provider, usage, userLimit, allLimit)
	service.now = clock.Now
	service.limiter = newChatLimiter(clock.Now)
	return &chatEnv{
		handler:     newServerWithChat(st, chatFakeAuth{}, testRegistrants, logs.logf, service),
		interpreter: interpreter, usage: usage, logs: logs, service: service, clock: clock,
	}
}

// post は、POST /api/chat/turn。token が空ならログインなし。
func (e *chatEnv) post(t *testing.T, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	switch v := body.(type) {
	case string:
		data = []byte(v)
	default:
		var err error
		if data, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/chat/turn", strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	e.handler.ServeHTTP(recorder, req)
	return recorder
}

func textTurn(text string) map[string]any {
	return map[string]any{"v": 1, "input": map[string]any{"type": "text", "text": text}}
}

func opTurn(op map[string]any) map[string]any {
	return map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": op}}
}

func newRequest(method, path string) *http.Request { return httptest.NewRequest(method, path, nil) }

// newJSONRequest は、JSON の本文の POST /api/chat/turn。token が空ならログインなし。
func newJSONRequest(body any, token string) *http.Request {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/chat/turn", strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func decodeChat(t *testing.T, r *httptest.ResponseRecorder) chatResponse {
	t.Helper()
	if r.Code != http.StatusOK {
		t.Fatalf("状態 %d: %s", r.Code, r.Body)
	}
	var out chatResponse
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func errorCode(t *testing.T, r *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Title, Detail, Code string
		Status              int
	}
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
		t.Fatalf("誤りの本文が JSON ではありません: %s", r.Body)
	}
	if body.Detail == "" || body.Status != r.Code || body.Title != http.StatusText(r.Code) || r.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("誤りの形が違います: %q %s", r.Header().Get("Content-Type"), r.Body)
	}
	return body.Code
}

// problemJSON は、誤りの応答の本文の全体。before は、status より前に並ぶ項目（キーの順）。
func problemJSON(status int, before string) string {
	return fmt.Sprintf(`{%s,"status":%d,"title":%q}`, before, status, http.StatusText(status))
}
