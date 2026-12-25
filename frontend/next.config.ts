import type { NextConfig } from 'next';

const nextConfig: NextConfig = {
  // Cloud Run（mixsim）に載せる。`.next/standalone/server.js` に、動くのに要る依存だけがまとまる（frontend/Dockerfile が、これと .next/static・public を写す）
  output: 'standalone',
  // 開発サーバーを 127.0.0.1 や host.docker.internal（開発コンテナのブラウザーから）で開いても、ブラウザーへの資産の配信が止まらないようにする
  allowedDevOrigins: ['127.0.0.1', 'host.docker.internal'],
  // `next dev` が AGENTS.md を自動で作るのを止める
  agentRules: false,
  // 画面の左下に出る開発用のアイコンを出さない
  devIndicators: false,
  // 応答に X-Powered-By: Next.js を付けない
  poweredByHeader: false,
  // proxy.ts があると、Next.js は route に渡す前に本文をメモリーに溜める（既定は 10 MB まで）。受け取る本文は最大 16 KB（src/lib/chat-proxy.ts）なので、溜める量も絞る。
  // 超えた分は route に届かない（Content-Length があれば route が 413、無ければ途中で切れた本文として断る）
  experimental: { proxyClientMaxBodySize: '64kb' },
};

export default nextConfig;
