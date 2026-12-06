package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type application struct {
	store        *store
	uploads      *uploadStorage
	secureCookie bool
	logger       *slog.Logger
}

type postList struct {
	Total int    `json:"total"`
	Items []post `json:"items"`
}

func (app *application) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", methods{http.MethodGet: health}.serve)
	mux.HandleFunc("/api/posts", methods{http.MethodGet: app.listPosts}.serve)
	mux.HandleFunc("/api/posts/{id}", methods{http.MethodGet: app.getPost}.serve)
	mux.HandleFunc("/api/auth/register", methods{http.MethodPost: app.register}.serve)
	mux.HandleFunc("/api/auth/login", methods{http.MethodPost: app.login}.serve)
	mux.HandleFunc("/api/auth/me", methods{http.MethodGet: app.me}.serve)
	mux.HandleFunc("/api/auth/logout", methods{http.MethodPost: app.logout}.serve)
	mux.HandleFunc("/api/studio/posts", methods{http.MethodGet: app.listStudioPosts, http.MethodPost: app.createPost}.serve)
	mux.HandleFunc("/api/studio/posts/{id}", methods{http.MethodGet: app.getStudioPost, http.MethodPut: app.updatePost, http.MethodDelete: app.deletePost}.serve)
	mux.HandleFunc("/api/uploads", methods{http.MethodPost: app.uploadImage}.serve)
	mux.HandleFunc("/uploads/{name}", methods{http.MethodGet: app.serveImage}.serve)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})

	return app.logAccess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if !fromSameOrigin(r) {
			writeError(w, http.StatusForbidden, "请求来源与本站不一致")
			return
		}
		// Disable ServeMux path-cleaning redirects so errors stay JSON and logs use route patterns.
		escapedPath := r.URL.EscapedPath()
		if path.Clean(escapedPath) != escapedPath {
			writeError(w, http.StatusNotFound, "接口不存在")
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

type methods map[string]http.HandlerFunc

func (m methods) serve(w http.ResponseWriter, r *http.Request) {
	if handler := m[r.Method]; handler != nil {
		handler(w, r)
		return
	}
	if r.Method == http.MethodHead && m[http.MethodGet] != nil {
		m[http.MethodGet](w, r)
		return
	}
	allowed := make([]string, 0, len(m)+1)
	for method := range m {
		allowed = append(allowed, method)
	}
	if m[http.MethodGet] != nil {
		allowed = append(allowed, http.MethodHead)
	}
	slices.Sort(allowed)
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	writeError(w, http.StatusMethodNotAllowed, "接口不支持此请求方法")
}

func fromSameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-site", "cross-site":
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true // Command-line clients can make requests without an Origin header.
	}
	if len(origins) != 1 {
		return false
	}
	origin, err := url.Parse(origins[0])
	if err != nil || origin.Host == "" || origin.User != nil || origin.Path != "" ||
		origin.ForceQuery || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := &url.URL{Scheme: scheme, Host: r.Host}
	return origin.Scheme == scheme && strings.EqualFold(origin.Hostname(), host.Hostname()) &&
		originPort(origin) == originPort(host)
}

func originPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

type accessResponse struct {
	http.ResponseWriter
	status int
}

func (w *accessResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *accessResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *accessResponse) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (app *application) logAccess(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		res := &accessResponse{ResponseWriter: w}
		next.ServeHTTP(res, r)
		method := r.Method
		switch method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions:
		default:
			method = "OTHER"
		}
		if res.status == 0 {
			res.status = http.StatusOK
		}
		app.logger.Info("request", "method", method, "route", r.Pattern, "status", res.status, "duration_ms", time.Since(start).Milliseconds())
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		if err = decoder.Decode(new(any)); err == io.EOF {
			return true
		}
	}
	var sizeError *http.MaxBytesError
	if errors.As(err, &sizeError) {
		writeError(w, http.StatusRequestEntityTooLarge, "请求内容超出大小限制")
	} else {
		writeError(w, http.StatusBadRequest, "请提交符合接口字段要求的 JSON 对象")
	}
	return false
}

func (app *application) internalError(w http.ResponseWriter, operation string, err error) {
	logOperationError(app.logger, operation, err)
	writeError(w, http.StatusInternalServerError, "服务暂时不可用")
}

func health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"site":   "道三林随笔",
		"time":   time.Now().Format(time.RFC3339),
	})
}

func (app *application) listPosts(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	if utf8.RuneCountInString(query) > 200 || utf8.RuneCountInString(category) > 80 {
		writeError(w, http.StatusBadRequest, "搜索词或分类名称过长")
		return
	}
	items, err := app.store.publicPosts(r.Context(), query, category)
	if err != nil {
		app.internalError(w, "list public posts", err)
		return
	}
	writeJSON(w, http.StatusOK, postList{Total: len(items), Items: items})
}

func postID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "文章 ID 必须为正整数")
		return 0, false
	}
	return id, true
}

func (app *application) getPost(w http.ResponseWriter, r *http.Request) {
	id, ok := postID(w, r)
	if !ok {
		return
	}
	p, err := app.store.publishedPost(r.Context(), id)
	if err != nil {
		app.postError(w, "read public post", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (app *application) listStudioPosts(w http.ResponseWriter, r *http.Request) {
	account, ok := app.requireUser(w, r)
	if !ok {
		return
	}
	items, err := app.store.studioPosts(r.Context(), account)
	if err != nil {
		app.internalError(w, "list studio posts", err)
		return
	}
	writeJSON(w, http.StatusOK, postList{Total: len(items), Items: items})
}

func (app *application) getStudioPost(w http.ResponseWriter, r *http.Request) {
	account, ok := app.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := postID(w, r)
	if !ok {
		return
	}
	p, err := app.store.studioPost(r.Context(), id, account)
	if err != nil {
		app.postError(w, "read studio post", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func readPost(w http.ResponseWriter, r *http.Request, account user) (postInput, bool) {
	var input postInput
	if !readJSON(w, r, 2<<20, &input) {
		return postInput{}, false
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Summary = strings.TrimSpace(input.Summary)
	input.Category = strings.TrimSpace(input.Category)
	if input.Title == "" || utf8.RuneCountInString(input.Title) > 200 {
		writeError(w, http.StatusBadRequest, "文章标题应为 1 至 200 个字符")
		return postInput{}, false
	}
	if utf8.RuneCountInString(input.Summary) > 500 || utf8.RuneCountInString(input.Category) > 80 {
		writeError(w, http.StatusBadRequest, "摘要最多 500 个字符，分类最多 80 个字符")
		return postInput{}, false
	}
	if len(input.Body) > 256<<10 {
		writeError(w, http.StatusRequestEntityTooLarge, "Markdown 正文最多 256 KiB")
		return postInput{}, false
	}
	if input.Status == "" && r.Method == http.MethodPost {
		input.Status = statusDraft
	}
	switch input.Status {
	case statusDraft, statusPending:
	case statusPublished:
		if account.Role != roleAdmin {
			writeError(w, http.StatusForbidden, "只有管理员可以发布文章")
			return postInput{}, false
		}
	default:
		writeError(w, http.StatusBadRequest, "文章状态必须为 draft、pending 或 published")
		return postInput{}, false
	}
	return input, true
}

func (app *application) createPost(w http.ResponseWriter, r *http.Request) {
	account, ok := app.requireUser(w, r)
	if !ok {
		return
	}
	input, ok := readPost(w, r, account)
	if !ok {
		return
	}
	p, err := app.store.createPost(r.Context(), account.ID, input)
	if err != nil {
		app.internalError(w, "create post", err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (app *application) updatePost(w http.ResponseWriter, r *http.Request) {
	account, ok := app.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := postID(w, r)
	if !ok {
		return
	}
	input, ok := readPost(w, r, account)
	if !ok {
		return
	}
	p, err := app.store.updatePost(r.Context(), id, account, input)
	if err != nil {
		app.postError(w, "update post", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (app *application) deletePost(w http.ResponseWriter, r *http.Request) {
	account, ok := app.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := postID(w, r)
	if !ok {
		return
	}
	if err := app.store.deletePost(r.Context(), id, account); err != nil {
		app.postError(w, "delete post", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *application) postError(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "文章不存在")
	case errors.Is(err, errPostRestricted):
		writeError(w, http.StatusForbidden, "已发布的文章只能由管理员修改或撤回")
	default:
		app.internalError(w, operation, err)
	}
}
