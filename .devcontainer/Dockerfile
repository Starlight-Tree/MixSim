# 開発コンテナのイメージ。psql（test-db を覗くため）と curl を足す。
# Node と Go は devcontainer.json の features が入れる。git・sudo は、ベースのイメージにある。
# ログイン情報はイメージに含めない（Claude Code は専用の名前付きボリューム。docker-compose.yml）。
# Docker の CLI とソケットは入れない（この開発コンテナから Docker は操作しない）。
FROM mcr.microsoft.com/devcontainers/base:trixie

RUN export DEBIAN_FRONTEND=noninteractive \
    && apt-get update -y \
    && apt-get install -y --no-install-recommends postgresql-client curl ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && psql --version
