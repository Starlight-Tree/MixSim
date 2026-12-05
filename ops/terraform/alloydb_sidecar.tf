# AlloyDB Express への接続。Cloud Run の web と API v2 に、同じ AlloyDB Auth Proxy のサイドカーを足す。
# アプリは 127.0.0.1:5432 に、普通の PostgreSQL として繋ぐ（sslmode=disable。同じインスタンスの中だけの通信）。
# サイドカーのコンテナの定義は cloud_run_web.tf と cloud_run_api_v2.tf に 2 つあり、同じにする。ここは、その値だけを持つ。
#
# Express のクラスター（mixsim-express）とインスタンス（mixsim-express-primary）は、Terraform で作れない
# （公式の Express の概要にある、標準版との比較表が、Express の操作手段を Console・gcloud・REST API とし、Terraform と
# Config Connector を挙げていない。詳しくは ops/alloydb/README.md）。ops/alloydb/create-express.sh で作る。ここでは名前だけを持つ。
locals {
  alloydb_instance_uri = "projects/${local.project_id}/locations/${local.region}/clusters/mixsim-express/instances/mixsim-express-primary"

  # gcr.io/alloydb-connectors/alloydb-auth-proxy:1.18.0 の写しを、Artifact Registry に取り込み済み。版は固定する。
  alloydb_proxy_image = "${local.region}-docker.pkg.dev/${local.project_id}/${google_artifact_registry_repository.api.repository_id}/alloydb-auth-proxy:1.18.0"

  alloydb_proxy_args = [
    local.alloydb_instance_uri,
    # Express は公開の DNS 名で繋ぐ（PSC のエンドポイントは使わない）
    "--public-ip",
    # サーバーレス向け: 接続のときに証明書を取る（CPU を絞られる間の更新に頼らない）
    "--lazy-refresh",
    "--port=5432",
    # 0.0.0.0 が要る。Cloud Run の起動の確認（TCP）は、コンテナの外の IP から来るので、127.0.0.1 だけだと起動に失敗する
    # （検証で確認済み）。同じインスタンスの中だけで、外からは届かない。
    "--address=0.0.0.0",
  ]
}
