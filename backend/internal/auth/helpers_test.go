package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// 試験用の偽の Google（Identity Platform の公開鍵の配布）: 署名用の鍵・公開鍵の一覧を配るサーバー・JWT の作り方。
// 鍵は、試験の実行ごとに作る（ファイルに書かない）。

const (
	testProject  = "mixsim-test-project"
	testIssuer   = "https://session.firebase.google.com/" + testProject
	testAudience = testProject
	testSub      = "Zk3tQ0bX9mA1nP7sD5fG2hJ4kL6a" // Firebase の uid の形（英数字 28 文字）
	kidA         = "test-rs256-a"
	kidB         = "test-rs256-b"
)

var (
	keyA     = mustRSAKey(2048)
	keyB     = mustRSAKey(2048)
	keyOther = mustRSAKey(2048) // 公開鍵の一覧に載せない鍵（偽造の想定）
	keyWeak  = mustRSAKey(1024) // 小さすぎる鍵（使わない）
	keyEC    = mustECKey()      // RSA でない鍵（使わない）
)

// 試験の時計の既定の「いま」。秒に丸めてある（exp などの境界を、ちょうどで確かめるため）
var testNow = time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)

func mustRSAKey(bits int) *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		panic(err)
	}
	return k
}

func mustECKey() *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// certPEM は、鍵の自己署名の証明書（PEM）。Google が配る公開鍵の形。notAfter が空なら、1 年後まで。
func certPEM(key crypto.Signer, notAfter time.Time) string {
	if notAfter.IsZero() {
		notAfter = time.Now().Add(365 * 24 * time.Hour)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mixsim-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// keysDocument は、配る公開鍵の一覧。使える鍵（RSA 2048 ビット）が 2 つと、使えない鍵（小さい RSA・EC・壊れた PEM・証明書でない PEM・文字列でない値）が混ざる。
// 使えない鍵があっても、使える鍵で検証できること。
func keysDocument() map[string]any {
	publicKeyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: mustMarshalPKIX(&keyA.PublicKey)}))
	return map[string]any{
		kidA:           certPEM(keyA, time.Time{}),
		kidB:           certPEM(keyB, time.Time{}),
		"test-weak":    certPEM(keyWeak, time.Time{}),
		"test-ec":      certPEM(keyEC, time.Time{}),
		"test-garbage": "not a pem",
		"test-pubkey":  publicKeyPEM, // 証明書でなく、公開鍵だけの PEM
		"test-number":  12345,
		"test-null":    nil,
		"":             certPEM(keyOther, time.Time{}), // kid が空
	}
}

func mustMarshalPKIX(pub any) []byte {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		panic(err)
	}
	return der
}

// keysServer は、公開鍵の一覧を配る使い捨てのサーバー。hits は取得の回数、body は配る中身（差し替えられる）、status が 200 でなければ、その状態で応える。
type keysServer struct {
	*httptest.Server
	hits    atomic.Int32
	mu      sync.Mutex
	body    []byte
	status  int
	delay   time.Duration
	headers http.Header // 最後の要求のヘッダー
}

const keysPath = "/identitytoolkit/v3/relyingparty/publicKeys"

func newKeysServer(t *testing.T) *keysServer {
	t.Helper()
	s := &keysServer{status: http.StatusOK}
	s.setDocument(keysDocument())
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		body, status, delay := s.body, s.status, s.delay
		s.headers = r.Header.Clone()
		s.mu.Unlock()
		if r.URL.Path != keysPath {
			http.NotFound(w, r)
			return
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Server.Close)
	return s
}

func (s *keysServer) setDocument(doc any) {
	b, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	s.setBody(b)
}

func (s *keysServer) setBody(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = b
}

func (s *keysServer) setStatus(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = code
}

func (s *keysServer) setDelay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delay = d
}

func (s *keysServer) lastHeaders() http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.headers
}

func (s *keysServer) url() string { return s.Server.URL + keysPath }

// clock は、試験の時計。進めるには advance を使う。
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// logBuffer は、ログの行を集める（別の goroutine からも書かれる）。
type logBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (l *logBuffer) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logBuffer) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// newTestVerifier は、公開鍵の URL に url を使い、時計を testNow に固定した検証。
func newTestVerifier(t *testing.T, url string) (*Verifier, *clock, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	v, err := NewVerifier(Config{Issuer: testIssuer, KeysURL: url, Audience: testAudience}, logs.logf)
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: testNow}
	v.now = clk.Now
	return v, clk, logs
}

// claims は、検証に通る既定の claims（Identity Platform のセッション Cookie の形）。
func claims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":            testIssuer,
		"aud":            testAudience,
		"sub":            testSub,
		"iat":            now.Unix(),
		"exp":            now.Add(14 * 24 * time.Hour).Unix(),
		"email":          "tanaka@example.com",
		"email_verified": true,
		"name":           "田中 太郎",
		"picture":        "https://lh3.googleusercontent.com/a/test",
		"auth_time":      now.Unix(),
	}
}

// signed は、署名した JWT。kid が空なら kid ヘッダーを付けない。
func signed(t *testing.T, method jwt.SigningMethod, key any, kid string, c jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, c)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// token は、公開鍵の一覧の鍵 A で署名した、通る JWT。mutate で claims を変える（delete や代入）。
func token(t *testing.T, mutate func(jwt.MapClaims)) string {
	t.Helper()
	c := claims(testNow)
	if mutate != nil {
		mutate(c)
	}
	return signed(t, jwt.SigningMethodRS256, keyA, kidA, c)
}
