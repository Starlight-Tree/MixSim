"use client";

// データを読めないとき（API や DB が止まっているなど）の画面。理由の詳しい文は出さない
// retry はサーバー側のデータを読み直す（reset は読み直さないので、API が戻っても直らない）
export default function ErrorPage({ retry }: { retry: () => void }) {
  return (
    <main className="page">
      <div className="panel" role="alert">
        <h1>データを読み込めませんでした</h1>
        <p>API とデータベースが起動しているか確かめてから、もう一度読み込んでください。直らないときは、画面のサーバーのログを見てください。</p>
        <button type="button" className="chip" onClick={() => retry()}>
          もう一度読み込む
        </button>
      </div>
    </main>
  );
}
