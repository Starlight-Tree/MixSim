package main

// POST /api/predictions。断熱コンクリートの配合から、物性の予測値・95% の幅・モデルの誤差・範囲外の項目を返す（docs/api.md「予測」）。
//   - 計算は predictor（Python）。DB の読み書きは、ここ（Go）だけがする。
//   - 学習したモデルが DB に無ければ、最初の予測のときに、学習データ（training_mixes・training_results）で 1 回学習して保存する。
//   - モデルは、API のプロセスが覚える。predictor が止まっていても、呼ばれる回数で DB への問い合わせは増えない。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// predictionTimeout は、1 回の予測の全体の上限（チャットの chatTotalTimeout と同じ考え。WriteTimeout の 30 秒より短く）。
const predictionTimeout = 22 * time.Second

// 最初に学習するモデルの名前と版。
const (
	predictionModelName    = "ガウス過程"
	predictionFirstVersion = "1"
)

// predictionBasis は、DB にある、いちばん新しいモデル（無ければ nil）と学習データ。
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
}

// predictionService は、予測の設定。nil は未設定（予測は 503）。
type predictionService struct {
	store     predictionStore
	predictor *predictorClient
	logf      func(string, ...any)
	now       func() time.Time
	basis     cached[predictionBasis]
	model     cached[*PredictionModel]
}

func newPredictionService(store predictionStore, predictor *predictorClient, logf func(string, ...any)) *predictionService {
	return &predictionService{store: store, predictor: predictor, logf: logf, now: time.Now}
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

// trainFirst は、学習データだけで最初のモデルを作って保存する。
func (p *predictionService) trainFirst(ctx context.Context, rows []TrainingRow) error {
	if len(rows) == 0 {
		return providerFailure(errPredictionUnavailable, "no_training_data")
	}
	started := time.Now()
	trained, err := p.predictor.train(ctx, rows)
	if err != nil {
		return err
	}
	mixes := map[int]bool{}
	for _, row := range rows {
		mixes[row.MixNo] = true
	}
	model := newPredictionModel{
		Name: predictionModelName, Version: predictionFirstVersion, MixTypeID: guideTypeID, Model: trained.Model,
		Description: fmt.Sprintf("断熱コンクリートの架空の学習データ %d 配合で学習", len(mixes)),
	}
	for key, score := range trained.Scores {
		model.Targets = append(model.Targets, newPredictionTarget{
			Property: predictorProperties[key], MeanError: score.Error, MeanErrorPct: score.ErrorPct, InRangePct: score.InRangePct,
		})
	}
	// もう 1 つの API のプロセスが先に保存していたら、そちらを使う
	if err := p.store.SavePredictionModel(ctx, model); err != nil && !errors.Is(err, errDuplicate) {
		return err
	}
	p.logf("予測のモデルを学習しました（%d 配合, %s）", len(mixes), time.Since(started).Round(time.Millisecond))
	return nil
}

func (p *predictionService) predict(ctx context.Context, ref ReferenceData, mix predictorMix) (PredictionResult, error) {
	model, err := p.currentModel(ctx)
	if err != nil {
		return PredictionResult{}, err
	}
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
		item.Value, item.Low, item.High = round3(item.Value), round3(item.Low), round3(item.High)
	}
	for _, row := range found.Predictions {
		curing := slices.IndexFunc(ref.CuringConditions, func(c CuringCondition) bool { return c.Name == row.Curing })
		property := slices.IndexFunc(ref.Properties, func(x Property) bool { return x.Name == predictorProperties[row.Property] })
		if curing < 0 || property < 0 {
			return PredictionResult{}, providerFailure(errPredictionUnavailable, "bad_response")
		}
		result.Predictions = append(result.Predictions, PredictedValue{
			CuringConditionID: ref.CuringConditions[curing].ID, PropertyID: ref.Properties[property].ID, AgeDays: row.AgeDays,
			Value: round3(row.Value), Low: round3(row.Low), High: round3(row.High),
		})
	}
	return result, nil
}

// round3 は、小数 3 桁（測定結果の列と同じ桁）。
func round3(v float64) float64 { return jsRound(v*1000) / 1000 }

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
	result, err := s.predict(ctx, input)
	switch {
	case errors.Is(err, errUnpredictable):
		writeError(w, http.StatusBadRequest, "この材料の組み合わせは、予測できません")
	case errors.Is(err, errPredictionUnavailable):
		s.logf("予測できません reason=%s", providerReason(err))
		writeError(w, http.StatusServiceUnavailable, "いま予測を使えません。しばらくしてから、もう一度試してください")
	default:
		s.respond(w, r, result, err)
	}
}

func (s *server) predict(ctx context.Context, input NewPrediction) (PredictionResult, error) {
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
	return s.predictions.predict(ctx, ref, mix)
}
