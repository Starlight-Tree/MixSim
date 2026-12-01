package main

// 本物の検証（internal/auth）を API につないで、鍵の取得から登録までを確かめる。

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestCreateMaterialWithRealVerifier(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, err := key.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"keys":[{"kty":"EC","crv":"P-256","kid":"k1","x":%q,"y":%q}]}`, encode(point[1:33]), encode(point[33:]))
	}))
	t.Cleanup(jwks.Close)

	pool, err := openReadOnlyPool(context.Background(), newSeededDB(t), defaultMaxConns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	env := map[string]string{"AUTH_ISSUER": "http://localhost:3600", "AUTH_JWKS_URL": jwks.URL}
	env["MATERIAL_REGISTER_EMAILS"] = writerEmail
	get := func(name string) string { return env[name] }
	api := newServer(pgStore{pool: pool}, newAuthenticator(get, t.Logf), newRegistrants(get, t.Logf), t.Logf)

	signAs := func(audience string, expires time.Duration, email string, verified bool) string {
		token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
			"iss": "http://localhost:3600", "aud": audience, "sub": "user-0001", "exp": time.Now().Add(expires).Unix(),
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
		{"期限切れ", sign("mixsim", -time.Minute), http.StatusUnauthorized},
		{"許可していない人", signAs("mixsim", time.Minute, "stranger@example.test", true), http.StatusForbidden},
		{"メールが未確認", signAs("mixsim", time.Minute, writerEmail, false), http.StatusForbidden},
		{"正しいトークン", sign("mixsim", time.Minute), http.StatusCreated},
	} {
		if got := send(c.token); got != c.status {
			t.Errorf("%s = %d, want %d", c.name, got, c.status)
		}
	}
}
