package main

// POST /api/predictions。断熱コンクリートの配合から、物性の予測値・95% の幅・モデルの誤差・範囲外の項目を返す（docs/api.md「予測」）。
//   - 計算は predictor（Python）。DB の読み書きは、ここ（Go）だけがする。
//   - 学習したモデルが DB に無ければ、最初の予測のときに、学習データ（training_mixes・training_results）で 1 回学習して保存する。登録した測定値も入れた学習は、retrain.go。
//   - モデルは、API のプロセスが覚える。predictor が止まっていても、呼ばれる回数で DB への問い合わせは増えない。
//   - 同じ条件の結果も覚える。計算する回数は、接続元ごとと全体で絞る（ログインも日の回数も要らないため）。
// チャットの予測（predict_mix。chat_predict.go）も、ここの predict を通る。配合の提案（suggest_mixes。chat_suggest.go）は、predictGrids を通る。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"
)

// maxRememberedPredictions は、結果を覚える条件の数の上限。
const maxRememberedPredictions = 256

// predictionTimeout は、1 回の予測の全体の上限（チャットの chatTotalTimeout と同じ考え。WriteTimeout の 30 秒より短く）。
const predictionTimeout = 22 * time.Second

// 最初に学習するモデルの名前と版。
const (
	predictionModelName    = "ガウス過程"
	predictionFirstVersion = "1"
)

// predictionBasis は、DB にある、使っている版のモデル（無ければ nil）と学習データ。
type predictionBasis struct {
	Model *PredictionModel
	Rows  []TrainingRow
}

// newPredictionModel は、保存するモデル。誤差は物性の名前で持つ。
type newPredictionModel struct {
	Name, Version, Description string
	MixTypeID                  int
	Model                      json.RawMessage
	Targets                    []newPredictionTarget
	Activate                   bool            // この版に切り替える
	BatchIDs                   []int           // 学習に入れた、登録の記録
	Predictions                []mixPrediction // この版での、登録の配合の予測
	// 前に使っていた版の予測（まだ残していない分だけを入れる）
	PreviousID          int
	PreviousPredictions []mixPrediction
}

type newPredictionTarget struct {
	Property                            string
	MeanError, MeanErrorPct, InRangePct float64
}

// predictionStore は、モデルと学習データの置き場所（pgStore）。
type predictionStore interface {
	PredictionBasis(ctx context.Context) (predictionBasis, error)
	// SavePredictionModel は、同じ名前と版がもうあれば errDuplicate
	SavePredictionModel(ctx context.Context, model newPredictionModel) error
	// PredictionVersions は、全部の版（新しい順）と、画面から登録した測定値
	PredictionVersions(ctx context.Context) ([]PredictionVersion, registeredValues, error)
	// ActivatePredictionModel は、使う版を替える。なければ errNotFound
	ActivatePredictionModel(ctx context.Context, id int) error
}

// predictionService は、予測の設定。nil は未設定（予測は 503）。
type predictionService struct {
	store     predictionStore
	predictor *predictorClient
	logf      func(string, ...any)
	now       func() time.Time
	limiter   *chatLimiter
	basis     cached[predictionBasis]
	model     cached[*PredictionModel]
	training  sync.Mutex // 学習し直しは、同時に 1 つ

	mu      sync.Mutex
	results map[resultKey]*cached[PredictionResult] // 条件ごとの結果
	grids   map[gridKey]*cached[[]gridPoint]        // 格子の予測（骨材・セメント・養生・材齢の組の数しか増えない）
}

// resultKey は、結果を覚える単位。モデルが替わったら、前のモデルの結果は使わない（gridKey と同じ）。
type resultKey struct {
	modelID int
	mix     predictorMix
}

// gridKey は、格子の予測を覚える単位。目標には依らない。
type gridKey struct {
	modelID                   int
	aggregate, cement, curing string
	ageDays                   int
}

// gridQuery は、格子の予測の頼み方。mixes は、学習した範囲（learnedRange と同じ形。学習していない骨材は nil）から、容積比・水セメント比・空気量の組を作る。
type gridQuery struct {
	aggregate, cement, curing string
	ageDays                   int
	mixes                     func(learned map[string][2]float64) [][3]float64
}

type predictedRange struct{ value, low, high float64 }

// gridPoint は、格子の 1 つの配合の予測。
type gridPoint struct {
	ratio, waterCement, air float64
	strength, conductivity  predictedRange
}

func newPredictionService(store predictionStore, predictor *predictorClient, logf func(string, ...any)) *predictionService {
	return &predictionService{
		store: store, predictor: predictor, logf: logf, now: time.Now,
		limiter: newPredictionLimiter(time.Now), results: map[resultKey]*cached[PredictionResult]{}, grids: map[gridKey]*cached[[]gridPoint]{},
	}
}

// newPredictionsFromEnv は、PREDICTOR_URL（predictor の URL）を読む。空・形が不正なら nil（予測だけが使えない。起動は止めない）。
func newPredictionsFromEnv(get func(string) string, store predictionStore, logf func(string, ...any)) *predictionService {
	url, ok := httpURL(get("PREDICTOR_URL"))
	if !ok {
		logf("PREDICTOR_URL が未設定か、http(s) の URL ではありません（予測は 503）")
		return nil
	}
	return newPredictionService(store, newPredictorClient(url), logf)
}

func (p *predictionService) loadBasis(ctx context.Context) (predictionBasis, error) {
	return p.basis.get(ctx, p.now, cacheTTL, p.store.PredictionBasis)
}

// currentModel は、いま使うモデル。同時に呼ばれても、学習は 1 回（待っていた要求は、その結果を使う）。
func (p *predictionService) currentModel(ctx context.Context) (*PredictionModel, error) {
	return p.model.get(ctx, p.now, cacheTTL, func(ctx context.Context) (*PredictionModel, error) {
		basis, err := p.loadBasis(ctx)
		if err != nil || basis.Model != nil {
			return basis.Model, err
		}
		if err := p.trainFirst(ctx, basis.Rows); err != nil {
			return nil, err
		}
		p.basis.forget()
		if basis, err = p.loadBasis(ctx); err == nil && basis.Model == nil {
			err = errors.New("保存したモデルがありません")
		}
		return basis.Model, err
	})
}

// learnedRange は、いまのモデルが、その軽量骨材で学習した範囲（項目 → 下限と上限。項目の名前は predictor と同じ）。
// 予測が未設定・モデルを使えない・学習していない骨材のときは nil。
func (p *predictionService) learnedRange(ctx context.Context, aggregate string) map[string][2]float64 {
	if p == nil {
		return nil
	}
	model, err := p.currentModel(ctx)
	if err != nil {
		p.logf("学習した範囲を読めません reason=%s (%T)", providerReason(err), err)
		return nil
	}
	return learnedRanges(model)[aggregate]
}

// learnedRanges は、モデルが学習した範囲（軽量骨材 → 項目 → 下限と上限。読めなければ nil）。
func learnedRanges(model *PredictionModel) map[string]map[string][2]float64 {
	var learned struct {
		Ranges map[string]map[string][2]float64
	}
	if json.Unmarshal(model.Model, &learned) != nil {
		return nil
	}
	return learned.Ranges
}

// learnedCement は、モデルがそのセメントを学習しているか（モデルの mixes は、軽量骨材・セメント・比・水セメント比・空気量の並び）。
func learnedCement(model *PredictionModel, cement string) bool {
	var learned struct{ Mixes [][]any }
	if json.Unmarshal(model.Model, &learned) != nil {
		return false
	}
	return slices.ContainsFunc(learned.Mixes, func(mix []any) bool { return len(mix) > 1 && mix[1] == cement })
}

// trainFirst は、学習データだけで最初のモデルを作って保存する。
func (p *predictionService) trainFirst(ctx context.Context, rows []TrainingRow) error {
	if len(rows) == 0 {
		return providerFailure(errPredictionUnavailable, "no_training_data")
	}
	started := time.Now()
	trained, err := p.predictor.train(ctx, rows, nil)
	if err != nil {
		return err
	}
	model := newPredictionModel{
		Name: predictionModelName, Version: predictionFirstVersion, MixTypeID: guideTypeID, Model: trained.Model,
		Description: trainedDescription(rows, nil), Targets: trained.targets(), Activate: true,
	}
	// もう 1 つの API のプロセスが先に保存していたら、そちらを使う
	if err := p.store.SavePredictionModel(ctx, model); err != nil && !errors.Is(err, errDuplicate) {
		return err
	}
	p.logf("予測のモデルを学習しました（%s, %s）", model.Description, time.Since(started).Round(time.Millisecond))
	return nil
}

// remembered は、その条件の、覚えている結果。
func (p *predictionService) remembered(key resultKey) (PredictionResult, bool) {
	p.mu.Lock()
	entry := p.results[key]
	p.mu.Unlock()
	if entry == nil {
		return PredictionResult{}, false
	}
	return entry.fresh(p.now)
}

// entryOf は、その条件の結果の置き場所。いっぱいなら、どれか 1 つを忘れてから作る。
func (p *predictionService) entryOf(key resultKey) *cached[PredictionResult] {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.results[key]
	if entry == nil {
		if len(p.results) >= maxRememberedPredictions {
			for old := range p.results {
				delete(p.results, old)
				break
			}
		}
		entry = &cached[PredictionResult]{}
		p.results[key] = entry
	}
	return entry
}

// predict は、覚えている結果があれば返し、なければ計算する（limited）。
func (p *predictionService) predict(ctx context.Context, client string, ref ReferenceData, mix predictorMix) (PredictionResult, error) {
	if model, ok := p.model.fresh(p.now); ok {
		if result, ok := p.remembered(resultKey{modelID: model.ID, mix: mix}); ok {
			return result, nil
		}
	}
	return limited(ctx, p, client, func(ctx context.Context) (PredictionResult, error) {
		model, err := p.currentModel(ctx)
		if err != nil {
			return PredictionResult{}, err
		}
		return p.entryOf(resultKey{modelID: model.ID, mix: mix}).get(ctx, p.now, cacheTTL, func(ctx context.Context) (PredictionResult, error) {
			return p.compute(ctx, model, ref, mix)
		})
	})
}

// predictGrids は、格子の予測（queries と同じ順。学習していない骨材は空）。覚えていない格子があるときだけ、全部で 1 回と数えて計算する（limited）。
func (p *predictionService) predictGrids(ctx context.Context, client string, queries []gridQuery) ([][]gridPoint, error) {
	found := make([][]gridPoint, len(queries))
	if model, ok := p.model.fresh(p.now); ok {
		remembered := 0
		for i, q := range queries {
			if points, ok := p.gridOf(model, q).fresh(p.now); ok {
				found[i] = points
				remembered++
			}
		}
		if remembered == len(queries) {
			return found, nil
		}
	}
	return limited(ctx, p, client, func(ctx context.Context) ([][]gridPoint, error) {
		model, err := p.currentModel(ctx)
		if err != nil {
			return nil, err
		}
		learned := learnedRanges(model)
		found := make([][]gridPoint, len(queries))
		for i, q := range queries {
			found[i], err = p.gridOf(model, q).get(ctx, p.now, cacheTTL, func(ctx context.Context) ([]gridPoint, error) {
				return p.computeGrid(ctx, model, q, q.mixes(learned[q.aggregate]))
			})
			if err != nil {
				return nil, err
			}
		}
		return found, nil
	})
}

// gridOf は、その格子の結果の置き場所。
func (p *predictionService) gridOf(model *PredictionModel, q gridQuery) *cached[[]gridPoint] {
	key := gridKey{modelID: model.ID, aggregate: q.aggregate, cement: q.cement, curing: q.curing, ageDays: q.ageDays}
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.grids[key]
	if entry == nil {
		entry = &cached[[]gridPoint]{}
		p.grids[key] = entry
	}
	return entry
}

// computeGrid は、predictor に、格子をまとめて計算させる。
func (p *predictionService) computeGrid(ctx context.Context, model *PredictionModel, q gridQuery, mixes [][3]float64) ([]gridPoint, error) {
	if len(mixes) == 0 {
		return nil, nil
	}
	found, err := p.predictor.predictMany(ctx, predictorGrid{
		Model: model.Model, Aggregate: q.aggregate, Cement: q.cement, Curing: q.curing, AgeDays: q.ageDays,
		Properties: []string{metricStrength, metricConductivity}, Mixes: mixes,
	})
	if err != nil {
		return nil, err
	}
	points := make([]gridPoint, len(mixes))
	for i, mix := range mixes {
		strength, conductivity := found[metricStrength][i], found[metricConductivity][i]
		points[i] = gridPoint{
			ratio: mix[0], waterCement: mix[1], air: mix[2],
			strength:     predictedRange{value: strength[0], low: strength[1], high: strength[2]},
			conductivity: predictedRange{value: conductivity[0], low: conductivity[1], high: conductivity[2]},
		}
	}
	return points, nil
}

// limited は、連打を数えてから計算する。client は、連打を数える単位（anonymousKey）。続けて計算させすぎなら *chatTooFast。
// 待つのは ctx の期限まで。計算は続けて結果を覚えるので、もう一度試したときに使える。
func limited[T any](ctx context.Context, p *predictionService, client string, compute func(context.Context) (T, error)) (T, error) {
	var zero T
	release, err := p.limiter.acquire(client)
	if err != nil {
		return zero, err
	}
	type outcome struct {
		result T
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		out := outcome{err: errLoadAborted}
		defer func() {
			// 要求とは別の goroutine なので、panic をここで止める（API を落とさない）
			if recovered := recover(); recovered != nil {
				p.logf("予測の計算の panic (%T)", recovered)
			}
			release()
			done <- out
		}()
		out.result, out.err = compute(ctx)
	}()
	select {
	case out := <-done:
		if errors.Is(out.err, context.DeadlineExceeded) || errors.Is(out.err, context.Canceled) {
			out.err = providerFailure(errPredictionUnavailable, "timeout")
		}
		return out.result, out.err
	case <-ctx.Done():
		return zero, providerFailure(errPredictionUnavailable, "timeout")
	}
}

// compute は、predictor に計算させて、応答の形にする。
func (p *predictionService) compute(ctx context.Context, model *PredictionModel, ref ReferenceData, mix predictorMix) (PredictionResult, error) {
	found, err := p.predictor.predict(ctx, model.Model, mix)
	if err != nil {
		return PredictionResult{}, err
	}
	result := PredictionResult{Model: *model, OutOfRange: orEmpty(found.OutOfRange), Predictions: []PredictedValue{}}
	for i := range result.OutOfRange {
		item := &result.OutOfRange[i]
		if item.Item == "air_pct" {
			item.Item = "air_content_pct" // 受け取る本文と同じ名前にする
		}
	}
	for _, row := range found.Predictions {
		curing := slices.IndexFunc(ref.CuringConditions, func(c CuringCondition) bool { return c.Name == row.Curing })
		property := slices.IndexFunc(ref.Properties, func(x Property) bool { return x.Name == predictorProperties[row.Property] })
		if curing < 0 || property < 0 {
			return PredictionResult{}, providerFailure(errPredictionUnavailable, "bad_response")
		}
		result.Predictions = append(result.Predictions, PredictedValue{
			CuringConditionID: ref.CuringConditions[curing].ID, PropertyID: ref.Properties[property].ID, AgeDays: row.AgeDays,
			Value: row.Value, Low: row.Low, High: row.High,
		})
	}
	return result, nil
}

// rounded は、POST /api/predictions で返す、小数 3 桁（測定結果の列と同じ桁）の写し。覚えている値は、丸めずに残す（チャットは、表示の桁へ 1 回だけ丸める）。
func (r PredictionResult) rounded() PredictionResult {
	r.OutOfRange, r.Predictions = slices.Clone(r.OutOfRange), slices.Clone(r.Predictions)
	for i := range r.OutOfRange {
		item := &r.OutOfRange[i]
		item.Value, item.Low, item.High = round3(item.Value), round3(item.Low), round3(item.High)
	}
	for i := range r.Predictions {
		row := &r.Predictions[i]
		row.Value, row.Low, row.High = round3(row.Value), round3(row.Low), round3(row.High)
	}
	return r
}

/* ---------- 経路 ---------- */

// readNewPrediction は本文の JSON を読む。5 項目とも必須（空気量のほかは、0 も受け付けない）。
func readNewPrediction(w http.ResponseWriter, r *http.Request) (NewPrediction, bool) {
	var input NewPrediction
	within := func(v, max float64) bool { return v > 0 && v < max }
	ok := readJSON(w, r, 1024, &input) && within(input.VolumeRatio, 100) && within(input.WaterCementPct, 1000) &&
		input.AirContentPct != nil && *input.AirContentPct >= 0 && *input.AirContentPct < 100
	return input, ok
}

func (s *server) createPrediction(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	input, ok := readNewPrediction(w, r)
	if !ok {
		writeError(w, http.StatusBadRequest, "入力が正しくありません")
		return
	}
	if s.predictions == nil {
		writeError(w, http.StatusServiceUnavailable, "予測が設定されていません")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), predictionTimeout)
	defer cancel()
	result, err := s.predict(ctx, anonymousKey(r), input)
	var fast *chatTooFast
	switch {
	case errors.As(err, &fast):
		setRetryAfter(w, fast.retry)
		writeError(w, http.StatusTooManyRequests, "続けて予測しすぎです。しばらくしてから、もう一度試してください")
	case errors.Is(err, errUnpredictable):
		writeError(w, http.StatusBadRequest, "この材料の組み合わせは、予測できません")
	case errors.Is(err, errPredictionUnavailable):
		s.logf("予測できません reason=%s", providerReason(err))
		writeError(w, http.StatusServiceUnavailable, "いま予測を使えません。しばらくしてから、もう一度試してください")
	default:
		s.respond(w, r, result.rounded(), err)
	}
}

func (s *server) predict(ctx context.Context, client string, input NewPrediction) (PredictionResult, error) {
	materials, err := s.store.Materials(ctx, nil)
	if err != nil {
		return PredictionResult{}, err
	}
	// predictor は、材料を名前で見分ける
	nameOf := func(id int, is func(*Material) bool) string {
		if i := slices.IndexFunc(materials, func(m Material) bool { return m.ID == id && is(&m) }); i >= 0 {
			return materials[i].Name
		}
		return ""
	}
	mix := predictorMix{
		Aggregate: nameOf(input.AggregateID, isLightweight), Cement: nameOf(input.CementID, isCement),
		VolumeRatio: input.VolumeRatio, WaterCementPct: input.WaterCementPct, AirPct: *input.AirContentPct,
	}
	if mix.Aggregate == "" || mix.Cement == "" {
		return PredictionResult{}, errUnpredictable
	}
	ref, err := s.store.ReferenceData(ctx)
	if err != nil {
		return PredictionResult{}, err
	}
	return s.predictions.predict(ctx, client, ref, mix)
}
