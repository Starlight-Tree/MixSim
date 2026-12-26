-- 画面からの測定値の登録（POST /api/measurements）。
-- entry_id は、画面が入力ごとに作る番号。同じ番号の 2 回目は入らないので、押し直しても二重にならない。
-- 空はサンプルデータで、画面からは取り消せない。新しい配合と一緒に登録したときは、配合と練混ぜに同じ番号が入る。
ALTER TABLE mixes ADD COLUMN entry_id UUID UNIQUE;
ALTER TABLE batches ADD COLUMN entry_id UUID UNIQUE;
