# 画面（Next.js + Identity Platform のログイン）を Cloud Run（mixsim-web）に載せるイメージ。frontend/ を文脈にして作る: docker build -t <名前> frontend
# 3 段: deps（依存を入れる）→ build（next build）→ runtime（standalone の出力だけを載せる。ソース・devDependencies・ビルドの道具は入らない）。
# DB と API の接続先・Secret・Identity Platform の設定は、イメージに入れない（Cloud Run の環境変数と Secret で渡す。docs/development.md）。

FROM node:24-slim AS deps
WORKDIR /app
COPY package.json package-lock.json ./
# 依存の install スクリプトは流さない（firebase の @firebase/util と protobufjs が持つが、どちらも画面の動作に要らない）
RUN npm ci --no-audit --no-fund --ignore-scripts

FROM node:24-slim AS build
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY --from=deps /app/node_modules ./node_modules
COPY . .
RUN npm run build

FROM node:24-slim AS runtime
WORKDIR /app
# HOSTNAME は、Docker が既定でコンテナの名前を入れる。0.0.0.0 にしないと、コンテナの外から届かない
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    HOSTNAME=0.0.0.0 \
    PORT=8080
# standalone は、server.js と、動くのに要る依存だけ。静的な資産（.next/static）と public/ は含まれないので、別に写す
COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/.next/static ./.next/static
COPY --from=build --chown=node:node /app/public ./public
# 非 root（node image の node ユーザー）で動かす
USER node
EXPOSE 8080
CMD ["node", "server.js"]
