package auth

// Config は、トークンの検証の設定。Issuer は JWT の iss（Identity Platform のセッション Cookie では https://session.firebase.google.com/<プロジェクト ID>）、
// KeysURL は署名の公開鍵（kid → X.509 証明書の PEM）の一覧の URL（Google の https://www.googleapis.com/identitytoolkit/v3/relyingparty/publicKeys）、
// Audience は JWT の aud（プロジェクト ID）。
type Config struct {
	Issuer   string
	KeysURL  string
	Audience string
}
