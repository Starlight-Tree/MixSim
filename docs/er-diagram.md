# ER 図

[backend/migrations/0001_schema.sql](../backend/migrations/0001_schema.sql) と、予測の [0005_predictions.sql](../backend/migrations/0005_predictions.sql)、測定値の登録の [0006_measurements.sql](../backend/migrations/0006_measurements.sql)、予測の版の [0007_prediction_versions.sql](../backend/migrations/0007_prediction_versions.sql) のテーブルと外部キーを図にしたものです。ビュー（計算した値）、チャットの使用回数の表（`0003_chat_usage.sql` の `chat_usage_daily`）、今は使わないログインの表（`0002_better_auth.sql` の `auth_` の 5 つ。[adr-0002](adr-0002-identity-platform.md#結果)）は含みません。

- 線の `||` の側が「1」、`o{` の側が「多」です。`|o` は、外部キーが空でもよい関係です。
- 線の文字は、「多」の側が持つ外部キーの列です。`PK` は主キー、`FK` は外部キー、`UK` は重複を許さない列です。

## 中心のテーブル（材料 → 配合 → 練混ぜ → 供試体 → 測定結果）

```mermaid
erDiagram
    mixes ||--o{ batches : "mix_id"
    companies |o--o{ materials : "manufacturer_id"
    mixes |o--o{ mixes : "base_mix_id"
    materials ||--o{ mix_materials : "material_id"
    mixes ||--o{ mix_materials : "mix_id"
    batches ||--o{ specimens : "batch_id"
    specimens ||--o{ test_results : "specimen_id"
    companies {
        int id PK
        text name
    }
    materials {
        int id PK
        text name
        text category
        int manufacturer_id FK
        numeric specific_gravity
        numeric bulk_density_kg_per_l
        text description
        text summary
        text name_kana
    }
    mixes {
        int id PK
        text name
        int base_mix_id FK
        text description
        numeric air_content_pct
        text status
        int mix_type_id FK
        uuid entry_id UK
    }
    mix_materials {
        int mix_id PK, FK
        int material_id PK, FK
        numeric ratio
    }
    batches {
        int id PK
        int mix_id FK
        int batch_no
        date mixed_on
        numeric room_temperature_c
        numeric fresh_volume_l
        numeric absorbed_water_kg
        uuid entry_id UK
    }
    specimens {
        int id PK
        int batch_id FK
        int curing_condition_id FK
        int specimen_no
        text shape
    }
    test_results {
        int id PK
        int specimen_id FK
        int test_method_id FK
        int age_days
        text moisture_state
        numeric value
        numeric test_temperature_c
    }
```

`entry_id` は、画面から登録した記録の番号です（1 回の入力に 1 つ。同じ番号は 2 回入らない）。新しい配合と一緒に登録したときは、`mixes` と `batches` に同じ番号が入ります。空はサンプルデータで、画面からは取り消せません。

## 予測のテーブル（学習データ → モデル → 予測値）

学習データ（`training_mixes`・`training_results`）は、登録の配合と測定結果とは別の表で、画面の一覧には出ません。学習するとモデル（版）が 1 行増え、物性ごとの誤差が `prediction_targets` に入ります。使う版は、`activated_at` がいちばん新しい行です（空は、まだ使ったことがない版）。`batch_ids` は、学習に入れた、画面から登録した記録の id です（取り消した記録の id も残すので、外部キーではありません）。`predictions` には、[学習し直した](api.md#学習し直し)ときに、登録の断熱コンクリートの予測値が、版ごとに入ります。

```mermaid
erDiagram
    training_mixes ||--o{ training_results : "training_mix_id"
    prediction_models ||--o{ prediction_targets : "model_id"
    prediction_targets ||--o{ predictions : "model_id, mix_type_id, property_id"
    training_mixes {
        int id PK
        int aggregate_id FK
        int cement_id FK
        numeric volume_ratio
        numeric water_cement_pct
        numeric air_content_pct
        numeric absorbed_water_kg_per_m3
    }
    training_results {
        int training_mix_id PK, FK
        int curing_condition_id PK, FK
        int property_id PK, FK
        int age_days PK
        numeric value
    }
    prediction_models {
        int id PK
        text name
        text version
        text description
        jsonb model
        timestamptz trained_at
        timestamptz activated_at
        int[] batch_ids
    }
    prediction_targets {
        int model_id PK, FK
        int mix_type_id PK, FK
        int property_id PK, FK
        numeric mean_error
        numeric mean_error_pct
        numeric in_range_pct
    }
    predictions {
        int id PK
        int model_id FK
        int mix_id FK
        int mix_type_id FK
        int curing_condition_id FK
        int property_id FK
        int age_days
        text moisture_state
        numeric value
        numeric low
        numeric high
        timestamptz predicted_at
    }
```

## 全体（31 テーブル。主キーと外部キーの列だけ）

```mermaid
erDiagram
    mixes ||--o{ batches : "mix_id"
    batches ||--o{ batch_materials : "batch_id"
    materials ||--o{ batch_materials : "material_id"
    batches ||--o{ batch_results : "batch_id"
    test_methods ||--o{ batch_results : "test_method_id"
    curing_conditions ||--o{ curing_steps : "curing_condition_id"
    mix_domains ||--o{ domain_properties : "domain_id"
    properties ||--o{ domain_properties : "property_id"
    materials ||--o{ material_gradings : "material_id"
    materials ||--o{ material_images : "material_id"
    material_packages |o--o{ material_images : "package_id, material_id"
    materials ||--o{ material_packages : "material_id"
    companies |o--o{ material_packages : "supplier_id"
    companies |o--o{ materials : "manufacturer_id"
    materials ||--o{ material_specs : "material_id"
    spec_items ||--o{ material_specs : "spec_item_id"
    mixes |o--o{ mixes : "base_mix_id"
    mix_types ||--o{ mixes : "mix_type_id"
    materials ||--o{ mix_materials : "material_id"
    mixes ||--o{ mix_materials : "mix_id"
    mix_domains ||--o{ mix_types : "domain_id"
    curing_conditions ||--o{ predictions : "curing_condition_id"
    mixes ||--o{ predictions : "mix_id, mix_type_id"
    prediction_targets ||--o{ predictions : "model_id, mix_type_id, property_id"
    mix_types ||--o{ prediction_targets : "mix_type_id"
    prediction_models ||--o{ prediction_targets : "model_id"
    properties ||--o{ prediction_targets : "property_id"
    materials ||--o{ training_mixes : "aggregate_id"
    materials ||--o{ training_mixes : "cement_id"
    training_mixes ||--o{ training_results : "training_mix_id"
    curing_conditions ||--o{ training_results : "curing_condition_id"
    properties ||--o{ training_results : "property_id"
    batches ||--o{ specimens : "batch_id"
    curing_conditions ||--o{ specimens : "curing_condition_id"
    properties ||--o{ test_methods : "property_id"
    specimens ||--o{ test_results : "specimen_id"
    test_methods ||--o{ test_results : "test_method_id"
    mix_domains ||--o{ insulation_types : "domain_id"
    insulation_types ||--o{ insulation_type_items : "type_id"
    insulation_items ||--o{ insulation_type_items : "item_id"
    insulation_types ||--o{ insulation_products : "type_id"
    insulation_products ||--o{ insulation_values : "product_id, type_id"
    insulation_type_items ||--o{ insulation_values : "type_id, item_id"
    companies {
        int id PK
    }
    materials {
        int id PK
        int manufacturer_id FK
    }
    material_packages {
        int id PK
        int material_id FK
        int supplier_id FK
    }
    spec_items {
        int id PK
    }
    material_specs {
        int material_id PK, FK
        int spec_item_id PK, FK
    }
    material_gradings {
        int material_id PK, FK
        numeric sieve_mm PK
    }
    material_images {
        int id PK
        int material_id FK
        int package_id FK
    }
    mix_domains {
        int id PK
    }
    mix_types {
        int id PK
        int domain_id FK
    }
    mixes {
        int id PK
        int base_mix_id FK
        int mix_type_id FK
    }
    mix_materials {
        int mix_id PK, FK
        int material_id PK, FK
    }
    batches {
        int id PK
        int mix_id FK
    }
    batch_materials {
        int batch_id PK, FK
        int material_id PK, FK
    }
    curing_conditions {
        int id PK
    }
    curing_steps {
        int curing_condition_id PK, FK
        int step_no PK
    }
    specimens {
        int id PK
        int batch_id FK
        int curing_condition_id FK
    }
    properties {
        int id PK
    }
    domain_properties {
        int domain_id PK, FK
        int property_id PK, FK
    }
    test_methods {
        int id PK
        int property_id FK
    }
    test_results {
        int id PK
        int specimen_id FK
        int test_method_id FK
    }
    batch_results {
        int batch_id PK, FK
        int test_method_id PK, FK
    }
    prediction_models {
        int id PK
    }
    prediction_targets {
        int model_id PK, FK
        int mix_type_id PK, FK
        int property_id PK, FK
    }
    predictions {
        int id PK
        int model_id FK
        int mix_id FK
        int mix_type_id FK
        int curing_condition_id FK
        int property_id FK
    }
    training_mixes {
        int id PK
        int aggregate_id FK
        int cement_id FK
    }
    training_results {
        int training_mix_id PK, FK
        int curing_condition_id PK, FK
        int property_id PK, FK
        int age_days PK
    }
    insulation_types {
        int id PK
        int domain_id FK
    }
    insulation_items {
        int id PK
    }
    insulation_type_items {
        int type_id PK, FK
        int item_id PK, FK
    }
    insulation_products {
        int id PK
        int type_id FK
    }
    insulation_values {
        int product_id PK, FK
        int type_id FK
        int item_id PK, FK
    }
```
