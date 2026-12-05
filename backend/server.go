package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mixsim/api/internal/auth"
)

// errNotFound は、指定した id の行がないとき。
var errNotFound = errors.New("not found")

// errDuplicate は、同じ行がもうあって登録できないとき。
var errDuplicate = errors.New("duplicate")

// store は API が読み書きするデータ。DB を読むのは pgStore（store.go）で、本番はその読み取りを cachedStore（cache.go）が覚える。
type store interface {
	ReferenceData(ctx context.Context) (ReferenceData, error)
	Materials(ctx context.Context, id *int) ([]Material, error)
	Mixes(ctx context.Context, id *int) ([]Mix, error)
	TestResults(ctx context.Context) ([]TestResult, error)
	Insulation(ctx context.Context) (Insulation, error)
	CreateMaterial(ctx context.Context, material NewMaterial) (int, error)
}

// authenticator は、ログインの確認。本番の実装は *auth.Verifier。
type authenticator interface {
	// Verify は、受け付けないときは auth.ErrInvalidToken、鍵が取れないときは auth.ErrUnavailable を返す。
	Verify(token string) (auth.Identity, error)
}

type server struct {
	store   store
	authn   authenticator // nil = ログインは未設定（材料の登録は 503）
	allowed registrants   // 材料を登録してよい人
	logf    func(string, ...any)
	chat    *chatService // nil = チャットの自由入力は 503（ボタンの操作は使える）
}

// newServer は経路を組み立てる。POST /api/materials（許可した人のログインが必要）と POST /api/chat/turn のほかは読み取りだけで、決めた方法以外は 405。
// チャットは未設定（自由入力は 503 chat_disabled）。
func newServer(s store, authn authenticator, allowed registrants, logf func(string, ...any)) http.Handler {
	return newServerWithChat(s, authn, allowed, logf, nil)
}

// newServerWithChat は、チャットの設定つき。
func newServerWithChat(s store, authn authenticator, allowed registrants, logf func(string, ...any), chat *chatService) http.Handler {
	srv := &server{store: s, authn: authn, allowed: allowed, logf: logf, chat: chat}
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
			mux.HandleFunc("POST "+route.path, srv.requireRegistrant(srv.createMaterial))
			allow += ", POST"
		}
		mux.HandleFunc(route.path, methodNotAllowed(allow))
	}
	mux.HandleFunc("POST /api/chat/turn", srv.chatTurn)
	mux.HandleFunc("/api/chat/turn", methodNotAllowed("POST"))
	mux.HandleFunc("POST /api/chat/report-pdf", srv.chatReportPDF)
	mux.HandleFunc("/api/chat/report-pdf", methodNotAllowed("POST"))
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
		status, data = http.StatusInternalServerError, []byte(`{"detail":"内部でエラーが起きました"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeError の文は固定。例外の文字列や接続の情報は入れない。
func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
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

func (s *server) referenceData(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.ReferenceData(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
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
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"materials": rows})
}

func (s *server) material(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.store.Materials(r.Context(), &id)
	if err == nil && len(rows) == 0 {
		err = errNotFound
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rows[0])
}

// requireRegistrant は、正しい JWT（Authorization: Bearer）があり、材料の登録を許可した人の要求だけを通す。本文を読む前に確かめる。
// 応答は固定の文で、理由は返さない。ログに残すのは失敗の種類だけ（トークン・ヘッダーの値・メールアドレスは出さない）。
func (s *server) requireRegistrant(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.authn == nil {
			writeError(w, http.StatusServiceUnavailable, "ログインが設定されていません")
			return
		}
		token, ok := auth.BearerToken(r.Header.Get("Authorization"))
		if !ok {
			unauthorized(w)
			return
		}
		identity, err := s.authn.Verify(token)
		if errors.Is(err, auth.ErrUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "ログインを確認できません")
			return
		}
		if err != nil {
			s.logf("認証に失敗しました (reason=%s)", auth.Reason(err))
			unauthorized(w)
			return
		}
		if !s.allowed.allows(identity) {
			s.logf("材料の登録を断りました（許可していない人）")
			writeError(w, http.StatusForbidden, "材料を登録する権限がありません")
			return
		}
		next(w, r)
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "ログインが必要です")
}

// readNewMaterial は本文の JSON を読む。決めた 3 項目だけで、どれも空でない 100 文字までの 1 行。
func readNewMaterial(w http.ResponseWriter, r *http.Request) (NewMaterial, bool) {
	var material NewMaterial
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&material) != nil {
		return material, false
	}
	// JSON の後ろに、続きがあってはいけない
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return material, false
	}
	for _, field := range []*string{&material.Name, &material.Category, &material.NameKana} {
		*field = strings.TrimSpace(*field)
		// 制御文字の NUL は、DB が受け付けない
		if *field == "" || utf8.RuneCountInString(*field) > 100 || strings.ContainsFunc(*field, unicode.IsControl) {
			return material, false
		}
	}
	return material, true
}

func (s *server) createMaterial(w http.ResponseWriter, r *http.Request) {
	// application/json に限る
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type は application/json にしてください")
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
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mixes": rows})
}

func (s *server) mix(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.store.Mixes(r.Context(), &id)
	if err == nil && len(rows) == 0 {
		err = errNotFound
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rows[0])
}

func (s *server) testResults(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.TestResults(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"test_results": rows})
}

func (s *server) insulation(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.Insulation(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}
