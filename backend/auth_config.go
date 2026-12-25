package main

import (
	"net/url"
	"strconv"
	"strings"

	"mixsim/api/internal/auth"
)

// authFromEnv は、AUTH_ISSUER・AUTH_KEYS_URL・AUTH_AUDIENCE がそろっているときだけ、ログインの検証の設定を返す。
// 値は Identity Platform のプロジェクトで決まる（docs/api.md の「環境変数と起動」）。
// 足りない・形が不正なときは nil で、材料の登録が 503 になり、チャットの自由入力は全員を未ログインとして数える（起動は止めない。止めると画面まで開けなくなる）。
// ログに出すのは変数名だけ（URL にユーザー名・パスワードが入っていることがあるため）。
func authFromEnv(get func(string) string, logf func(string, ...any)) *auth.Config {
	urls := map[string]string{}
	var malformed []string
	for _, name := range []string{"AUTH_ISSUER", "AUTH_KEYS_URL"} {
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
	audience := strings.TrimSpace(get("AUTH_AUDIENCE"))
	if urls["AUTH_ISSUER"] == "" || urls["AUTH_KEYS_URL"] == "" || audience == "" {
		return nil
	}
	return &auth.Config{Issuer: urls["AUTH_ISSUER"], KeysURL: urls["AUTH_KEYS_URL"], Audience: audience}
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
