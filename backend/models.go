package main

// API の応答の形。列の名前は DB と同じ。値のない列は null で返し、省略しない。
// db タグは問い合わせの列名。db:"-" は、別の問い合わせの結果を後で入れる欄。

import "encoding/json"

/* ---------- 共通のデータ（GET /api/reference-data） ---------- */

type Company struct {
	ID   int    `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
}

type SpecItem struct {
	ID   int    `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
	Unit string `json:"unit" db:"unit"`
}

type MixDomain struct {
	ID   int    `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
}

type MixType struct {
	ID       int    `json:"id" db:"id"`
	Name     string `json:"name" db:"name"`
	DomainID int    `json:"domain_id" db:"domain_id"`
}

type CuringStep struct {
	CuringConditionID int      `json:"-" db:"curing_condition_id"`
	StepNo            int      `json:"step_no" db:"step_no"`
	Method            string   `json:"method" db:"method"`
	TemperatureC      float64  `json:"temperature_c" db:"temperature_c"`
	HumidityPct       *float64 `json:"humidity_pct" db:"humidity_pct"`
	DurationDays      *float64 `json:"duration_days" db:"duration_days"`
}

type CuringCondition struct {
	ID    int          `json:"id" db:"id"`
	Name  string       `json:"name" db:"name"`
	Steps []CuringStep `json:"steps" db:"-"`
}

type Property struct {
	ID   int    `json:"id" db:"id"`
	Name string `json:"name" db:"name"`
	Unit string `json:"unit" db:"unit"`
}

type DomainProperty struct {
	DomainID     int `json:"domain_id" db:"domain_id"`
	PropertyID   int `json:"property_id" db:"property_id"`
	DisplayOrder int `json:"display_order" db:"display_order"`
}

type TestMethod struct {
	ID         int    `json:"id" db:"id"`
	PropertyID int    `json:"property_id" db:"property_id"`
	Name       string `json:"name" db:"name"`
}

type ReferenceData struct {
	Companies        []Company         `json:"companies"`
	SpecItems        []SpecItem        `json:"spec_items"`
	MixDomains       []MixDomain       `json:"mix_domains"`
	MixTypes         []MixType         `json:"mix_types"`
	CuringConditions []CuringCondition `json:"curing_conditions"`
	Properties       []Property        `json:"properties"`
	DomainProperties []DomainProperty  `json:"domain_properties"`
	TestMethods      []TestMethod      `json:"test_methods"`
}

/* ---------- 材料（GET /api/materials） ---------- */

// NewMaterial は POST /api/materials で受け取る本文。
type NewMaterial struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	NameKana string `json:"name_kana"`
}

type MaterialPackage struct {
	ID            int      `json:"id" db:"id"`
	MaterialID    int      `json:"-" db:"material_id"`
	SupplierID    *int     `json:"supplier_id" db:"supplier_id"`
	PackageType   string   `json:"package_type" db:"package_type"`
	ContentAmount float64  `json:"content_amount" db:"content_amount"`
	ContentUnit   string   `json:"content_unit" db:"content_unit"`
	PriceYen      int      `json:"price_yen" db:"price_yen"`
	PriceDate     string   `json:"price_date" db:"price_date"`
	YenPerKg      *float64 `json:"yen_per_kg" db:"yen_per_kg"`
}

type MaterialSpec struct {
	MaterialID int     `json:"-" db:"material_id"`
	SpecItemID int     `json:"spec_item_id" db:"spec_item_id"`
	Value      float64 `json:"value" db:"value"`
	SourceType string  `json:"source_type" db:"source_type"`
}

type Grading struct {
	MaterialID int     `json:"-" db:"material_id"`
	SieveMm    float64 `json:"sieve_mm" db:"sieve_mm"`
	PassingPct float64 `json:"passing_pct" db:"passing_pct"`
}

type GradingSummary struct {
	MaterialID      int      `json:"-" db:"material_id"`
	MaxSizeMm       *float64 `json:"max_size_mm" db:"max_size_mm"`
	FinenessModulus *float64 `json:"fineness_modulus" db:"fineness_modulus"`
}

type MaterialImage struct {
	ID             int    `json:"id" db:"id"`
	MaterialID     int    `json:"-" db:"material_id"`
	PackageID      *int   `json:"package_id" db:"package_id"`
	Kind           string `json:"kind" db:"kind"`
	FilePath       string `json:"file_path" db:"file_path"`
	Caption        string `json:"caption" db:"caption"`
	Credit         string `json:"credit" db:"credit"`
	IsIllustration bool   `json:"is_illustration" db:"is_illustration"`
}

type Material struct {
	ID                int               `json:"id" db:"id"`
	Name              string            `json:"name" db:"name"`
	Category          string            `json:"category" db:"category"`
	ManufacturerID    *int              `json:"manufacturer_id" db:"manufacturer_id"`
	SpecificGravity   *float64          `json:"specific_gravity" db:"specific_gravity"`
	BulkDensityKgPerL *float64          `json:"bulk_density_kg_per_l" db:"bulk_density_kg_per_l"`
	Description       *string           `json:"description" db:"description"`
	Summary           *string           `json:"summary" db:"summary"`
	NameKana          string            `json:"name_kana" db:"name_kana"`
	Packages          []MaterialPackage `json:"packages" db:"-"`
	Specs             []MaterialSpec    `json:"specs" db:"-"`
	Gradings          []Grading         `json:"gradings" db:"-"`
	GradingSummary    *GradingSummary   `json:"grading_summary" db:"-"`
	Images            []MaterialImage   `json:"images" db:"-"`
}

/* ---------- 配合（GET /api/mixes） ---------- */

type MixMaterial struct {
	MixID      int     `json:"-" db:"mix_id"`
	MaterialID int     `json:"material_id" db:"material_id"`
	Ratio      float64 `json:"ratio" db:"ratio"`
	// 練り上がり直後の 1 m³ の量。練混ぜの記録がなければ null
	UnitKgPerM3 *float64 `json:"unit_kg_per_m3" db:"unit_kg_per_m3"`
}

type BatchMaterial struct {
	BatchID    int      `json:"-" db:"batch_id"`
	MaterialID int      `json:"material_id" db:"material_id"`
	Amount     float64  `json:"amount" db:"amount"`
	Unit       string   `json:"unit" db:"unit"`
	MassKg     *float64 `json:"mass_kg" db:"mass_kg"`
	// 計量時の含水率
	MoisturePct *float64 `json:"moisture_pct" db:"moisture_pct"`
}

type BatchResult struct {
	BatchID      int     `json:"-" db:"batch_id"`
	TestMethodID int     `json:"test_method_id" db:"test_method_id"`
	Value        float64 `json:"value" db:"value"`
}

type Specimen struct {
	ID                int    `json:"id" db:"id"`
	BatchID           int    `json:"-" db:"batch_id"`
	CuringConditionID int    `json:"curing_condition_id" db:"curing_condition_id"`
	SpecimenNo        int    `json:"specimen_no" db:"specimen_no"`
	Shape             string `json:"shape" db:"shape"`
}

type Batch struct {
	ID               int             `json:"id" db:"id"`
	MixID            int             `json:"-" db:"mix_id"`
	BatchNo          int             `json:"batch_no" db:"batch_no"`
	MixedOn          string          `json:"mixed_on" db:"mixed_on"`
	RoomTemperatureC *float64        `json:"room_temperature_c" db:"room_temperature_c"`
	FreshVolumeL     *float64        `json:"fresh_volume_l" db:"fresh_volume_l"`
	AbsorbedWaterKg  *float64        `json:"absorbed_water_kg" db:"absorbed_water_kg"`
	Materials        []BatchMaterial `json:"materials" db:"-"`
	Results          []BatchResult   `json:"results" db:"-"`
	Specimens        []Specimen      `json:"specimens" db:"-"`
	// 画面から登録した記録（取り消せる）。サンプルデータでは項目を出さない
	Registered bool `json:"registered,omitempty" db:"registered"`
}

type Mix struct {
	ID            int           `json:"id" db:"id"`
	Name          string        `json:"name" db:"name"`
	BaseMixID     *int          `json:"base_mix_id" db:"base_mix_id"`
	Description   *string       `json:"description" db:"description"`
	AirContentPct float64       `json:"air_content_pct" db:"air_content_pct"`
	Status        string        `json:"status" db:"status"`
	MixTypeID     int           `json:"mix_type_id" db:"mix_type_id"`
	Materials     []MixMaterial `json:"materials" db:"-"`
	Batches       []Batch       `json:"batches" db:"-"`
}

/* ---------- 供試体の測定結果（GET /api/test-results） ---------- */

type TestResult struct {
	ID               int      `json:"id" db:"id"`
	SpecimenID       int      `json:"specimen_id" db:"specimen_id"`
	TestMethodID     int      `json:"test_method_id" db:"test_method_id"`
	AgeDays          int      `json:"age_days" db:"age_days"`
	MoistureState    string   `json:"moisture_state" db:"moisture_state"`
	Value            float64  `json:"value" db:"value"`
	TestTemperatureC *float64 `json:"test_temperature_c" db:"test_temperature_c"`
}

/* ---------- 測定値の登録（POST /api/measurements） ---------- */

// NewMeasurement は POST /api/measurements で受け取る本文（1 回の練混ぜと、その供試体の測定値）。
type NewMeasurement struct {
	EntryID string    `json:"entry_id"` // 画面が入力ごとに作る UUID。同じ番号の 2 回目は登録しない
	MixID   *int      `json:"mix_id"`   // mix_id か new_mix の、どちらか 1 つ
	NewMix  *NewMix   `json:"new_mix"`
	Batch   NewBatch  `json:"batch"`
	Tests   []NewTest `json:"tests"`
}

// NewMix は、一緒に登録する新しい配合（断熱コンクリートだけ）。
type NewMix struct {
	Name           string  `json:"name"`
	AggregateID    int     `json:"aggregate_id"` // 軽量骨材
	CementID       int     `json:"cement_id"`
	Ratio          float64 `json:"ratio"` // P:C・B:C（かさ容積の比。セメントが 1）
	WaterCementPct float64 `json:"water_cement_pct"`
	AirContentPct  float64 `json:"air_content_pct"`
}

type NewBatch struct {
	MixedOn       string      `json:"mixed_on"`
	FreshVolumeL  float64     `json:"fresh_volume_l"`
	Amounts       []NewAmount `json:"amounts"` // 配合の材料を全部
	SlumpCm       *float64    `json:"slump_cm"`
	AirContentPct *float64    `json:"air_content_pct"`
}

// NewAmount は、量った量。単位は API が決める（軽量骨材の配合の AE剤は ml、ほかは kg）。
type NewAmount struct {
	MaterialID int     `json:"material_id"`
	Amount     float64 `json:"amount"`
}

// NewTest は、養生と材齢の 1 組の測定値。
type NewTest struct {
	CuringID     int       `json:"curing_id"`
	AgeDays      int       `json:"age_days"`
	Strengths    []float64 `json:"strengths"`    // 圧縮強度。供試体 1 本に 1 つ
	DryGravity   float64   `json:"dry_gravity"`  // 絶乾比重
	Conductivity float64   `json:"conductivity"` // 熱伝導率（平均温度 23℃）
}

// CreatedMeasurement は、登録した記録。
type CreatedMeasurement struct {
	MixID   int `json:"mix_id"`
	BatchID int `json:"batch_id"`
	BatchNo int `json:"batch_no"`
}

/* ---------- 保温材（GET /api/insulation-products） ---------- */

type InsulationTypeItem struct {
	TypeID       int  `json:"-" db:"type_id"`
	ItemID       int  `json:"item_id" db:"item_id"`
	DisplayOrder int  `json:"display_order" db:"display_order"`
	CompareOrder *int `json:"compare_order" db:"compare_order"`
	IsChart      bool `json:"is_chart" db:"is_chart"`
}

type InsulationType struct {
	ID        int                  `json:"id" db:"id"`
	DomainID  int                  `json:"domain_id" db:"domain_id"`
	Code      string               `json:"code" db:"code"`
	Name      string               `json:"name" db:"name"`
	Reference string               `json:"reference" db:"reference"`
	Items     []InsulationTypeItem `json:"items" db:"-"`
}

type InsulationItem struct {
	ID   int     `json:"id" db:"id"`
	Code string  `json:"code" db:"code"`
	Name string  `json:"name" db:"name"`
	Unit *string `json:"unit" db:"unit"`
	// null は文字の値の項目
	DecimalPlaces *int `json:"decimal_places" db:"decimal_places"`
}

type InsulationValue struct {
	ProductID int      `json:"-" db:"product_id"`
	ItemID    int      `json:"item_id" db:"item_id"`
	Value     *float64 `json:"value" db:"value"`
	ValueText *string  `json:"value_text" db:"value_text"`
}

type InsulationProduct struct {
	ID                 int               `json:"id" db:"id"`
	TypeID             int               `json:"type_id" db:"type_id"`
	Name               string            `json:"name" db:"name"`
	ShortName          string            `json:"short_name" db:"short_name"`
	ThicknessMm        float64           `json:"thickness_mm" db:"thickness_mm"`
	MeanTemperatureC   float64           `json:"mean_temperature_c" db:"mean_temperature_c"`
	ConductivityMethod string            `json:"conductivity_method" db:"conductivity_method"`
	MaxTemperatureC    float64           `json:"max_temperature_c" db:"max_temperature_c"`
	Values             []InsulationValue `json:"values" db:"-"`
}

type Insulation struct {
	Types    []InsulationType    `json:"types"`
	Items    []InsulationItem    `json:"items"`
	Products []InsulationProduct `json:"products"`
}

/* ---------- 予測（POST /api/predictions） ---------- */

// NewPrediction は POST /api/predictions で受け取る本文（断熱コンクリートの配合）。
type NewPrediction struct {
	AggregateID    int      `json:"aggregate_id"` // 軽量骨材
	CementID       int      `json:"cement_id"`
	VolumeRatio    float64  `json:"volume_ratio"` // P:C・B:C（かさ容積の比。セメントが 1）
	WaterCementPct float64  `json:"water_cement_pct"`
	AirContentPct  *float64 `json:"air_content_pct"` // nil は項目がない（0 と分ける）
}

// PredictionTarget は、物性ごとのモデルの誤差（交差検証。学習データが架空なので、現実の精度ではない）。
type PredictionTarget struct {
	PropertyID   int     `json:"property_id" db:"property_id"`
	MeanError    float64 `json:"mean_error" db:"mean_error"`
	MeanErrorPct float64 `json:"mean_error_pct" db:"mean_error_pct"`
	InRangePct   float64 `json:"in_range_pct" db:"in_range_pct"`
}

type PredictionModel struct {
	ID          int    `json:"id" db:"id"`
	Name        string `json:"name" db:"name"`
	Version     string `json:"version" db:"version"`
	Description string `json:"description" db:"description"`
	// 学習したモデル。predictor に渡すだけで、応答には出さない
	Model   json.RawMessage    `json:"-" db:"model"`
	Targets []PredictionTarget `json:"targets" db:"-"`
}

// PredictionRange は、学習した範囲（low〜high）の外にある項目。
type PredictionRange struct {
	Item  string  `json:"item"`
	Value float64 `json:"value"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

// PredictedValue は、養生・材齢・物性ごとの予測値と 95% の幅（low〜high）。
type PredictedValue struct {
	CuringConditionID int     `json:"curing_condition_id"`
	PropertyID        int     `json:"property_id"`
	AgeDays           int     `json:"age_days"`
	Value             float64 `json:"value"`
	Low               float64 `json:"low"`
	High              float64 `json:"high"`
}

type PredictionResult struct {
	Model       PredictionModel   `json:"model"`
	OutOfRange  []PredictionRange `json:"out_of_range"`
	Predictions []PredictedValue  `json:"predictions"`
}
