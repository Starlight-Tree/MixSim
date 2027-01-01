package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mixsim/api/internal/auth"
)

var errNotFound = errors.New("not found")

var errDuplicate = errors.New("duplicate")

// store は API が読み書きするデータ。DB を読むのは pgStore（store.go）で、本番はその読み取りを cachedStore（cache.go）が覚える。
type store interface {
	ReferenceData(ctx context.Context) (ReferenceData, error)
	Materials(ctx context.Context, id *int) ([]Material, error)
	Mixes(ctx context.Context, id *int) ([]Mix, error)
	TestResults(ctx context.Context) ([]TestResult, error)
	Insulation(ctx context.Context) (Insulation, error)
	CreateMaterial(ctx context.Context, material NewMaterial) (int, error)
	CreateMeasurement(ctx context.Context, record measurementRecord) (CreatedMeasurement, error)
	DeleteMeasurement(ctx context.Context, batchID int) error
}

// authenticator は、ログインの確認。本番の実装は *auth.Verifier。
type authenticator interface {
	// Verify は、受け付けないときは auth.ErrInvalidToken、鍵が取れないときは auth.ErrUnavailable を返す。
	Verify(token string) (auth.Identity, error)
}

type server struct {
	store       store
	authn       authenticator // nil = ログインは未設定（登録は 503）
	allowed     registrants   // 材料と測定値を登録してよい人
	logf        func(string, ...any)
	chat        *chatService       // nil = チャットの自由入力は 503（ボタンの操作は使える）
	predictions *predictionService // nil = 予測は 503
}

// newServer は経路を組み立てる。書くのは POST /api/materials・POST /api/measurements・DELETE /api/measurements/{id}・POST /api/prediction-models と、その activate（ここまでは、許可した人のログインが必要）・POST /api/chat/turn（回数）・POST /api/predictions（最初の学習）だけで、決めた方法以外は 405。
// チャットと予測は未設定（自由入力と予測は 503）。
func newServer(s store, authn authenticator, allowed registrants, logf func(string, ...any)) http.Handler {
	return newServerWithChat(s, authn, allowed, logf, nil)
}

func newServerWithChat(s store, authn authenticator, allowed registrants, logf func(string, ...any), chat *chatService) http.Handler {
	return newFullServer(s, authn, allowed, logf, chat, nil)
}

func newFullServer(s store, authn authenticator, allowed registrants, logf func(string, ...any), chat *chatService, predictions *predictionService) http.Handler {
	srv := &server{store: s, authn: authn, allowed: allowed, logf: logf, chat: chat, predictions: predictions}
	routes := []struct {
		path    string
		handler http.HandlerFunc
	}{
		{"/health", srv.health},
		{"/api/reference-data", srv.referenceData},
		{"/api/materials", srv.materials},
		{"/api/materials/{id}", srv.material},
		{"/api/mixes", srv.mixes},
		{"/api/mixes/{id}", srv.mix},
		{"/api/test-results", srv.testResults},
		{"/api/insulation-products", srv.insulation},
	}
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.HandleFunc("GET "+route.path, route.handler)
		allow := "GET, HEAD"
		if route.path == "/api/materials" {
			mux.HandleFunc("POST "+route.path, srv.requireRegistrant("材料を登録する権限がありません", srv.createMaterial))
			allow += ", POST"
		}
		mux.HandleFunc(route.path, methodNotAllowed(allow))
	}
	mux.HandleFunc("GET /api/me", srv.me)
	mux.HandleFunc("/api/me", methodNotAllowed("GET, HEAD"))
	mux.HandleFunc("POST /api/measurements", srv.requireRegistrant(textNotRegistrant, srv.createMeasurement))
	mux.HandleFunc("/api/measurements", methodNotAllowed("POST"))
	mux.HandleFunc("DELETE /api/measurements/{id}", srv.requireRegistrant(textNotRegistrant, srv.deleteMeasurement))
	mux.HandleFunc("/api/measurements/{id}", methodNotAllowed("DELETE"))
	mux.HandleFunc("POST /api/chat/turn", srv.chatTurn)
	mux.HandleFunc("/api/chat/turn", methodNotAllowed("POST"))
	mux.HandleFunc("POST /api/chat/report-pdf", srv.chatReportPDF)
	mux.HandleFunc("/api/chat/report-pdf", methodNotAllowed("POST"))
	mux.HandleFunc("POST /api/predictions", srv.createPrediction)
	mux.HandleFunc("/api/predictions", methodNotAllowed("POST"))
	mux.HandleFunc("GET /api/prediction-models", srv.requireRegistrant(textNotRegistrant, srv.withPredictions(srv.predictionModels)))
	mux.HandleFunc("POST /api/prediction-models", srv.requireRegistrant(textNotRegistrant, srv.withPredictions(srv.createPredictionModel)))
	mux.HandleFunc("/api/prediction-models", methodNotAllowed("GET, HEAD, POST"))
	mux.HandleFunc("POST /api/prediction-models/{id}/activate", srv.requireRegistrant(textNotRegistrant, srv.withPredictions(srv.activatePredictionModel)))
	mux.HandleFunc("/api/prediction-models/{id}/activate", methodNotAllowed("POST"))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "見つかりません")
	})
	return srv.logged(mux)
}

func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", allow)
		writeError(w, http.StatusMethodNotAllowed, "この操作はできません")
	}
}

// writeJSON は、先に全体を JSON にしてから書く（途中で失敗した応答を返さない）。
func writeJSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "内部でエラーが起きました")
		return
	}
	writeBody(w, status, "application/json; charset=utf-8", data)
}

func writeBody(w http.ResponseWriter, status int, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeProblem(w, status, detail, nil)
}

// writeProblem は、誤りの応答（RFC 9457 の application/problem+json）。type を省くと about:blank の意味になり、title は状態の名前にする。
// detail は固定の文で、例外の文字列や接続の情報は入れない。extra は、画面が見分けるための項目（code・fields・mix_id）。
func writeProblem(w http.ResponseWriter, status int, detail string, extra map[string]any) {
	problem := map[string]any{"title": http.StatusText(status), "status": status, "detail": detail}
	maps.Copy(problem, extra)
	// 値は文字列・数・文字列の map だけなので、JSON にできないことはない
	data, _ := json.Marshal(problem)
	writeBody(w, status, "application/problem+json", data)
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "見つかりません")
		return
	}
	s.logf("%s %s の処理に失敗しました (%T)", r.Method, r.Pattern, err)
	writeError(w, http.StatusInternalServerError, "内部でエラーが起きました")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// logged は共通のヘッダー、panic の回復、1 行のログ。
func (s *server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		recorder.Header().Set("X-Content-Type-Options", "nosniff")
		recorder.Header().Set("Cache-Control", "no-store")
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logf("panic (%T)", recovered)
				writeError(recorder, http.StatusInternalServerError, "内部でエラーが起きました")
			}
			// 死活確認は数秒おきに来るので、成功は記録しない
			if r.URL.Path != "/health" || recorder.status != http.StatusOK {
				s.logf("%s %q %d %s", r.Method, r.URL.Path, recorder.status, time.Since(started).Round(time.Millisecond))
			}
		}()
		next.ServeHTTP(recorder, r)
	})
}

/* ---------- 経路 ---------- */

// health は、API が応答できるかだけを返す。DB は読まない（呼ぶたびに DB へ問い合わせないように）。DB への接続は、起動のときに確かめる。
func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) respond(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// serveOne は、経路の id の 1 件を返す。なければ「見つからない」。
func serveOne[T any](s *server, w http.ResponseWriter, r *http.Request, load func(context.Context, *int) ([]T, error)) {
	id, err := pathID(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := load(r.Context(), &id)
	if err == nil && len(rows) == 0 {
		err = errNotFound
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rows[0])
}

func (s *server) referenceData(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.ReferenceData(r.Context())
	s.respond(w, r, data, err)
}

// pathID は 1 以上の整数の id。ほかは「見つからない」。
func pathID(r *http.Request) (int, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil || id < 1 {
		return 0, errNotFound
	}
	return int(id), nil
}

func (s *server) materials(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Materials(r.Context(), nil)
	s.respond(w, r, map[string]any{"materials": rows}, err)
}

func (s *server) material(w http.ResponseWriter, r *http.Request) {
	serveOne(s, w, r, s.store.Materials)
}

// verifyLogin は、正しい JWT（Authorization: Bearer）の人だけを通す（登録とチャットで同じ確認）。
// 断る応答は固定の文で、理由は返さない。書くのは refuse（誤りの形が経路で違うため）。
// ログに残すのは失敗の種類だけ（トークン・ヘッダーの値・メールアドレスは出さない）。logLabel は、その行の頭に付ける。
func (s *server) verifyLogin(w http.ResponseWriter, r *http.Request, logLabel string, refuse func(w http.ResponseWriter, status int, code, detail string)) (auth.Identity, bool) {
	unauthorized := func() (auth.Identity, bool) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		refuse(w, http.StatusUnauthorized, codeLoginRequired, "ログインが必要です")
		return auth.Identity{}, false
	}
	if s.authn == nil {
		refuse(w, http.StatusServiceUnavailable, codeLoginUnavailable, "ログインが設定されていません")
		return auth.Identity{}, false
	}
	token, ok := auth.BearerToken(r.Header.Get("Authorization"))
	if !ok {
		return unauthorized()
	}
	identity, err := s.authn.Verify(token)
	if errors.Is(err, auth.ErrUnavailable) {
		refuse(w, http.StatusServiceUnavailable, codeLoginUnavailable, "ログインを確認できません")
		return auth.Identity{}, false
	}
	if err != nil {
		s.logf("%s認証に失敗しました (reason=%s)", logLabel, auth.Reason(err))
		return unauthorized()
	}
	return identity, true
}

// login は、ログインの確認（誤りの応答は、登録の経路の形）。
func (s *server) login(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	return s.verifyLogin(w, r, "", func(w http.ResponseWriter, status int, _, detail string) { writeError(w, status, detail) })
}

// requireRegistrant は、ログインしていて、登録を許可した人の要求だけを通す。本文を読む前に確かめる。forbidden は、許可していない人への文。
func (s *server) requireRegistrant(forbidden string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		identity, ok := s.login(w, r)
		if !ok {
			return
		}
		if !s.allowed.allows(identity) {
			s.logf("%s を断りました（許可していない人）", r.Pattern)
			writeError(w, http.StatusForbidden, forbidden)
			return
		}
		next(w, r)
	}
}

// me は、ログイン中の人が登録できる人か。画面がボタンを出すかを決めるためだけの物で、登録の経路は、いつも自分で確かめる（requireRegistrant）。
func (s *server) me(w http.ResponseWriter, r *http.Request) {
	if identity, ok := s.login(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]bool{"can_register": s.allowed.allows(identity)})
	}
}

func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type は application/json にしてください")
		return false
	}
	return true
}

// readJSON は、limit バイトまでの本文を 1 つの JSON として読む。知らない項目と、後ろの続きは受け付けない。
func readJSON(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil {
		return false
	}
	_, err := decoder.Token()
	return errors.Is(err, io.EOF)
}

// readNewMaterial は本文の JSON を読む。決めた 3 項目だけで、どれも空でない 100 文字までの 1 行。
func readNewMaterial(w http.ResponseWriter, r *http.Request) (NewMaterial, bool) {
	var material NewMaterial
	if !readJSON(w, r, 4096, &material) {
		return material, false
	}
	for _, field := range []*string{&material.Name, &material.Category, &material.NameKana} {
		if !trimLine(field) {
			return material, false
		}
	}
	return material, true
}

// trimLine は、前後の空白を取る。空でない 100 文字までの 1 行なら true。
func trimLine(field *string) bool {
	*field = strings.TrimSpace(*field)
	// 制御文字の NUL は、DB が受け付けない
	return *field != "" && utf8.RuneCountInString(*field) <= 100 && !strings.ContainsFunc(*field, unicode.IsControl)
}

func (s *server) createMaterial(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	material, ok := readNewMaterial(w, r)
	if !ok {
		writeError(w, http.StatusBadRequest, "入力が正しくありません")
		return
	}
	id, err := s.store.CreateMaterial(r.Context(), material)
	if errors.Is(err, errDuplicate) {
		writeError(w, http.StatusConflict, "同じ材料がもう登録されています")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/materials/"+strconv.Itoa(id))
	writeJSON(w, http.StatusCreated, map[string]int{"id": id})
}

func (s *server) mixes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Mixes(r.Context(), nil)
	s.respond(w, r, map[string]any{"mixes": rows}, err)
}

func (s *server) mix(w http.ResponseWriter, r *http.Request) {
	serveOne(s, w, r, s.store.Mixes)
}

func (s *server) testResults(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.TestResults(r.Context())
	s.respond(w, r, map[string]any{"test_results": rows}, err)
}

func (s *server) insulation(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.Insulation(r.Context())
	s.respond(w, r, data, err)
}
