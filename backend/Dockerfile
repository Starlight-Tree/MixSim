# MixSim の API（Go）のイメージ。静的にビルドして distroless に置く（シェルも curl も無い）。
# ビルドの文脈は backend/（docker-compose.yml が指す）。依存は go.sum で固定する。
FROM golang:1.26.10 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY *.go ./
COPY internal ./internal
COPY migrations ./migrations
COPY seed ./seed
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /api .

FROM gcr.io/distroless/static-debian12
COPY --from=build /api /api
# root 以外で実行する
USER 10001:10001
EXPOSE 8000
# 引数なしは API の起動。道具は /api migrate と /api seed（docker-compose.yml の tools）
ENTRYPOINT ["/api"]
