package auth

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// 公開鍵の取得: 1 回の待ち時間の上限（接続・応答・本文の読み込みの全部で）と、読む本文の上限
	fetchTimeout = 3 * time.Second
	maxKeysBytes = 1_000_000
	// 取得した鍵を使い続ける時間。過ぎたら取り直す（取り直しに失敗したときは、前の鍵を使い続ける）。Google の応答は 1 日（max-age=86400）覚えてよいとしているが、鍵の入れ替えに早く追いつくため 10 分にしてある
	keysTTL = 600 * time.Second
	// 鍵があるときの取り直しの最小間隔（未知の kid を理由にした取り直しも、この間隔まで）。でたらめな kid のトークンで、公開鍵の取得を増幅させないため
	minRefreshInterval = 60 * time.Second
	// 鍵が 1 つも無いまま取得に失敗したあと、次に取りに行くまでの間隔（その間の要求は、待たせずに 503）
	failureBackoff = 5 * time.Second

	keysUserAgent = "mixsim-api/1.0"
	// 受け付ける RSA 鍵の大きさ（ビット）の下限
	minRSABits = 2048
)

// fetchError は、公開鍵を取れなかった理由。kind は固定の語（timeout・network・redirect・status・too_large・not_json・not_object・no_usable_keys）で、
// ログに出すのはこれだけ。URL・本文・ネットワークのエラーの文（接続先のアドレスが入る）は持たない。
type fetchError struct{ kind string }

func (e *fetchError) Error() string {
	return "auth: 公開鍵を取得できません (" + e.kind + ")"
}

// fetchKind は、取得の失敗のエラーから、ログ用の語を取り出す。
func fetchKind(err error) string {
	var fe *fetchError
	if errors.As(err, &fe) {
		return fe.kind
	}
	return "unknown"
}

// keyCache は、公開鍵の置き場。期限が来たら取り直し、未知の kid は間隔を空けて取り直す。
//
// 取得のあいだも、mu を持ったままにする。同時に来た要求は、取得が終わるのを待って、取れた鍵（取れなければ、失敗の間隔の判断）を使うので、
// 公開鍵への問い合わせは 1 回に束ねられる。待たせる長さは、取得の上限（3 秒）まで。
type keyCache struct {
	url    string
	client *http.Client
	now    func() time.Time
	logf   func(format string, args ...any)

	// 値は上の定数（keysTTL・minRefreshInterval・failureBackoff）
	ttl, minRefresh, backoff time.Duration

	mu          sync.Mutex
	keys        map[string]*rsa.PublicKey
	fetchedAt   time.Time // 最後に取得に成功した時刻（ゼロ = まだ）
	attemptedAt time.Time // 最後に取得を試みた時刻（成功・失敗とも。ゼロ = まだ）
}

func newKeyCache(url string, now func() time.Time, logf func(format string, args ...any)) *keyCache {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &keyCache{
		url: url,
		client: &http.Client{
			Timeout: fetchTimeout,
			// 転送先へは行かない。公開鍵の URL は設定した 1 つだけ（転送で別の場所へ連れて行かれない）。転送の応答は、状態が 200 でないので失敗になる
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				Proxy:             nil,  // 環境の HTTP_PROXY を使わない
				DisableKeepAlives: true, // 10 分に 1 回ほどの取得のために、つなぎっぱなしにしない
			},
		},
		now:        now,
		logf:       logf,
		ttl:        keysTTL,
		minRefresh: minRefreshInterval,
		backoff:    failureBackoff,
	}
}

// get は、kid の鍵。無ければ nil（受け付けない）。鍵が 1 つも無く、取得もできないときは ErrUnavailable。
func (c *keyCache) get(kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	fresh := !c.fetchedAt.IsZero() && now.Sub(c.fetchedAt) < c.ttl
	if fresh {
		if key, ok := c.keys[kid]; ok {
			return key, nil
		}
	}
	interval := c.backoff
	if len(c.keys) > 0 {
		interval = c.minRefresh
	}
	if !c.attemptedAt.IsZero() && now.Sub(c.attemptedAt) < interval {
		if len(c.keys) == 0 {
			return nil, ErrUnavailable
		}
		return c.keys[kid], nil
	}

	c.attemptedAt = c.now()
	keys, err := c.fetch()
	if err != nil {
		c.logf("公開鍵を取得できませんでした (%s)", fetchKind(err)) // URL・本文・エラーの文は出さない
		if len(c.keys) == 0 {
			return nil, ErrUnavailable
		}
		return c.keys[kid], nil // 前の鍵で続ける
	}
	c.keys, c.fetchedAt = keys, c.now()
	return c.keys[kid], nil
}

// fetch は、公開鍵の一覧を取得して、使ってよい鍵を kid で引ける形にする。使える鍵が 1 つも無い一覧は、取得の失敗として扱う。
func (c *keyCache) fetch() (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequest(http.MethodGet, c.url, nil)
	if err != nil {
		return nil, &fetchError{"network"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", keysUserAgent)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, &fetchError{networkKind(err)} // err の文は、接続先の URL・アドレスを含むので捨てる
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return nil, &fetchError{"redirect"}
	case resp.StatusCode != http.StatusOK:
		return nil, &fetchError{"status"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxKeysBytes+1))
	if err != nil {
		return nil, &fetchError{networkKind(err)}
	}
	if len(body) > maxKeysBytes {
		return nil, &fetchError{"too_large"}
	}
	return parseKeys(body)
}

// networkKind は、通信のエラーを timeout か network にする。
func networkKind(err error) string {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return "timeout"
	}
	return "network"
}

// parseKeys は、公開鍵の一覧（JSON のオブジェクトで、kid → X.509 証明書の PEM。Google がセッション Cookie の署名の鍵として配る形）から、
// 使ってよい鍵だけを kid で引ける形にする。JSON のオブジェクトでなければ、使える鍵が 1 つも無ければ、エラー。
func parseKeys(body []byte) (map[string]*rsa.PublicKey, error) {
	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, &fetchError{"not_json"}
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return nil, &fetchError{"not_object"}
	}
	keys := map[string]*rsa.PublicKey{}
	for kid, raw := range obj {
		text, ok := raw.(string)
		if !ok || kid == "" {
			continue // 壊れた 1 件で、ほかの鍵まで使えなくしない（その 1 件だけ捨てる）
		}
		if key, ok := parseCertificateKey(text); ok {
			keys[kid] = key
		}
	}
	if len(keys) == 0 {
		return nil, &fetchError{"no_usable_keys"}
	}
	return keys, nil
}

// parseCertificateKey は、証明書（PEM）から、使ってよい公開鍵（RSA で、2048 ビット以上）を取り出す。
// 使うのは公開鍵だけで、証明書の期限・発行者は見ない（Google の公開鍵は、証明書の形で配られる。Firebase の Admin SDK も、同じく鍵だけを使う）。
func parseCertificateKey(text string) (*rsa.PublicKey, bool) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, false
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < minRSABits {
		return nil, false
	}
	return key, true
}
