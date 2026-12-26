-- 予測モデルの学習し直し（POST /api/prediction-models）。学習するたびに版が 1 つ増え、使う版は、あとから選び直せる。

-- その版を使い始めた時刻。いちばん新しい版を使う。空は、まだ使ったことがない版（誤差が悪くなって、切り替えなかった）
ALTER TABLE prediction_models ADD COLUMN activated_at TIMESTAMPTZ;
UPDATE prediction_models SET activated_at = trained_at;
-- この列を知らない、入れ替える前の API が最初の版を保存しても、使う版になるように
ALTER TABLE prediction_models ALTER COLUMN activated_at SET DEFAULT now();

-- 学習に入れた、画面から登録した記録（batches の id。昇順）。記録を取り消しても、学習したときの id を残す（だから外部キーにしない）
ALTER TABLE prediction_models ADD COLUMN batch_ids INTEGER[] NOT NULL DEFAULT '{}';
