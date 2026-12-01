// Cloudflare Workers の入口（wrangler.jsonc の main）。OpenNext が作る Worker の前で、回数制限をかける（src/lib/rate-limit.ts）。
// ここで止めた要求は Next.js に渡らないので、DB にも API にも届かない。手元の `next dev` は、この入口を通らない。
// OpenNext の Durable Object のクラス（DOQueueHandler など）は、使っていないので公開し直さない。それを使うキャッシュを足すときは、ここで export する。
// @ts-ignore .open-next/worker.js は `npm run build:cf` が作る（型の宣言はない）。作る前は import が失敗し、作った後は allowJs で型が付くので、どちらでも通るよう ignore にする。
import openNext from './.open-next/worker.js';
import { rateLimitResponse, type RateLimitEnv } from './src/lib/rate-limit.ts';

type OpenNextWorker = { fetch(request: Request, env: RateLimitEnv, ctx: unknown): Promise<Response> };

export default {
  async fetch(request: Request, env: RateLimitEnv, ctx: unknown): Promise<Response> {
    return (await rateLimitResponse(request, env)) ?? (openNext as OpenNextWorker).fetch(request, env, ctx);
  },
};
