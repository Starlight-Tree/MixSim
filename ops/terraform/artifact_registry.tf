# API のイメージの置き場。
resource "google_artifact_registry_repository" "api" {
  location      = local.region
  repository_id = "mixsim"
  format        = "DOCKER"

  # 古いイメージの自動削除。内容は ops/artifact-registry/cleanup-policy.json と同じ。
  # 削除は戻せないので、dry run（何も削除しない）で入れる。false にするのは、別の差分と apply にする。
  # - 残す条件と消す条件の両方に当たる版は、残る。
  # - keep_count は、パッケージ（ここでは api）ごとの版の数で、イメージの数とは限らない。
  #   今の作り方では、1 回の push で版が 3 つできる（index と、その中の manifest 2 つ）。子の manifest も
  #   数えるかは、公式の文書に無い。数える場合、残るのは直近の push の分だけになりうる。
  #   false にする前に、docker build に --provenance=false を付けるか、keep_count を見直す。
  # - 親の index が残る manifest は消えない。親が消えると、次の実行で子も消える。
  # - 効くまで約 1 日かかる。
  cleanup_policy_dry_run = true

  cleanup_policies {
    id     = "keep-latest-3"
    action = "KEEP"

    most_recent_versions {
      keep_count = 3
    }
  }

  cleanup_policies {
    id     = "delete-older"
    action = "DELETE"

    condition {
      tag_state = "ANY"
    }
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}
