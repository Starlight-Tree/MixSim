import { defineCloudflareConfig } from '@opennextjs/cloudflare';

// Cloudflare Workers（Free プラン）で動かすための OpenNext の設定。ページは要求のたびに作るので、キャッシュの置き場は使わない。
export default defineCloudflareConfig();
