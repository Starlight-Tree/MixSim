-- チャットの自由入力（AI を呼ぶ入力）の使用回数。1 人・全体の 1 日（日本時間）の上限を、DB で数える（メモリーの数は、再起動で消え、台数分に増える）。
-- subject は、ログインした人の ID（JWT の sub。8 文字以上）か、全体を表す '*'。auth_ の表は参照しない（ログインの表は、画面のサーバーだけが読み書きする）。
-- 数えるのは、予約の 1 文だけ（backend/chat_quota.go）。本文・メールアドレスは保存しない。古い行は、全体の行が新しくできた回に、90 日より前を API が消す。
CREATE TABLE chat_usage_daily (
    usage_date date    NOT NULL,
    subject    text    NOT NULL,
    calls      integer NOT NULL CHECK (calls >= 0),
    PRIMARY KEY (usage_date, subject)
);
