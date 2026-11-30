# MixSim のデータベース設計

## テーマ
目標の性能（熱伝導率・圧縮強度）に合う配合を選ぶアプリのためのDB。
材料、配合と、配合ごとの代表的な物性値を持つ。題材は断熱コンクリートで、値は架空。

## テーブルと列（全24表のうち中心の7表）
各表の id は主キー（下の表では省略）。mix_materials は mix_id と material_id の組が主キー。〜_id は外部キー。

### companies（会社）
| 列 | 意味 |
|---|---|
| name | 会社名 |

### materials（材料）
| 列 | 意味 |
|---|---|
| name | 名前 |
| category | 材料の分類（セメント、水など） |
| manufacturer_id | メーカー |
| specific_gravity | 比重 |
| bulk_density_kg_per_l | 単位容積質量（kg/L） |
| description | 説明 |
| summary | 特徴 |
| name_kana | 読み |

### mixes（配合）
| 列 | 意味 |
|---|---|
| name | 名前 |
| base_mix_id | 元の配合 |
| description | 説明 |
| air_content_pct | 目標空気量（%） |
| status | 案か試験済み |
| mix_type_id | 配合の種類 |

### mix_materials（配合の材料）
| 列 | 意味 |
|---|---|
| mix_id | 配合 |
| material_id | 材料 |
| ratio | セメントを100とした質量比（水は水セメント比%） |

### batches（練混ぜ）
| 列 | 意味 |
|---|---|
| mix_id | 配合 |
| batch_no | その配合の何回目の練混ぜか |
| mixed_on | 日付 |
| room_temperature_c | 室温（℃） |

### specimens（供試体）
| 列 | 意味 |
|---|---|
| batch_id | 練混ぜ |
| curing_condition_id | 養生条件 |
| specimen_no | 練混ぜ内の供試体の番号 |
| shape | 形と寸法 |

### test_results（測定結果）
| 列 | 意味 |
|---|---|
| specimen_id | 供試体 |
| test_method_id | 測定方法 |
| age_days | 材齢（日） |
| moisture_state | 含水状態 |
| value | 測定値（単位は測定項目で決まる） |

## リレーション
- 会社と材料は1対多（materials.manufacturer_id → companies.id）。
- 配合と材料は多対多（mix_materials でつなぐ）。

## 分けた理由
- 会社: 同じ会社名を何度も書かず、1か所で直せる。
- mix_materials: 配合と材料は多対多で、1つの列では表せないため。
