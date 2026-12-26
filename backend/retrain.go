package main

// 予測モデルの学習し直し（GET・POST /api/prediction-models、POST /api/prediction-models/{id}/activate）。docs/api.md「学習し直し」。
//   - 学習に使うのは、架空の学習データと、画面から登録した断熱コンクリートの測定値（配合 × 養生 × 材齢の平均）。サンプルデータの測定値は使わない。
//   - 誤差は、どの版も、同じ架空の配合を隠して当てて測る（predictor の cross_validate）。だから、版どうしの誤差をそのまま比べられる。
//   - 使っている版より誤差が悪くなった物性があれば、保存だけして切り替えない。どの版にも、あとから切り替えられる。
// 使えるのは、登録できる人だけ（requireRegistrant）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

var (
	// errTraining は、ほかの学習（か、版の切り替え）が動いているとき。
	errTraining = errors.New("training")
	// errNothingNew は、登録した測定値が、いちばん新しい版の学習から変わっていないとき。
	errNothingNew = errors.New("nothing new")
)

// worseErrorPct は、悪くなったとみなす、誤差（ずれの割合の平均。小数 1 桁の表示の値）の増え方。
// 試算では、式どおりの値を足すと最大 0.04、強度を 2 倍に打ち間違えた 1 組で 0.24 増えた（2026-12-27）。
const worseErrorPct = 0.2

// PredictionVersion は、学習したモデルの 1 つの版。
type PredictionVersion struct {
	ID          int                `json:"id" db:"id"`
	Version     string             `json:"version" db:"version"`
	Description string             `json:"description" db:"description"`
	TrainedAt   time.Time          `json:"trained_at" db:"trained_at"`
	Active      bool               `json:"active" db:"active"`
	BatchCount  int                `json:"batch_count" db:"-"` // 学習に入れた、登録の記録の数
	Targets     []PredictionTarget `json:"targets" db:"-"`

	BatchIDs []int `json:"-" db:"batch_ids"`
}

// registeredValues は、画面から登録した断熱コンクリートの測定値。
type registeredValues struct {
	BatchIDs []int // 昇順
	Rows     []registeredRow
}

// registeredRow は、登録した値の平均（配合 × 養生 × 材齢。1 本ずつ同じ重み）。
type registeredRow struct {
	MixID        int     `db:"mix_id"`
	CuringID     int     `db:"curing_condition_id"`
	Curing       string  `db:"curing"`
	AgeDays      int     `db:"age_days"`
	Gravity      float64 `db:"gravity"`
	Conductivity float64 `db:"conductivity"`
	Strength     float64 `db:"strength"`
	// 1 m³ の軽量骨材が吸った水（kg）。学習データと同じ列
	AbsorbedWaterKgPerM3 float64 `db:"absorbed_water_kg_per_m3"`
}

// mixPrediction は、登録の配合の予測（predictions の表の行）。
type mixPrediction struct {
	MixID, CuringID, PropertyID, AgeDays int
	Moisture                             string
	Value, Low, High                     float64
}

// PredictionSpan は、予測値と 95% の幅。
type PredictionSpan struct {
	Value float64 `json:"value"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

// RetrainedRow は、登録した値の平均と、前の版・新しい版の予測。
type RetrainedRow struct {
	CuringConditionID int            `json:"curing_condition_id"`
	AgeDays           int            `json:"age_days"`
	PropertyID        int            `json:"property_id"`
	Measured          float64        `json:"measured"`
	Before            PredictionSpan `json:"before"`
	After             PredictionSpan `json:"after"`
}

type RetrainedMix struct {
	MixID int            `json:"mix_id"`
	Rows  []RetrainedRow `json:"rows"`
}

// RetrainResult は、POST /api/prediction-models の応答。
type RetrainResult struct {
	Model    PredictionVersion `json:"model"`
	Previous PredictionVersion `json:"previous"` // 学習の前に使っていた版
	Switched bool              `json:"switched"`
	Worse    []int             `json:"worse"` // 悪くなった物性の id
	Mixes    []RetrainedMix    `json:"mixes"` // 登録した値がある配合だけ
}

/* ---------- 計算 ---------- */

// trainingRows は、登録した値を、学習データと同じ形にする。比・水セメント比・空気量は、予測のときに入れる値と同じ（空気量は配合の目標）。
func (v registeredValues) trainingRows(d *chatData) ([]TrainingRow, error) {
	bases := d.predictionBases()
	rows := []TrainingRow{}
	for _, r := range v.Rows {
		i := slices.IndexFunc(bases, func(b predictionBase) bool { return b.mix.ID == r.MixID })
		if i < 0 {
			return nil, errors.New("登録した測定値の配合を読めません")
		}
		mix := baseInput(bases[i])
		rows = append(rows, TrainingRow{
			MixNo: r.MixID, Aggregate: mix.Aggregate, Cement: mix.Cement, VolumeRatio: mix.VolumeRatio, WaterCementPct: mix.WaterCementPct, AirPct: mix.AirPct,
			AbsorbedWaterKgPerM3: r.AbsorbedWaterKgPerM3, Curing: r.Curing, AgeDays: r.AgeDays,
			Gravity: r.Gravity, Conductivity: r.Conductivity, Strength: r.Strength,
		})
	}
	return rows, nil
}

// baseInput は、登録の配合を、そのまま予測するときの入力。
func baseInput(b predictionBase) predictorMix {
	return predictorMix{Aggregate: b.light.Name, Cement: b.cement.Name, VolumeRatio: b.ratio, WaterCementPct: b.waterCement, AirPct: b.mix.AirContentPct}
}

// worseProperties は、使っている版より誤差が悪くなった物性の id。
func worseProperties(before, after []PredictionTarget) []int {
	worse := []int{}
	for _, a := range after {
		i := slices.IndexFunc(before, func(b PredictionTarget) bool { return b.PropertyID == a.PropertyID })
		if i < 0 || a.MeanErrorPct-before[i].MeanErrorPct > worseErrorPct-planEpsilon {
			worse = append(worse, a.PropertyID)
		}
	}
	return worse
}

// changedBatches は、学習に入れた記録と、いまの登録で、片方にしかない記録の数。
func changedBatches(learned, registered []int) int {
	count := 0
	for _, pair := range [][2][]int{{learned, registered}, {registered, learned}} {
		for _, id := range pair[0] {
			if !slices.Contains(pair[1], id) {
				count++
			}
		}
	}
	return count
}

// predictMixes は、登録の断熱コンクリート全部の予測。学習していない材料の配合は、入れない。
func (p *predictionService) predictMixes(ctx context.Context, model *PredictionModel, ref ReferenceData, bases []predictionBase) ([]mixPrediction, error) {
	var out []mixPrediction
	for _, b := range bases {
		found, err := p.compute(ctx, model, ref, baseInput(b))
		if errors.Is(err, errUnpredictable) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, v := range found.Predictions {
			moisture := measureGravityMoisture // 比重と熱伝導率は絶乾
			if slices.ContainsFunc(ref.Properties, func(x Property) bool { return x.ID == v.PropertyID && x.Name == measureStrengthProperty }) {
				moisture = strengthMoisture(v.CuringConditionID)
			}
			out = append(out, mixPrediction{
				MixID: b.mix.ID, CuringID: v.CuringConditionID, PropertyID: v.PropertyID, AgeDays: v.AgeDays, Moisture: moisture,
				Value: round3(v.Value), Low: round3(v.Low), High: round3(v.High),
			})
		}
	}
	return out, nil
}

// compared は、登録した値と、前の版・新しい版の予測を並べる。
func (v registeredValues) compared(ref ReferenceData, before, after []mixPrediction) []RetrainedMix {
	mixes := []RetrainedMix{}
	spanOf := func(list []mixPrediction, r registeredRow, property int) (PredictionSpan, bool) {
		i := slices.IndexFunc(list, func(p mixPrediction) bool {
			return p.MixID == r.MixID && p.CuringID == r.CuringID && p.AgeDays == r.AgeDays && p.PropertyID == property
		})
		if i < 0 {
			return PredictionSpan{}, false
		}
		return PredictionSpan{Value: list[i].Value, Low: list[i].Low, High: list[i].High}, true
	}
	for _, r := range v.Rows {
		if len(mixes) == 0 || mixes[len(mixes)-1].MixID != r.MixID {
			mixes = append(mixes, RetrainedMix{MixID: r.MixID, Rows: []RetrainedRow{}})
		}
		last := &mixes[len(mixes)-1]
		measured := map[string]float64{measureStrengthProperty: r.Strength, measureGravityProperty: r.Gravity, measureConductivityProp: r.Conductivity}
		for _, metric := range predictionMetrics {
			i := slices.IndexFunc(ref.Properties, func(x Property) bool { return x.Name == metric.property })
			if i < 0 {
				continue
			}
			property := ref.Properties[i].ID
			row := RetrainedRow{CuringConditionID: r.CuringID, AgeDays: r.AgeDays, PropertyID: property, Measured: round3(measured[metric.property])}
			var known, learned bool
			row.Before, known = spanOf(before, r, property)
			row.After, learned = spanOf(after, r, property)
			if known && learned {
				last.Rows = append(last.Rows, row)
			}
		}
	}
	return mixes
}

// retrain は、登録した値も入れて学習し、新しい版として保存する。誤差が悪くならなければ、その版に切り替える。同時に動くのは 1 つ（ほかは errTraining）。
func (p *predictionService) retrain(ctx context.Context, d *chatData, ref ReferenceData) (RetrainResult, error) {
	if !p.training.TryLock() {
		return RetrainResult{}, errTraining
	}
	defer p.training.Unlock()
	// ほかのプロセスが切り替えた版も使えるように、読み直す。版が 1 つもなければ、ここで最初の版を学習する
	p.forgetModel()
	active, err := p.currentModel(ctx)
	if err != nil {
		return RetrainResult{}, err
	}
	basis, err := p.loadBasis(ctx)
	if err != nil {
		return RetrainResult{}, err
	}
	versions, registered, err := p.store.PredictionVersions(ctx)
	if err != nil {
		return RetrainResult{}, err
	}
	current := slices.IndexFunc(versions, func(v PredictionVersion) bool { return v.ID == active.ID })
	if current < 0 {
		return RetrainResult{}, errors.New("使っている版がありません")
	}
	if changedBatches(versions[0].BatchIDs, registered.BatchIDs) == 0 {
		return RetrainResult{}, errNothingNew
	}
	rows, err := registered.trainingRows(d)
	if err != nil {
		return RetrainResult{}, err
	}

	started := time.Now()
	trained, err := p.predictor.train(ctx, basis.Rows, rows)
	if err != nil {
		return RetrainResult{}, err
	}
	model := newPredictionModel{
		Name: predictionModelName, Version: strconv.Itoa(len(versions) + 1), MixTypeID: guideTypeID, Model: trained.Model, BatchIDs: registered.BatchIDs,
		Description: trainedDescription(basis.Rows, rows), Targets: trained.targets(),
	}
	previous := versions[current]
	after := make([]PredictionTarget, len(model.Targets))
	for i, target := range model.Targets {
		id := slices.IndexFunc(ref.Properties, func(x Property) bool { return x.Name == target.Property })
		if id < 0 {
			return RetrainResult{}, errors.New("物性がありません: " + target.Property)
		}
		after[i] = PredictionTarget{PropertyID: ref.Properties[id].ID, MeanErrorPct: jsRound(target.MeanErrorPct*10) / 10}
	}
	worse := worseProperties(previous.Targets, after)
	model.Activate = len(worse) == 0

	bases := d.predictionBases()
	before, err := p.predictMixes(ctx, active, ref, bases)
	if err != nil {
		return RetrainResult{}, err
	}
	if model.Predictions, err = p.predictMixes(ctx, &PredictionModel{Model: trained.Model}, ref, bases); err != nil {
		return RetrainResult{}, err
	}
	model.PreviousID, model.PreviousPredictions = previous.ID, before
	err = p.store.SavePredictionModel(ctx, model)
	p.forgetModel()
	if errors.Is(err, errDuplicate) {
		return RetrainResult{}, errTraining // もう 1 つの API のプロセスが、同じ番号の版を先に保存した
	}
	if err != nil {
		return RetrainResult{}, err
	}
	p.logf("予測のモデルを学習し直しました（版 %s, 登録の記録 %d 件, 切り替え %t, %s）", model.Version, len(registered.BatchIDs), model.Activate, time.Since(started).Round(time.Millisecond))

	versions, _, err = p.store.PredictionVersions(ctx)
	if err != nil {
		return RetrainResult{}, err
	}
	result := RetrainResult{Previous: previous, Switched: model.Activate, Worse: worse, Mixes: registered.compared(ref, before, model.Predictions)}
	for _, v := range versions {
		switch {
		case v.Version == model.Version:
			result.Model = v
		case v.ID == previous.ID:
			result.Previous = v
		}
	}
	return result, nil
}

// forgetModel は、覚えているモデルを捨てる（次の予測で、使う版を読み直す）。予測の結果は版ごとに覚えているので、捨てない。
func (p *predictionService) forgetModel() {
	p.basis.forget()
	p.model.forget()
}

// trainedDescription は、版の説明。
func trainedDescription(rows, registered []TrainingRow) string {
	count := func(rows []TrainingRow) int {
		mixes := map[int]bool{}
		for _, row := range rows {
			mixes[row.MixNo] = true
		}
		return len(mixes)
	}
	text := fmt.Sprintf("断熱コンクリートの架空の学習データ %d 配合", count(rows))
	if n := count(registered); n > 0 {
		text += fmt.Sprintf("と、登録した %d 配合", n)
	}
	return text + "で学習"
}

// targets は、物性ごとの誤差（保存する形）。
func (t predictorTrained) targets() []newPredictionTarget {
	var targets []newPredictionTarget
	for key, score := range t.Scores {
		targets = append(targets, newPredictionTarget{
			Property: predictorProperties[key], MeanError: score.Error, MeanErrorPct: score.ErrorPct, InRangePct: score.InRangePct,
		})
	}
	return targets
}

/* ---------- 経路 ---------- */

const textPredictionsUnavailable = "いま予測を使えません。しばらくしてから、もう一度試してください"

// predictionFailure は、版の経路の誤りの応答。
func (s *server) predictionFailure(w http.ResponseWriter, r *http.Request, err error) {
	conflict := func(code, detail string) {
		writeJSON(w, http.StatusConflict, map[string]string{"code": code, "detail": detail})
	}
	switch {
	case errors.Is(err, errTraining):
		conflict("training", "いま学習しています")
	case errors.Is(err, errNothingNew):
		conflict("unchanged", "登録した測定値は、いちばん新しい版の学習から変わっていません")
	case errors.Is(err, errPredictionUnavailable):
		s.logf("予測のモデルを使えません reason=%s", providerReason(err))
		writeError(w, http.StatusServiceUnavailable, textPredictionsUnavailable)
	case errors.Is(err, context.DeadlineExceeded):
		s.logf("予測のモデルを使えません reason=timeout")
		writeError(w, http.StatusServiceUnavailable, textPredictionsUnavailable)
	default:
		s.fail(w, r, err)
	}
}

// withPredictions は、予測が未設定なら 503 にする。
func (s *server) withPredictions(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.predictions == nil {
			writeError(w, http.StatusServiceUnavailable, "予測が設定されていません")
			return
		}
		next(w, r)
	}
}

// predictionModels は、版の一覧。登録できる人だけが呼ぶので、結果は覚えず、毎回 DB を 1 回読む（公開の経路と違い、呼ばれる回数は増えない）。
func (s *server) predictionModels(w http.ResponseWriter, r *http.Request) {
	// 版が 1 つもなければ、最初の版を学習してから返す
	active, err := s.predictions.currentModel(r.Context())
	if err != nil {
		s.predictionFailure(w, r, err)
		return
	}
	versions, registered, err := s.predictions.store.PredictionVersions(r.Context())
	if err != nil {
		s.predictionFailure(w, r, err)
		return
	}
	// 覚えているモデルでなく、DB の「使っている版」を見せる（ほかのプロセスが切り替えたときは、覚えた方を捨てる）
	pending := 0
	for _, v := range versions {
		if v.Active {
			pending = changedBatches(v.BatchIDs, registered.BatchIDs)
			if v.ID != active.ID {
				s.predictions.forgetModel()
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": versions, "pending": pending})
}

func (s *server) createPredictionModel(w http.ResponseWriter, r *http.Request) {
	// 途中で画面が閉じても、学習は最後まで続けて保存する
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), predictionTimeout)
	defer cancel()
	d, err := s.loadChatData(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ref, err := s.store.ReferenceData(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.predictions.retrain(ctx, d, ref)
	if err != nil {
		s.predictionFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *server) activatePredictionModel(w http.ResponseWriter, r *http.Request) {
	// 学習の途中で切り替えると、学習の完了が、選んだ版を上書きしてしまうので、断る
	if !s.predictions.training.TryLock() {
		s.predictionFailure(w, r, errTraining)
		return
	}
	defer s.predictions.training.Unlock()
	id, err := pathID(r)
	if err == nil {
		err = s.predictions.store.ActivatePredictionModel(r.Context(), id)
		s.predictions.forgetModel() // 失敗でも捨てる（確定の応答だけが届かないことがある）
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
