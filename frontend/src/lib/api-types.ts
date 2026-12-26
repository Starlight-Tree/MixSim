// API（backend/models.go）の応答の形。値のない列は null で返る。

export type Id = number;

export type ReferenceData = {
  companies: { id: Id; name: string }[];
  spec_items: { id: Id; name: string; unit: string }[];
  mix_domains: { id: Id; name: string }[];
  mix_types: { id: Id; name: string; domain_id: Id }[];
  curing_conditions: {
    id: Id;
    name: string;
    steps: {
      step_no: number;
      method: string;
      temperature_c: number;
      humidity_pct: number | null;
      duration_days: number | null;
    }[];
  }[];
  properties: { id: Id; name: string; unit: string }[];
  domain_properties: { domain_id: Id; property_id: Id; display_order: number }[];
  test_methods: { id: Id; property_id: Id; name: string }[];
};

export type Material = {
  id: Id;
  name: string;
  category: string;
  manufacturer_id: Id | null;
  specific_gravity: number | null;
  bulk_density_kg_per_l: number | null;
  description: string | null;
  summary: string | null;
  name_kana: string;
  packages: {
    id: Id;
    supplier_id: Id | null;
    package_type: string;
    content_amount: number;
    content_unit: string;
    price_yen: number;
    price_date: string;
    yen_per_kg: number | null;
  }[];
  specs: { spec_item_id: Id; value: number; source_type: string }[];
  gradings: { sieve_mm: number; passing_pct: number }[];
  grading_summary: { max_size_mm: number | null; fineness_modulus: number | null } | null;
  images: {
    id: Id;
    package_id: Id | null;
    kind: string;
    file_path: string;
    caption: string;
    credit: string;
    is_illustration: boolean;
  }[];
};

export type Mix = {
  id: Id;
  name: string;
  base_mix_id: Id | null;
  description: string | null;
  air_content_pct: number;
  status: string;
  mix_type_id: Id;
  materials: { material_id: Id; ratio: number; unit_kg_per_m3: number | null }[];
  batches: {
    id: Id;
    batch_no: number;
    mixed_on: string;
    room_temperature_c: number | null;
    fresh_volume_l: number | null;
    absorbed_water_kg: number | null;
    materials: {
      material_id: Id;
      amount: number;
      unit: string;
      mass_kg: number | null;
      moisture_pct: number | null;
    }[];
    results: { test_method_id: Id; value: number }[];
    specimens: { id: Id; curing_condition_id: Id; specimen_no: number; shape: string }[];
    // 画面から登録した記録だけにある
    registered?: boolean;
  }[];
};

export type TestResult = {
  id: Id;
  specimen_id: Id;
  test_method_id: Id;
  age_days: number;
  moisture_state: string;
  value: number;
  test_temperature_c: number | null;
};

export type Insulation = {
  types: {
    id: Id;
    domain_id: Id;
    code: string;
    name: string;
    reference: string;
    items: { item_id: Id; display_order: number; compare_order: number | null; is_chart: boolean }[];
  }[];
  items: { id: Id; code: string; name: string; unit: string | null; decimal_places: number | null }[];
  products: {
    id: Id;
    type_id: Id;
    name: string;
    short_name: string;
    thickness_mm: number;
    mean_temperature_c: number;
    conductivity_method: string;
    max_temperature_c: number;
    values: { item_id: Id; value: number | null; value_text: string | null }[];
  }[];
};

export type ApiData = {
  reference: ReferenceData;
  materials: Material[];
  mixes: Mix[];
  testResults: TestResult[];
  insulation: Insulation;
};
