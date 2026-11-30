package auth

// Config は、JWT の検証の設定。Issuer は画面の BETTER_AUTH_URL（JWT の iss）、JWKSURL は API から届く JWKS の URL
// （compose の中では http://frontend:3000/api/auth/jwks）、Audience は JWT の aud（画面側の JWT_AUDIENCE と同じ値）。
type Config struct {
	Issuer   string
	JWKSURL  string
	Audience string
}
