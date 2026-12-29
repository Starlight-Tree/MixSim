# 開発コンテナのイメージ。CLI とシステムのライブラリーは、ここで入れる（再ビルドで層のキャッシュが効く）。
# DocuNavi の .devcontainer/Dockerfile にそろえる。gcloud の apt の登録・Playwright のライブラリー・Infisical CLI の RUN は同じ内容。
# 入れるもの: gcloud・gh・psql（開発用の DB を覗くため。apt）、テスト用の PostgreSQL のサーバー（apt）、Playwright の Chromium に要るライブラリー（apt）、Infisical CLI（公式の配布物。SHA-256 を照合）。
# 入れないもの: Chromium 本体（名前付きボリューム playwright-browsers が ~/.cache/ms-playwright を重ねるので、postCreateCommand の
# install-playwright.sh が取得する）。Docker の CLI とソケット（この開発コンテナから Docker は操作しない。DocuNavi の読み取り専用プロキシも置かない）。
# DocuNavi との違いは、ほかに 2 つ: Node と Go は devcontainer.json の features が入れる（版は scripts/check-versions.sh が確かめる）。
# Claude Code の CLI は入れない（VS Code の拡張を使う）。git・sudo は、ベースのイメージにある。
#
# 層の順は、変わりにくいものが上。ツールの版を上げたときに作り直すのは、その層から下だけになる。
# 「Rebuild Container」は層のキャッシュを使う。「Rebuild Without Cache」は使わないので、全部を入れ直す。
# apt は BuildKit の cache mount に残す（層を作り直すときに、取得済みのものを使うため）。
# cache mount はビルドの結果に入らない。prune や、使わない期間が長いときの自動回収で消えても、ビルドは正しく進む（遅くなるだけ）。
#
# 公式の apt リポジトリから入れる。コミュニティの feature（dhoeric/google-cloud-cli）は鍵の登録に apt-key を使い、
# Debian 13（trixie）ではビルドが失敗するため使わない。gpg --dearmor と signed-by で登録する（gh も同じ形）。
# このイメージにログイン情報は含めない（置き方は README.md。このコンテナの中では、自分のアカウントでログインしない）。
# ビルドに失敗したら、コンテナの作成も失敗する。
# 戻し方は、この変更のコミットを git revert して、再ビルドする。
FROM mcr.microsoft.com/devcontainers/base:trixie

# Debian のイメージは、apt が取得した .deb を自動で消す設定（docker-clean）を持つ。cache mount に .deb を残すため、外す。
RUN rm -f /etc/apt/apt.conf.d/docker-clean \
    && echo 'Binary::apt::APT::Keep-Downloaded-Packages "true";' > /etc/apt/apt.conf.d/keep-cache

# apt の前提パッケージと、gcloud・gh の鍵と apt リポジトリの登録。
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    export DEBIAN_FRONTEND=noninteractive \
    && apt-get update -y \
    && apt-get install -y --no-install-recommends apt-transport-https ca-certificates curl gnupg \
    && install -d -m 755 /etc/apt/keyrings \
    && curl -fsSL https://packages.cloud.google.com/apt/doc/apt-key.gpg | gpg --dearmor --yes -o /usr/share/keyrings/cloud.google.gpg \
    && echo "deb [signed-by=/usr/share/keyrings/cloud.google.gpg] https://packages.cloud.google.com/apt cloud-sdk main" > /etc/apt/sources.list.d/google-cloud-sdk.list \
    && curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg -o /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && chmod go+r /etc/apt/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/github-cli.list

# 日常のツール: gcloud、gh、psql。
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    export DEBIAN_FRONTEND=noninteractive \
    && apt-get update -y \
    && apt-get install -y --no-install-recommends google-cloud-cli gh postgresql-client \
    && gcloud --version \
    && gh --version \
    && psql --version

# Playwright の Chromium に要るライブラリーとフォント（`playwright install-deps chromium` が入れるものと同じ 32 件）。
# 一覧の出どころ: playwright-core の依存の定義（debian13 の tools 11 件 + chromium 21 件。arm64 は x64 と同じ一覧）。
# 版は install-playwright.sh の PLAYWRIGHT_VERSION（1.64.0-alpha-1790635538000）に合わせてある。
# 版を上げるときは、この一覧も作り直す（install-deps の依存の定義を読むか、新しい版で `npx playwright install-deps --dry-run chromium`
# を実行して、足りないパッケージを確かめる）。取りこぼしは、postCreateCommand の Chromium の起動確認（--version）で分かる。
# Chromium 本体は、ここでは入れない（上の「入れないもの」）。
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    export DEBIAN_FRONTEND=noninteractive \
    && apt-get update -y \
    && apt-get install -y --no-install-recommends \
        xvfb \
        fonts-noto-color-emoji fonts-unifont xfonts-scalable fonts-liberation fonts-ipafont-gothic \
        fonts-wqy-zenhei fonts-tlwg-loma-otf fonts-freefont-ttf \
        libfontconfig1 libfreetype6 \
        libasound2t64 libatk-bridge2.0-0t64 libatk1.0-0t64 libatspi2.0-0t64 libcairo2 libcups2t64 libdbus-1-3 \
        libdrm2 libgbm1 libglib2.0-0t64 libnspr4 libnss3 libpango-1.0-0 libx11-6 libxcb1 libxcomposite1 \
        libxdamage1 libxext6 libxfixes3 libxkbcommon0 libxrandr2

# Infisical CLI（開発用の秘密情報の置き場。DocuNavi と同じ版）。公式のリリース（GitHub の Infisical/cli）の .deb を、公式の checksums.txt の SHA-256 と照合して入れる。
# 版は v0.44.11（2026-10-30 公開）。.deb には導入後のスクリプトも依存も無く、/usr/bin/infisical（約 150MB）と補完・man だけを置く（2026-11-02 に確認）。
# 公式の apt 手順（curl | sudo bash）は、版を固定できないので使わない。署名や証明書類は公開されていないので、チェックサムは配布元と同じ出どころ。
# 資格情報（~/.infisical）はイメージに含めない。名前付きボリューム infisical-config に残す（./docker-compose.yml）。
# 上げるときは、公開日を確かめてから、版とハッシュを書き換える（arm64 のハッシュだけを固定している）。
# 版の確認は、HOME を一時の場所にして、テレメトリーと更新確認を止めて行う（イメージに ~/.infisical を作らないため）。
ARG INFISICAL_CLI_VERSION=0.44.11
ARG INFISICAL_CLI_SHA256_ARM64=d6998d7ae0c217aa6a9c2a44025dc3df22725c08e1c7fae19dbd60b4ba63505d
RUN --mount=type=cache,target=/var/cache/infisical-cli-dl,sharing=locked \
    set -eu; \
    case "$(uname -m)" in \
      aarch64 | arm64) arch=arm64; expected="${INFISICAL_CLI_SHA256_ARM64}" ;; \
      *) echo "未対応のアーキテクチャです: $(uname -m)（arm64 のハッシュだけを固定している）" >&2; exit 1 ;; \
    esac; \
    deb="infisical_${INFISICAL_CLI_VERSION}_linux_${arch}.deb"; \
    file="/var/cache/infisical-cli-dl/${deb}"; \
    if [ ! -f "${file}" ]; then \
      curl -fsSL -o "${file}.part" "https://github.com/Infisical/cli/releases/download/v${INFISICAL_CLI_VERSION}/${deb}"; \
      mv "${file}.part" "${file}"; \
    fi; \
    if ! echo "${expected}  ${file}" | sha256sum -c -; then \
      rm -f "${file}"; \
      echo "SHA-256 が一致しません。導入を中止します" >&2; \
      exit 1; \
    fi; \
    dpkg -i "${file}"; \
    HOME=/tmp/infisical-build INFISICAL_DISABLE_TELEMETRY=true INFISICAL_DISABLE_UPDATE_CHECK=true infisical --version; \
    rm -rf /tmp/infisical-build

# テスト用の PostgreSQL のサーバー。scripts/with-test-services.sh が、テストの間だけ起動する（常に動く DB は作らない）。
# 版は 17（Debian 13 の標準。開発用の db と同じ）。既定のクラスターは作らせない（create_main_cluster）。
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt,sharing=locked \
    export DEBIAN_FRONTEND=noninteractive \
    && apt-get update -y \
    && apt-get install -y --no-install-recommends postgresql-common \
    && sed -i 's/^#create_main_cluster .*/create_main_cluster = false/' /etc/postgresql-common/createcluster.conf \
    && grep -qx 'create_main_cluster = false' /etc/postgresql-common/createcluster.conf \
    && apt-get install -y --no-install-recommends postgresql-17 \
    && /usr/lib/postgresql/17/bin/initdb --version
