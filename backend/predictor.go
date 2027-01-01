package main

// 予測のサービス（predictor/。Python）の呼び出し。学習データとモデルを毎回渡して、計算だけを頼む（predictor は DB にも秘密にもつながらない）。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"cloud.google.com/go/compute/metadata"
)

var (
	// errPredictionUnavailable は、いま予測できないとき（ログ用の理由は providerReason で読む）。
	errPredictionUnavailable = errors.New("予測できません")
	// errUnpredictable は、その配合を予測できないとき（学習していない材料など）。
	errUnpredictable = errors.New("この配合は予測できません")
)

// predictorMaxResponse は、応答の大きさの上限（モデルは約 8 KB、格子の予測は骨材 1 つで約 0.5 MB）。
const predictorMaxResponse = 1 << 20

// TrainingRow は、学習データの 1 行（配合 × 養生 × 材齢）。JSON の名前は predictor/data/training.csv の列と同じ。
type TrainingRow struct {
	MixNo                int     `json:"mix_no" db:"mix_no"`
	Aggregate            string  `json:"aggregate" db:"aggregate"`
	Cement               string  `json:"cement" db:"cement"`
	VolumeRatio          float64 `json:"volume_ratio" db:"volume_ratio"`
	WaterCementPct       float64 `json:"water_cement_pct" db:"water_cement_pct"`
	AirPct               float64 `json:"air_pct" db:"air_pct"`
	AbsorbedWaterKgPerM3 float64 `json:"absorbed_water_kg_per_m3" db:"absorbed_water_kg_per_m3"`
	Curing               string  `json:"curing" db:"curing"`
	AgeDays              int     `json:"age_days" db:"age_days"`
	Gravity              float64 `json:"gravity" db:"gravity"`
	Conductivity         float64 `json:"conductivity" db:"conductivity"`
	Strength             float64 `json:"strength" db:"strength"`
}

// predictorProperties は、predictor の物性の名前と、properties の名前。
var predictorProperties = map[string]string{
	"gravity": measureGravityProperty, "conductivity": measureConductivityProp, "strength": measureStrengthProperty,
}

// predictorTrained は、/train の応答。
type predictorTrained struct {
	Model  json.RawMessage `json:"model"`
	Scores map[string]struct {
		Error      float64 `json:"error"`
		ErrorPct   float64 `json:"error_pct"`
		InRangePct float64 `json:"in_range_pct"`
	} `json:"scores"`
}

// predictorMix は、/predict に渡す配合。
type predictorMix struct {
	Aggregate      string  `json:"aggregate"`
	Cement         string  `json:"cement"`
	VolumeRatio    float64 `json:"volume_ratio"`
	WaterCementPct float64 `json:"water_cement_pct"`
	AirPct         float64 `json:"air_pct"`
}

// predictorPrediction は、/predict の応答。
type predictorPrediction struct {
	OutOfRange  []PredictionRange `json:"out_of_range"`
	Predictions []struct {
		Curing   string  `json:"curing"`
		AgeDays  int     `json:"age_days"`
		Property string  `json:"property"`
		Value    float64 `json:"value"`
		Low      float64 `json:"low"`
		High     float64 `json:"high"`
	} `json:"predictions"`
}

// predictorGrid は、/predict-many に渡す格子。材料・養生・材齢は 1 つで、mixes は容積比・水セメント比・空気量。
type predictorGrid struct {
	Model      json.RawMessage `json:"model"`
	Aggregate  string          `json:"aggregate"`
	Cement     string          `json:"cement"`
	Curing     string          `json:"curing"`
	AgeDays    int             `json:"age_days"`
	Properties []string        `json:"properties"`
	Mixes      [][3]float64    `json:"mixes"`
}

type predictorClient struct {
	baseURL string
	http    *http.Client
	token   func(context.Context) (string, error) // 呼び出しに付ける ID トークン。nil なら付けない
}

func newPredictorClient(baseURL string) *predictorClient {
	return &predictorClient{baseURL: baseURL, http: newProviderHTTPClient(nil, cacheLoadTimeout, predictorMaxResponse)}
}

// cloudRunToken は、Cloud Run の predictor が呼び出し元を確かめるための ID トークンを、メタデータサーバーから取る（使い回しは、メタデータサーバーがする）。
func cloudRunToken(audience string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		return metadata.GetWithContext(ctx, "instance/service-accounts/default/identity?audience="+url.QueryEscape(audience))
	}
}

// train は、学習データと、画面から登録した値（なければ nil）で学習する。
func (c *predictorClient) train(ctx context.Context, rows, registered []TrainingRow) (out predictorTrained, err error) {
	body := map[string]any{"rows": rows}
	if len(registered) > 0 {
		body["registered"] = registered
	}
	err = c.call(ctx, "/train", body, &out)
	if err == nil && len(out.Scores) != len(predictorProperties) {
		err = providerFailure(errPredictionUnavailable, "bad_response")
	}
	return out, err
}

func (c *predictorClient) predict(ctx context.Context, model json.RawMessage, mix predictorMix) (out predictorPrediction, err error) {
	err = c.call(ctx, "/predict", map[string]any{"model": model, "mix": mix}, &out)
	return out, err
}

// predictMany は、格子をまとめて予測する。物性ごとに、mixes と同じ順の {予測値, 95% の幅の下, 上}。
func (c *predictorClient) predictMany(ctx context.Context, grid predictorGrid) (map[string][][3]float64, error) {
	var out map[string][][3]float64
	if err := c.call(ctx, "/predict-many", grid, &out); err != nil {
		return nil, err
	}
	for _, property := range grid.Properties {
		if len(out[property]) != len(grid.Mixes) {
			return nil, providerFailure(errPredictionUnavailable, "bad_response")
		}
	}
	return out, nil
}

// call は、1 回呼んで、応答の JSON を out に入れる。再試行はしない。400 は配合の誤り、ほかの失敗はいま予測できないとき。
func (c *predictorClient) call(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != nil {
		token, err := c.token(ctx)
		if err != nil {
			return providerFailure(errPredictionUnavailable, "identity")
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		reason := "transport"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		}
		return providerFailure(errPredictionUnavailable, reason)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusBadRequest:
		return errUnpredictable
	case resp.StatusCode != http.StatusOK:
		return providerFailure(errPredictionUnavailable, "http_"+strconv.Itoa(resp.StatusCode))
	}
	if json.NewDecoder(resp.Body).Decode(out) != nil {
		return providerFailure(errPredictionUnavailable, "bad_response")
	}
	return nil
}
