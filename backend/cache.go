package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// 読み取りの結果を、API のプロセスの中で覚える。公開の URL は誰でも呼べるので、DB への問い合わせの回数が呼び出しの回数で増えないようにする。
//   - 覚える時間は cacheTTL。このプロセスで材料・測定値を登録した（取り消した）後は、変わる物だけを読み直す。
//   - DB を直接変えた分（seed・psql）と、ほかのプロセスの登録は、最大 cacheTTL 遅れて反映される（API を再起動すれば、すぐ反映される）。
//   - 同じ種類の読み直しは、同時に 1 回。待っていた要求は、その結果（失敗も）を使う。失敗は覚えない。
const (
	cacheTTL = time.Hour
	// 読み直し 1 回の上限。要求が途中で切れても読み直しは続けて結果を覚える（切断を繰り返して、読み直しを増やせないように）。
	// 止まっていた DB の再開（約 20 秒。startup.go）を待てる長さで、画面のサーバーが待つ時間（チャット 25 秒・画面のデータ 30 秒）より短く
	cacheLoadTimeout = 24 * time.Second
)

var errLoadAborted = errors.New("読み直しが中断しました")

// cached は、1 種類の読み取りの結果。
type cached[T any] struct {
	mu      sync.Mutex
	value   T
	expires time.Time   // ゼロ値は「覚えていない」
	loading *loading[T] // 進行中の読み直し。nil はなし
}

type loading[T any] struct {
	done  chan struct{}
	value T // value と err は、done を閉じた後に読む
	err   error
}

func (c *cached[T]) get(ctx context.Context, now func() time.Time, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	if now().Before(c.expires) {
		defer c.mu.Unlock()
		return c.value, nil
	}
	if current := c.loading; current != nil {
		c.mu.Unlock()
		select {
		case <-current.done:
			return current.value, current.err
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		}
	}
	mine := &loading[T]{done: make(chan struct{}), err: errLoadAborted}
	c.loading = mine
	c.mu.Unlock()

	// load が panic しても、待っている要求を残さない
	defer c.finish(mine, now, ttl)
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheLoadTimeout)
	defer cancel()
	mine.value, mine.err = load(loadCtx)
	return mine.value, mine.err
}

// fresh は、覚えている値。覚えていないか、古ければ ok が false（読み直しはしない）。
func (c *cached[T]) fresh(now func() time.Time) (value T, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !now().Before(c.expires) {
		return value, false
	}
	return c.value, true
}

func (c *cached[T]) finish(mine *loading[T], now func() time.Time, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// 途中で forget された読み直しは、古いかもしれないので覚えない
	if c.loading == mine {
		c.loading = nil
		if mine.err == nil {
			c.value, c.expires = mine.value, now().Add(ttl)
		}
	}
	close(mine.done)
}

// forget は覚えた値を捨てる。進行中の読み直しの結果も覚えず、この後の要求は新しく読み直す。
func (c *cached[T]) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	c.value, c.expires, c.loading = zero, time.Time{}, nil
}

// cachedStore は、読み取りの結果を覚える store。返した値は、ほかの要求と共有するので書き換えない。
type cachedStore struct {
	inner store
	now   func() time.Time
	ttl   time.Duration

	referenceData cached[ReferenceData]
	materials     cached[[]Material]
	mixes         cached[[]Mix]
	testResults   cached[[]TestResult]
	insulation    cached[Insulation]
}

func newCachedStore(inner store) *cachedStore {
	return &cachedStore{inner: inner, now: time.Now, ttl: cacheTTL}
}

func (s *cachedStore) ReferenceData(ctx context.Context) (ReferenceData, error) {
	return s.referenceData.get(ctx, s.now, s.ttl, s.inner.ReferenceData)
}

// Materials は、id を指定しても一覧を覚えて、そこから返す（ない id を続けて呼んでも、DB を読まない）。
func (s *cachedStore) Materials(ctx context.Context, id *int) ([]Material, error) {
	all, err := s.materials.get(ctx, s.now, s.ttl, func(ctx context.Context) ([]Material, error) {
		return s.inner.Materials(ctx, nil)
	})
	if err != nil || id == nil {
		return all, err
	}
	return only(all, func(m Material) bool { return m.ID == *id }), nil
}

// Mixes も、Materials と同じ。
func (s *cachedStore) Mixes(ctx context.Context, id *int) ([]Mix, error) {
	all, err := s.mixes.get(ctx, s.now, s.ttl, func(ctx context.Context) ([]Mix, error) {
		return s.inner.Mixes(ctx, nil)
	})
	if err != nil || id == nil {
		return all, err
	}
	return only(all, func(m Mix) bool { return m.ID == *id }), nil
}

func (s *cachedStore) TestResults(ctx context.Context) ([]TestResult, error) {
	return s.testResults.get(ctx, s.now, s.ttl, s.inner.TestResults)
}

func (s *cachedStore) Insulation(ctx context.Context) (Insulation, error) {
	return s.insulation.get(ctx, s.now, s.ttl, s.inner.Insulation)
}

// CreateMaterial の後は、材料を読み直す。ほかの読み取りには、新しい材料は出ない。
func (s *cachedStore) CreateMaterial(ctx context.Context, material NewMaterial) (int, error) {
	// 失敗でも捨てる（書けたのに応答だけ届かなかった場合や、同じ材料が別の経路で入っていた場合がある）
	defer s.materials.forget()
	return s.inner.CreateMaterial(ctx, material)
}

// CreateMeasurement の後は、配合と測定結果を読み直す。学習したモデルと予測の結果（predictions.go）は、学習し直すまで変わらないので捨てない。
func (s *cachedStore) CreateMeasurement(ctx context.Context, record measurementRecord) (CreatedMeasurement, error) {
	defer s.forgetMeasurements()
	return s.inner.CreateMeasurement(ctx, record)
}

func (s *cachedStore) DeleteMeasurement(ctx context.Context, batchID int) error {
	defer s.forgetMeasurements()
	return s.inner.DeleteMeasurement(ctx, batchID)
}

// forgetMeasurements は、失敗のときも呼ぶ（CreateMaterial と同じ理由）。
func (s *cachedStore) forgetMeasurements() {
	s.mixes.forget()
	s.testResults.forget()
}

// only は、条件に合う最初の 1 件だけの一覧。なければ空の一覧。
func only[T any](rows []T, match func(T) bool) []T {
	if i := slices.IndexFunc(rows, match); i >= 0 {
		return []T{rows[i]}
	}
	return []T{}
}
