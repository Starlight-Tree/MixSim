package auth

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseKeysKeepsOnlyUsableKeys(t *testing.T) {
	b, _ := json.Marshal(keysDocument())
	keys, err := parseKeys(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[kidA] == nil || !keys[kidA].Equal(&keyA.PublicKey) || keys[kidB] == nil || !keys[kidB].Equal(&keyB.PublicKey) {
		t.Errorf("使える鍵 = %d 個: %v", len(keys), keys)
	}
}

func TestParseKeysErrors(t *testing.T) {
	good, _ := json.Marshal(certPEM(keyA, time.Time{}))
	cases := []struct {
		name, body, kind string
	}{
		{"空", ``, "not_json"},
		{"JSON でない", `<html>not json</html>`, "not_json"},
		{"切れた JSON", `{"` + kidA + `": "-----BEGIN`, "not_json"},
		{"配列", `[1, 2]`, "not_object"},
		{"文字列", string(good), "not_object"},
		{"null", `null`, "not_object"},
		{"数", `1`, "not_object"},
		{"一覧が空", `{}`, "no_usable_keys"},
		{"JWKS の形（鍵が配列に入っている）", `{"keys":[{"kty":"RSA","kid":"a","n":"AQAB","e":"AQAB"}]}`, "no_usable_keys"},
		{"値が全部、使えない", `{"a": 1, "b": null, "c": "not a pem", "d": {"x": 1}}`, "no_usable_keys"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			keys, err := parseKeys([]byte(c.body))
			if err == nil || keys != nil || fetchKind(err) != c.kind {
				t.Errorf("keys=%v err=%v kind=%s, 期待 kind=%s", keys, err, fetchKind(err), c.kind)
			}
		})
	}
}

// 同じ kid が 2 回あれば、あとのものが使われる（JSON のオブジェクトを読むときの決まり）。
func TestParseKeysLaterEntryWithTheSameKidWins(t *testing.T) {
	a, _ := json.Marshal(certPEM(keyA, time.Time{}))
	b, _ := json.Marshal(certPEM(keyB, time.Time{}))
	keys, err := parseKeys([]byte(`{"same":` + string(a) + `,"same":` + string(b) + `}`))
	if err != nil || len(keys) != 1 || !keys["same"].Equal(&keyB.PublicKey) {
		t.Errorf("keys=%v err=%v", keys, err)
	}
}

func TestParseCertificateKey(t *testing.T) {
	pemA := certPEM(keyA, time.Time{})
	key3072 := mustRSAKey(3072)
	cases := []struct {
		name string
		text string
		ok   bool
	}{
		{"そのまま", pemA, true},
		{"前後に空白・改行・別の文字がある", "  \n# comment\n" + pemA + "\ntrailer\n", true},
		{"3072 ビット", certPEM(key3072, time.Time{}), true},
		{"2048 ビット未満（1024）", certPEM(keyWeak, time.Time{}), false},
		{"EC の鍵", certPEM(keyEC, time.Time{}), false},
		{"期限が切れた証明書でも、鍵だけを使う", certPEM(keyA, time.Now().Add(-time.Hour)), true},
		{"空", "", false},
		{"PEM でない", "MIIB...", false},
		{"公開鍵だけの PEM（証明書でない）", string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: mustMarshalPKIX(&keyA.PublicKey)})), false},
		{"種類が CERTIFICATE でない（中身は証明書）", strings.NewReplacer("BEGIN CERTIFICATE", "BEGIN TRUSTED CERTIFICATE", "END CERTIFICATE", "END TRUSTED CERTIFICATE").Replace(pemA), false},
		{"中身が証明書でない", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not der")})), false},
		{"途中で切れている", pemA[:len(pemA)/2], false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			key, ok := parseCertificateKey(c.text)
			if ok != c.ok || (ok && key == nil) {
				t.Errorf("ok = %v, 期待 %v", ok, c.ok)
			}
		})
	}
}

// 証明書は、2 つの鍵を持たない（公開鍵は 1 つ）。署名の鍵と証明書の公開鍵が同じことを、実際の署名で確かめる。
func TestParseCertificateKeyIsTheCertificatesPublicKey(t *testing.T) {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "x"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &keyB.PublicKey, keyA) // A が署名した、B の公開鍵の証明書
	if err != nil {
		t.Fatal(err)
	}
	key, ok := parseCertificateKey(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	if !ok || !key.Equal(&keyB.PublicKey) || key.Equal(&keyA.PublicKey) {
		t.Errorf("ok=%v: 証明書に入っている公開鍵（B）でなく、署名した鍵（A）を使った可能性がある", ok)
	}
	var _ *rsa.PublicKey = key
}

// ---- 本物の HTTP での取得 ----

func TestFetchSendsAcceptAndUserAgent(t *testing.T) {
	srv := newKeysServer(t)
	v, _, _ := newTestVerifier(t, srv.url())
	if _, err := v.Verify(token(t, nil)); err != nil {
		t.Fatal(err)
	}
	h := srv.lastHeaders()
	if h.Get("Accept") != "application/json" || h.Get("User-Agent") != "mixsim-api/1.0" {
		t.Errorf("ヘッダー = %v", h)
	}
	if h.Get("Authorization") != "" || h.Get("Cookie") != "" {
		t.Errorf("認証情報を 公開鍵 の取得に付けている: %v", h)
	}
}

// 本文の上限は 1,000,000 バイト。ちょうどは読み、1 バイト超えたら失敗。
func TestFetchBodyLimit(t *testing.T) {
	doc := func(size int) []byte {
		base := map[string]any{kidA: certPEM(keyA, time.Time{}), "pad": ""}
		b, _ := json.Marshal(base)
		padding := size - len(b)
		base["pad"] = strings.Repeat("a", padding)
		b, _ = json.Marshal(base)
		if len(b) != size {
			t.Fatalf("本文の大きさ = %d, 期待 %d", len(b), size)
		}
		return b
	}
	srv := newKeysServer(t)
	v, _, _ := newTestVerifier(t, srv.url())

	srv.setBody(doc(maxKeysBytes))
	if _, err := v.Verify(token(t, nil)); err != nil {
		t.Errorf("上限ちょうどの 公開鍵 を読めない: %v", err)
	}

	srv2 := newKeysServer(t)
	srv2.setBody(doc(maxKeysBytes + 1))
	v2, _, logs := newTestVerifier(t, srv2.url())
	if _, err := v2.Verify(token(t, nil)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("上限を 1 バイト超えた 公開鍵 を読んでしまった: %v", err)
	}
	if !strings.Contains(logs.text(), "(too_large)") {
		t.Errorf("ログ = %q", logs.text())
	}
}

// 終わらない本文は、上限（1,000,000 バイト）の少し先で読むのをやめる（メモリーを使い切らせない）。
func TestFetchStopsReadingAnEndlessBody(t *testing.T) {
	var written atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("a"), 64<<10)
		_, _ = w.Write([]byte(`{"pad":"`))
		for written.Load() < 200<<20 { // 読むのをやめない相手への安全弁（200 MB）
			n, err := w.Write(chunk)
			written.Add(int64(n))
			if err != nil {
				return // 取り手が切った
			}
		}
	}))
	v, _, logs := newTestVerifier(t, srv.URL)
	if _, err := v.Verify(token(t, nil)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
	srv.Close() // 取り手が切ったあと、送り手の処理が終わるのを待つ
	// 取り手が読んだのは上限まで。送り手が書けたのは、それに、つなぎのバッファー（送信・受信）を足した分まで
	if n := written.Load(); n > 32<<20 {
		t.Errorf("上限を超えて %d バイトも送らせた", n)
	}
	if !strings.Contains(logs.text(), "(too_large)") {
		t.Errorf("ログ = %q", logs.text())
	}
}

// 圧縮された応答も、展開したあとの大きさで上限を判断する（小さく圧縮された巨大な本文で、メモリーを使い切らせない）。
func TestFetchLimitAppliesToTheDecompressedBody(t *testing.T) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(`{"pad":"`))
	_, _ = w.Write(bytes.Repeat([]byte("a"), 5*maxKeysBytes))
	_, _ = w.Write([]byte(`"}`))
	_ = w.Close()
	if gz.Len() > maxKeysBytes {
		t.Fatalf("圧縮後が大きすぎる: %d", gz.Len())
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	v, _, logs := newTestVerifier(t, srv.URL)
	if _, err := v.Verify(token(t, nil)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(logs.text(), "(too_large)") {
		t.Errorf("ログ = %q", logs.text())
	}
}

// 転送先へは行かない（公開鍵の URL は、設定した 1 つだけ）。転送の応答は失敗として扱う。
func TestFetchDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_ = json.NewEncoder(w).Encode(keysDocument())
	}))
	defer target.Close()
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, code)
		}))
		v, _, logs := newTestVerifier(t, redirector.URL)
		if _, err := v.Verify(token(t, nil)); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%d: err = %v", code, err)
		}
		if !strings.Contains(logs.text(), "(redirect)") {
			t.Errorf("%d: ログ = %q", code, logs.text())
		}
		redirector.Close()
	}
	if n := targetHits.Load(); n != 0 {
		t.Errorf("転送先へ %d 回つないだ", n)
	}
}

func TestFetchTimesOutWithoutWaitingForASlowServer(t *testing.T) {
	srv := newKeysServer(t)
	srv.setDelay(2 * time.Second)
	v, _, logs := newTestVerifier(t, srv.url())
	v.keys.client.Timeout = 300 * time.Millisecond
	started := time.Now()
	_, err := v.Verify(token(t, nil))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 1500*time.Millisecond {
		t.Errorf("遅いサーバーを待ちすぎた: %v", elapsed)
	}
	if !strings.Contains(logs.text(), "(timeout)") {
		t.Errorf("ログ = %q", logs.text())
	}
}

// 本文を読んでいる途中で止まるサーバー（ヘッダーは来る）も、期限で打ち切る。
func TestFetchTimesOutWhileReadingTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"keys":`))
		w.(http.Flusher).Flush()
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	v, _, logs := newTestVerifier(t, srv.URL)
	v.keys.client.Timeout = 300 * time.Millisecond
	started := time.Now()
	if _, err := v.Verify(token(t, nil)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 1500*time.Millisecond {
		t.Errorf("止まった本文を待ちすぎた: %v", elapsed)
	}
	if !strings.Contains(logs.text(), "(timeout)") {
		t.Errorf("ログ = %q", logs.text())
	}
}

// 失敗のログに、URL・本文・エラーの文（接続先のアドレス）を出さない。
func TestFetchFailureLogsOnlyTheKind(t *testing.T) {
	srv := newKeysServer(t)
	srv.setStatus(500)
	srv.setBody([]byte("secret-body-marker"))
	v, _, logs := newTestVerifier(t, srv.url())
	tok := token(t, nil)
	if _, err := v.Verify(tok); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	text := logs.text()
	for _, leaked := range []string{srv.Server.URL, "127.0.0.1", "secret-body-marker", tok, keysPath} {
		if strings.Contains(text, leaked) {
			t.Errorf("ログに %q が入っている: %q", leaked, text)
		}
	}
	if text != "公開鍵を取得できませんでした (status)" {
		t.Errorf("ログ = %q", text)
	}
}

// 環境の HTTP_PROXY を使わない（公開鍵 は、同じネットワークの中の web へ直接つなぐ）。
func TestFetchTransportDoesNotUseTheProxyEnvironment(t *testing.T) {
	c := newKeyCache("http://web:3000"+keysPath, time.Now, nil)
	tr, ok := c.client.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Errorf("Transport = %#v", c.client.Transport)
	}
	if c.client.Timeout != fetchTimeout || c.client.CheckRedirect == nil {
		t.Error("取得の期限・転送の扱いが設定されていない")
	}
}

func TestKeyCacheWithoutLoggerDoesNotPanic(t *testing.T) {
	srv := newKeysServer(t)
	srv.setStatus(500)
	c := newKeyCache(srv.url(), time.Now, nil)
	if _, err := c.get("x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

// 鍵を覚えたあと、未知の kid には nil（受け付けない）を返し、取得の失敗にはしない。
func TestKeyCacheUnknownKidIsNilNotAnError(t *testing.T) {
	srv := newKeysServer(t)
	c := newKeyCache(srv.url(), time.Now, nil)
	if k, err := c.get(kidA); err != nil || k == nil {
		t.Fatalf("known: %v %v", k, err)
	}
	if k, err := c.get("unknown"); err != nil || k != nil {
		t.Errorf("unknown: %v %v", k, err)
	}
}

func TestFetchErrorKindOfOtherErrorsIsUnknown(t *testing.T) {
	if got := fetchKind(errors.New("x")); got != "unknown" {
		t.Errorf("fetchKind = %q", got)
	}
	if got := networkKind(errors.New("dial tcp 10.0.0.5:3000: connection refused")); got != "network" {
		t.Errorf("networkKind = %q", got)
	}
}
