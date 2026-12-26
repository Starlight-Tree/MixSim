package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"sync"
	"testing"
	"time"
)

// countingStore は、DB の代わり。呼ばれた回数を数える（DB は要らない）。
type countingStore struct {
	mu    sync.Mutex
	calls map[string]int
	// materialsLoad があれば、Materials の返り値を差し込む。n は何回目か
	materialsLoad func(ctx context.Context, n int) ([]Material, error)
	createErr     error
}

func newCountingStore() *countingStore { return &countingStore{calls: map[string]int{}} }

func (s *countingStore) count(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[name]++
	return s.calls[name]
}

func (s *countingStore) snapshot() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.calls)
}

func (s *countingStore) ReferenceData(context.Context) (ReferenceData, error) {
	s.count("reference")
	return ReferenceData{}, nil
}

func (s *countingStore) Materials(ctx context.Context, id *int) ([]Material, error) {
	name := "materials"
	if id != nil {
		name = "material by id"
	}
	n := s.count(name)
	if s.materialsLoad != nil {
		return s.materialsLoad(ctx, n)
	}
	return []Material{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}}, nil
}

func (s *countingStore) Mixes(_ context.Context, id *int) ([]Mix, error) {
	name := "mixes"
	if id != nil {
		name = "mix by id"
	}
	s.count(name)
	return []Mix{{ID: 1}, {ID: 2}}, nil
}

func (s *countingStore) TestResults(context.Context) ([]TestResult, error) {
	s.count("test results")
	return []TestResult{}, nil
}

func (s *countingStore) Insulation(context.Context) (Insulation, error) {
	s.count("insulation")
	return Insulation{}, nil
}

func (s *countingStore) CreateMaterial(context.Context, NewMaterial) (int, error) {
	s.count("create")
	return 3, s.createErr
}

func (s *countingStore) CreateMeasurement(context.Context, measurementRecord) (CreatedMeasurement, error) {
	s.count("create")
	return CreatedMeasurement{MixID: 1, BatchID: 8, BatchNo: 2}, s.createErr
}

func (s *countingStore) DeleteMeasurement(context.Context, int) error {
	s.count("delete")
	return s.createErr
}

// 画面が 1 回に呼ぶ 5 本
var screenPaths = []string{"/api/reference-data", "/api/materials", "/api/mixes", "/api/test-results", "/api/insulation-products"}

func get200(t *testing.T, api http.Handler, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if got := request(t, api, http.MethodGet, path); got.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, got.Code, got.Body)
		}
	}
}

func TestReadsReachTheStoreOnce(t *testing.T) {
	fake := newCountingStore()
	api := newServer(newCachedStore(fake), fakeAuth{}, testRegistrants, t.Logf)
	for range 3 {
		get200(t, api, screenPaths...)
		get200(t, api, "/api/materials/2", "/api/mixes/2")
		// ない id を続けて呼んでも、読み直さない
		for _, path := range []string{"/api/materials/999", "/api/mixes/999"} {
			if got := request(t, api, http.MethodGet, path); got.Code != http.StatusNotFound {
				t.Fatalf("%s = %d", path, got.Code)
			}
		}
		if got := request(t, api, http.MethodHead, "/api/materials"); got.Code != http.StatusOK {
			t.Fatalf("HEAD = %d", got.Code)
		}
	}
	want := map[string]int{"reference": 1, "materials": 1, "mixes": 1, "test results": 1, "insulation": 1}
	if got := fake.snapshot(); !maps.Equal(got, want) {
		t.Errorf("呼び出し = %v, want %v", got, want)
	}
}

// id を指定した読み取りが先でも、一覧を覚えて、そこから返す。
func TestReadByIDUsesTheList(t *testing.T) {
	fake := newCountingStore()
	store := newCachedStore(fake)
	two, missing := 2, 99
	for _, c := range []struct {
		id   *int
		want []int
	}{{&two, []int{2}}, {&missing, []int{}}, {nil, []int{1, 2}}} {
		rows, err := store.Materials(t.Context(), c.id)
		if err != nil || rows == nil || len(rows) != len(c.want) {
			t.Fatalf("Materials(%v) = %+v, %v", c.id, rows, err)
		}
		for i, row := range rows {
			if row.ID != c.want[i] {
				t.Errorf("Materials(%v)[%d] = %d", c.id, i, row.ID)
			}
		}
		mixes, err := store.Mixes(t.Context(), c.id)
		if err != nil || mixes == nil || len(mixes) != len(c.want) {
			t.Fatalf("Mixes(%v) = %+v, %v", c.id, mixes, err)
		}
	}
	if got := fake.snapshot(); !maps.Equal(got, map[string]int{"materials": 1, "mixes": 1}) {
		t.Errorf("呼び出し = %v", got)
	}
}

func TestHealthDoesNotReadTheStore(t *testing.T) {
	fake := newCountingStore()
	api := newServer(newCachedStore(fake), fakeAuth{}, testRegistrants, t.Logf)
	for range 5 {
		get200(t, api, "/health")
	}
	if got := fake.snapshot(); len(got) != 0 {
		t.Errorf("呼び出し = %v", got)
	}
}

func TestCacheExpires(t *testing.T) {
	fake := newCountingStore()
	store := newCachedStore(fake)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	read := func(want int) {
		t.Helper()
		if _, err := store.Materials(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		if got := fake.snapshot()["materials"]; got != want {
			t.Errorf("%s: 読み直し = %d 回, want %d", now.Format(time.TimeOnly), got, want)
		}
	}
	read(1)
	now = now.Add(cacheTTL - time.Nanosecond)
	read(1)
	now = now.Add(time.Nanosecond)
	read(2)
	read(2)
}

func TestCreateReloadsOnlyMaterials(t *testing.T) {
	for name, createErr := range map[string]error{"成功": nil, "重複": errDuplicate, "失敗": errSecret} {
		t.Run(name, func(t *testing.T) {
			fake := newCountingStore()
			fake.createErr = createErr
			api := newServer(newCachedStore(fake), fakeAuth{}, testRegistrants, t.Logf)
			get200(t, api, screenPaths...)
			post(api, "application/json", `{"name":"a","category":"b","name_kana":"c"}`)
			get200(t, api, screenPaths...)
			want := map[string]int{"create": 1, "reference": 1, "materials": 2, "mixes": 1, "test results": 1, "insulation": 1}
			if got := fake.snapshot(); !maps.Equal(got, want) {
				t.Errorf("呼び出し = %v, want %v", got, want)
			}
		})
	}
}

// 測定値の登録と取り消しの後は、失敗でも、配合と測定結果だけを読み直す。
func TestMeasurementsReloadMixesAndResults(t *testing.T) {
	for name, storeErr := range map[string]error{"成功": nil, "重複": errDuplicate, "同じ配合": errSameMix, "サンプルデータ": errSampleData, "失敗": errSecret} {
		for call, write := range map[string]func(*cachedStore) error{
			"create": func(s *cachedStore) error {
				_, err := s.CreateMeasurement(t.Context(), measurementRecord{})
				return err
			},
			"delete": func(s *cachedStore) error { return s.DeleteMeasurement(t.Context(), 8) },
		} {
			fake := newCountingStore()
			fake.createErr = storeErr
			store := newCachedStore(fake)
			api := newServer(store, fakeAuth{}, testRegistrants, t.Logf)
			get200(t, api, screenPaths...)
			if err := write(store); !errors.Is(err, storeErr) {
				t.Errorf("%s・%s = %v", name, call, err)
			}
			get200(t, api, screenPaths...)
			get200(t, api, screenPaths...)
			want := map[string]int{call: 1, "reference": 1, "materials": 1, "mixes": 2, "test results": 2, "insulation": 1}
			if got := fake.snapshot(); !maps.Equal(got, want) {
				t.Errorf("%s・%s: 呼び出し = %v, want %v", name, call, got, want)
			}
		}
	}
}

func TestCacheDoesNotKeepErrors(t *testing.T) {
	fake := newCountingStore()
	fake.materialsLoad = func(_ context.Context, n int) ([]Material, error) {
		if n == 1 {
			return nil, errSecret
		}
		return []Material{{ID: 1}}, nil
	}
	store := newCachedStore(fake)
	if _, err := store.Materials(t.Context(), nil); !errors.Is(err, errSecret) {
		t.Fatalf("1 回目 = %v", err)
	}
	for range 2 {
		if rows, err := store.Materials(t.Context(), nil); err != nil || len(rows) != 1 {
			t.Fatalf("2 回目から = %v, %v", rows, err)
		}
	}
	if got := fake.snapshot()["materials"]; got != 2 {
		t.Errorf("読み直し = %d 回", got)
	}
}

// gatedLoad は、1 回目の読み直しを、release を閉じるまで止める。n 回目は id = n の 1 件を返す。
func gatedLoad(started chan<- struct{}, release <-chan struct{}, firstErr error) func(context.Context, int) ([]Material, error) {
	return func(ctx context.Context, n int) ([]Material, error) {
		if n == 1 {
			close(started)
			<-release
			if firstErr != nil {
				return nil, firstErr
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return []Material{{ID: n}}, nil
	}
}

// 待っている要求が読み直しを待つところまで進むのを待つ。
func settle() { time.Sleep(50 * time.Millisecond) }

type readResult struct {
	rows []Material
	err  error
}

func readAsync(ctx context.Context, store *cachedStore) <-chan readResult {
	done := make(chan readResult, 1)
	go func() {
		rows, err := store.Materials(ctx, nil)
		done <- readResult{rows, err}
	}()
	return done
}

func receive(t *testing.T, done <-chan readResult) readResult {
	t.Helper()
	select {
	case got := <-done:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("読み取りが返らない")
		return readResult{}
	}
}

func TestConcurrentReadsLoadOnce(t *testing.T) {
	for name, firstErr := range map[string]error{"成功": nil, "失敗も分け合う": errSecret} {
		t.Run(name, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			fake := newCountingStore()
			fake.materialsLoad = gatedLoad(started, release, firstErr)
			store := newCachedStore(fake)
			first := readAsync(t.Context(), store)
			<-started
			var waiting []<-chan readResult
			for range 20 {
				waiting = append(waiting, readAsync(t.Context(), store))
			}
			settle()
			close(release)
			for _, done := range append(waiting, first) {
				got := receive(t, done)
				if !errors.Is(got.err, firstErr) || (firstErr == nil && (len(got.rows) != 1 || got.rows[0].ID != 1)) {
					t.Errorf("結果 = %+v, %v", got.rows, got.err)
				}
			}
			if got := fake.snapshot()["materials"]; got != 1 {
				t.Errorf("読み直し = %d 回", got)
			}
		})
	}
}

// 読み直しの途中で登録されたら、その読み直しの結果（登録の前のデータかもしれない）は覚えない。
func TestCreateDuringLoad(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fake := newCountingStore()
	fake.materialsLoad = gatedLoad(started, release, nil)
	store := newCachedStore(fake)
	before := readAsync(t.Context(), store)
	<-started
	if _, err := store.CreateMaterial(t.Context(), NewMaterial{}); err != nil {
		t.Fatal(err)
	}
	// 登録の後の読み取りは、前の読み直しを待たずに、新しく読む
	after := receive(t, readAsync(t.Context(), store))
	if after.err != nil || after.rows[0].ID != 2 {
		t.Fatalf("登録の後 = %+v, %v", after.rows, after.err)
	}
	close(release)
	if old := receive(t, before); old.err != nil || old.rows[0].ID != 1 {
		t.Errorf("登録の前からの読み取り = %+v, %v", old.rows, old.err)
	}
	// 遅れて終わった前の読み直しが、新しい結果を上書きしていない
	last := receive(t, readAsync(t.Context(), store))
	if last.err != nil || last.rows[0].ID != 2 || fake.snapshot()["materials"] != 2 {
		t.Errorf("その後 = %+v, %v（読み直し %d 回）", last.rows, last.err, fake.snapshot()["materials"])
	}
}

// 前の読み直しが先に終わっても、覚えない。
func TestCreateDuringLoadThenOldFinishesFirst(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fake := newCountingStore()
	fake.materialsLoad = gatedLoad(started, release, nil)
	store := newCachedStore(fake)
	before := readAsync(t.Context(), store)
	<-started
	if _, err := store.CreateMaterial(t.Context(), NewMaterial{}); err != nil {
		t.Fatal(err)
	}
	close(release)
	receive(t, before)
	after := receive(t, readAsync(t.Context(), store))
	if after.err != nil || after.rows[0].ID != 2 {
		t.Errorf("登録の後 = %+v, %v", after.rows, after.err)
	}
}

// 最初の要求が切れても読み直しは続き、結果を覚える。
func TestCancelledReaderDoesNotCancelTheLoad(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fake := newCountingStore()
	fake.materialsLoad = gatedLoad(started, release, nil)
	store := newCachedStore(fake)
	ctx, cancel := context.WithCancel(t.Context())
	first := readAsync(ctx, store)
	<-started
	cancel()
	close(release)
	receive(t, first)
	got := receive(t, readAsync(t.Context(), store))
	if got.err != nil || got.rows[0].ID != 1 || fake.snapshot()["materials"] != 1 {
		t.Errorf("次の読み取り = %+v, %v（読み直し %d 回）", got.rows, got.err, fake.snapshot()["materials"])
	}
}

// 読み直しは、止まっていた DB の再開（約 20 秒）を待てる長さで、画面のサーバーが待つ時間（チャット 25 秒・画面のデータ 30 秒）より先に終わる。
func TestLoadWaitsForDBToResume(t *testing.T) {
	var limit time.Duration
	fake := newCountingStore()
	fake.materialsLoad = func(ctx context.Context, _ int) ([]Material, error) {
		deadline, _ := ctx.Deadline()
		limit = time.Until(deadline).Round(time.Second)
		return nil, nil
	}
	if _, err := newCachedStore(fake).Materials(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if limit <= 20*time.Second || limit >= 25*time.Second {
		t.Errorf("読み直しの上限 = %s", limit)
	}
}

func TestWaiterCanGiveUp(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fake := newCountingStore()
	fake.materialsLoad = gatedLoad(started, release, nil)
	store := newCachedStore(fake)
	first := readAsync(t.Context(), store)
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := receive(t, readAsync(ctx, store)); !errors.Is(got.err, context.Canceled) {
		t.Errorf("待つのをやめた要求 = %v", got.err)
	}
	close(release)
	receive(t, first)
}

func TestPanicInLoadReleasesWaiters(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fake := newCountingStore()
	fake.materialsLoad = func(_ context.Context, n int) ([]Material, error) {
		if n == 1 {
			close(started)
			<-release
			panic("load")
		}
		return []Material{{ID: n}}, nil
	}
	store := newCachedStore(fake)
	recovered := make(chan any, 1)
	go func() {
		defer func() { recovered <- recover() }()
		_, _ = store.Materials(context.Background(), nil)
	}()
	<-started
	waiter := readAsync(t.Context(), store)
	settle()
	close(release)
	if got := <-recovered; got == nil {
		t.Error("panic が呼び出し元に届いていない")
	}
	if got := receive(t, waiter); !errors.Is(got.err, errLoadAborted) {
		t.Errorf("待っていた要求 = %+v, %v", got.rows, got.err)
	}
	if got := receive(t, readAsync(t.Context(), store)); got.err != nil || got.rows[0].ID != 2 {
		t.Errorf("次の読み取り = %+v, %v", got.rows, got.err)
	}
}

func TestMaxConns(t *testing.T) {
	for value, want := range map[string]int32{"": defaultMaxConns, " ": defaultMaxConns, "1": 1, " 10 ": 10, "100": 100} {
		got, err := maxConns(func(string) string { return value })
		if err != nil || got != want {
			t.Errorf("maxConns(%q) = %d, %v, want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"0", "-1", "101", "abc", "1.5", "99999999999"} {
		if _, err := maxConns(func(string) string { return value }); err == nil {
			t.Errorf("maxConns(%q) がエラーにならない", value)
		}
	}
	// 接続は、使うときまで張らない（DB は要らない）
	pool, err := openPool(t.Context(), "postgresql://x:y@127.0.0.1:1/none", 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if got := pool.Config().MaxConns; got != 2 {
		t.Errorf("MaxConns = %d", got)
	}
}
