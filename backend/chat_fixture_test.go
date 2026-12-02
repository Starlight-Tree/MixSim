package main

// チャットの正解データ（testdata/chat/golden.json）の入力にする、サンプルデータの API の応答の固定。
// 固定した JSON と、今の seed の API の応答がずれたら失敗する（seed.sql を変えたら、固定し直して、正解データも作り直す）。
//
//	固定し直す: CHAT_FIXTURE_WRITE=1 go test -run TestChatFixtures .
//	正解データ: node testdata/chat/gen/gen-golden.mjs（手順はそのファイルの先頭）

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// chatFixtureFiles は、固定する API の経路と、testdata/chat/api/ のファイル名。
var chatFixtureFiles = []struct{ path, file string }{
	{"/api/reference-data", "reference-data.json"},
	{"/api/materials", "materials.json"},
	{"/api/mixes", "mixes.json"},
	{"/api/test-results", "test-results.json"},
	{"/api/insulation-products", "insulation-products.json"},
}

func TestChatFixtures(t *testing.T) {
	api := newTestAPI(t)
	dir := filepath.Join("testdata", "chat", "api")
	write := os.Getenv("CHAT_FIXTURE_WRITE") == "1"
	if write {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range chatFixtureFiles {
		response := request(t, api, "GET", fixture.path)
		if response.Code != 200 {
			t.Fatalf("%s: %d", fixture.path, response.Code)
		}
		path := filepath.Join(dir, fixture.file)
		if write {
			if err := os.WriteFile(path, response.Body.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		fixed, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("固定したファイルを読めません: %v（CHAT_FIXTURE_WRITE=1 で作ります）", err)
		}
		if !bytes.Equal(fixed, response.Body.Bytes()) {
			t.Errorf("%s が、今の seed の %s の応答とずれています。固定し直して、正解データも作り直してください", fixture.file, fixture.path)
		}
	}
}
