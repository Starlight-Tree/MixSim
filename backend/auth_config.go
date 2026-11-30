package main

import (
	"net/url"
	"strconv"
	"strings"

	"mixsim/api/internal/auth"
)

// 画面の JWT の対象（aud）の既定。frontend/src/lib/auth.ts の DEFAULT_AUDIENCE と同じ値。
const defaultAuthAudience = "mixsim"

// authFromEnv は、AUTH_ISSUER と AUTH_JWKS_URL がそろっているときだけ、ログインの検証の設定を返す（TownScan の config と同じ規則）。
// 足りない・形が不正なときは nil で、材料の登録が 503 になるだけ（起動は止めない。止めると画面まで開けなくなる）。
// ログに出すのは変数名だけ（URL にユーザー名・パスワードが入っていることがあるため）。
func authFromEnv(get func(string) string, logf func(string, ...any)) *auth.Config {
	urls := map[string]string{}
	var malformed []string
	for _, name := range []string{"AUTH_ISSUER", "AUTH_JWKS_URL"} {
		raw := strings.TrimSpace(get(name))
		if raw == "" {
			continue
		}
		u, ok := httpURL(raw)
		if !ok {
			malformed = append(malformed, name)
			continue
		}
		urls[name] = u
	}
	if len(malformed) > 0 {
		logf("環境変数 %s は http(s) の URL ではないため、ログインの検証を無効にしました", strings.Join(malformed, "・"))
		return nil
	}
	if urls["AUTH_ISSUER"] == "" || urls["AUTH_JWKS_URL"] == "" {
		return nil
	}
	audience := strings.TrimSpace(get("AUTH_AUDIENCE"))
	if audience == "" {
		audience = defaultAuthAudience
	}
	return &auth.Config{Issuer: urls["AUTH_ISSUER"], JWKSURL: urls["AUTH_JWKS_URL"], Audience: audience}
}

// httpURL は、末尾の / を外した URL。http(s) 以外・ホストなし・読めない形は false。
func httpURL(raw string) (string, bool) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if s := strings.ToLower(u.Scheme); s != "http" && s != "https" {
		return "", false
	}
	if u.Hostname() == "" {
		return "", false
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 0 || n > 65535 {
			return "", false
		}
	}
	return raw, true
}
