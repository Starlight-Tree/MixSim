package main

// 本物の検証（internal/auth）を API につないで、鍵の取得から登録までを確かめる。偽の Google が、公開鍵（X.509 証明書）の一覧を配る。

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestCreateMaterialWithRealVerifier(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mixsim-test"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keysBody, err := json.Marshal(map[string]string{"k1": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))})
	if err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(keysBody)
	}))
	t.Cleanup(keys.Close)

	pool, err := openPool(context.Background(), newSeededDB(t), defaultMaxConns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	const issuer = "https://session.firebase.google.com/mixsim-test"
	const project = "mixsim-test"
	env := map[string]string{"AUTH_ISSUER": issuer, "AUTH_KEYS_URL": keys.URL, "AUTH_AUDIENCE": project}
	env["MATERIAL_REGISTER_EMAILS"] = writerEmail
	get := func(name string) string { return env[name] }
	api := newServer(pgStore{pool: pool}, newAuthenticator(get, t.Logf), newRegistrants(get, t.Logf), t.Logf)

	signAs := func(audience string, expires time.Duration, email string, verified bool) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer, "aud": audience, "sub": "user-0001", "exp": time.Now().Add(expires).Unix(),
			"email": email, "email_verified": verified,
		})
		token.Header["kid"] = "k1"
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	sign := func(audience string, expires time.Duration) string {
		return signAs(audience, expires, writerEmail, true)
	}
	send := func(token string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/materials", strings.NewReader(`{"name":"a","category":"b","name_kana":"c"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		api.ServeHTTP(response, r)
		return response.Code
	}
	for _, c := range []struct {
		name, token string
		status      int
	}{
		{"違う対象", sign("townscan", time.Minute), http.StatusUnauthorized},
		{"期限切れ", sign(project, -time.Minute), http.StatusUnauthorized},
		{"許可していない人", signAs(project, time.Minute, "stranger@example.test", true), http.StatusForbidden},
		{"メールが未確認", signAs(project, time.Minute, writerEmail, false), http.StatusForbidden},
		{"正しいトークン", sign(project, time.Minute), http.StatusCreated},
	} {
		if got := send(c.token); got != c.status {
			t.Errorf("%s = %d, want %d", c.name, got, c.status)
		}
		// 測定値の登録と取り消しも、同じ確認。通ったあとは、本文の誤り（400）・ない記録（404）になる
		for _, other := range []struct {
			method, path string
			passed       int
		}{{http.MethodPost, "/api/measurements", http.StatusBadRequest}, {http.MethodDelete, "/api/measurements/999", http.StatusNotFound}} {
			r := httptest.NewRequest(other.method, other.path, strings.NewReader(`{}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+c.token)
			want := c.status
			if want == http.StatusCreated {
				want = other.passed
			}
			if got := serve(api, r); got.Code != want {
				t.Errorf("%s: %s %s = %d, want %d", c.name, other.method, other.path, got.Code, want)
			}
		}
	}
}
