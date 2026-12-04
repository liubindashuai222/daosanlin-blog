package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestRequestContract(t *testing.T) {
	app := application{logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
	handler := app.routes()
	for _, tc := range []struct {
		name, method, path, origin, fetchSite string
		code                                  int
	}{
		{name: "health", method: "GET", path: "/api/health", code: 200},
		{name: "invalid post ID", method: "GET", path: "/api/posts/abc", code: 400},
		{name: "unknown path", method: "GET", path: "/api/missing", code: 404},
		{name: "unknown method", method: "PUT", path: "/api/posts", code: 405},
		{name: "no session", method: "GET", path: "/api/auth/me", code: 401},
		{name: "foreign origin", method: "POST", path: "/api/auth/logout", origin: "http://evil.test:18080", code: 403},
		{name: "foreign port", method: "POST", path: "/api/auth/logout", origin: "http://blog.test:9090", code: 403},
		{name: "foreign scheme", method: "POST", path: "/api/auth/logout", origin: "https://blog.test:18080", code: 403},
		{name: "null origin", method: "POST", path: "/api/auth/logout", origin: "null", code: 403},
		{name: "cross-site fetch", method: "POST", path: "/api/auth/logout", fetchSite: "cross-site", code: 403},
		{name: "same origin", method: "POST", path: "/api/auth/logout", origin: "http://blog.test:18080", code: 204},
		{name: "noncanonical path", method: "GET", path: "/api/health/", code: 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://blog.test:18080"+tc.path, nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			response := serveTestRequest(t, handler, req, tc.code, nil)
			if tc.name == "health" {
				var result struct {
					Status string
					Site   string
					Time   string
				}
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.Status != "ok" || result.Site != "道三林随笔" {
					t.Fatalf("unexpected health response: %+v", result)
				}
				if _, err := time.Parse(time.RFC3339, result.Time); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestMySQLWorkflow(t *testing.T) {
	dsn := integrationDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db := testStore(t, ctx, dsn)
	const adminEmail, adminPassword = "admin@example.com", "admin-example-password"
	if err := db.initialize(ctx, adminEmail, adminPassword); err != nil {
		t.Fatal(err)
	}
	if err := db.initialize(ctx, adminEmail, "another-example-password"); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	uploads, err := openUploadStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := application{
		store: db, uploads: uploads, secureCookie: true,
		logger: slog.New(slog.NewJSONHandler(&logs, nil)),
	}
	handler := app.routes()
	var initial postList
	jsonRequest(t, handler, "GET", "/api/posts", nil, nil, 200, &initial)
	examples := []struct {
		id                           int64
		title, introduction, formula string
	}{
		{id: 1, title: "你好，道三林随笔", introduction: "这是博客的第一个可验证功能。", formula: "P(X"},
		{id: 2, title: "Go 原生 net/http 入门笔记", introduction: "文章详情的路由是", formula: "bmatrix"},
	}
	if initial.Total != len(examples) || len(initial.Items) != len(examples) {
		t.Fatalf("expected two ordered examples, got %+v", initial)
	}
	for i, example := range examples {
		p := initial.Items[i]
		if p.ID != example.id || p.Title != example.title || p.Summary == "" || p.Body != "" || p.Status != statusPublished {
			t.Fatalf("expected published summaries without Markdown, got %+v", p)
		}
		var detail post
		jsonRequest(t, handler, "GET", "/api/posts/"+strconv.FormatInt(example.id, 10), nil, nil, 200, &detail)
		if detail.ID != example.id || detail.Title != example.title || !strings.HasPrefix(detail.Body, example.introduction) {
			t.Fatalf("example %d must have the corrected title and start with its introduction", example.id)
		}
		if !strings.Contains(detail.Body, example.formula) || !strings.Contains(detail.Body, "\x60\x60\x60go") {
			t.Fatalf("example %d should provide a formula and Go code", example.id)
		}
	}
	jsonRequest(t, handler, "GET", "/api/posts/99", nil, nil, 404, nil)
	jsonRequest(t, handler, "GET", "/api/posts/abc", nil, nil, 400, nil)

	authorLogin := credentials{Email: "  AUTHOR@example.com ", Password: "author-example-password"}
	var author user
	authorCookie := responseSession(t, jsonRequest(t, handler, "POST", "/api/auth/register", authorLogin, nil, 201, &author))
	if author.Email != "author@example.com" || author.Role != roleAuthor {
		t.Fatalf("unexpected registration: %+v", author)
	}
	jsonRequest(t, handler, "POST", "/api/auth/register", authorLogin, nil, 409, nil)
	jsonRequest(t, handler, "POST", "/api/auth/login", credentials{Email: author.Email, Password: "wrong-password"}, nil, 401, nil)
	jsonRequest(t, handler, "POST", "/api/auth/login", credentials{Email: seedEmail, Password: "daosanlin-dummy-password"}, nil, 401, nil)
	jsonRequest(t, handler, "POST", "/api/auth/login", credentials{Email: adminEmail, Password: "another-example-password"}, nil, 401, nil)
	var admin user
	adminCookie := responseSession(t, jsonRequest(t, handler, "POST", "/api/auth/login", credentials{Email: adminEmail, Password: adminPassword}, nil, 200, &admin))
	if admin.Role != roleAdmin {
		t.Fatalf("missing admin role: %+v", admin)
	}
	var direct post
	jsonRequest(t, handler, "POST", "/api/studio/posts", postInput{Title: "直接发布", Status: statusPublished}, adminCookie, 201, &direct)
	directID := strconv.FormatInt(direct.ID, 10)
	jsonRequest(t, handler, "GET", "/api/posts/"+directID, nil, nil, 200, nil)
	jsonRequest(t, handler, "DELETE", "/api/studio/posts/"+directID, nil, adminCookie, 204, nil)

	var p post
	input := postInput{Title: "数据库试验", Category: "实验", Body: "  # 原始 Markdown\n\nonly-in-body\n"}
	jsonRequest(t, handler, "POST", "/api/studio/posts", input, authorCookie, 201, &p)
	if p.ID <= 2 || p.Status != statusDraft || p.Body != input.Body || p.AuthorID != author.ID {
		t.Fatalf("unexpected draft: %+v", p)
	}
	path := "/api/posts/" + strconv.FormatInt(p.ID, 10)
	studio := "/api/studio/posts/" + strconv.FormatInt(p.ID, 10)
	filter := "/api/posts?q=only-in-body&category=" + url.QueryEscape(input.Category)
	var list postList
	jsonRequest(t, handler, "GET", path, nil, nil, 404, nil)
	jsonRequest(t, handler, "GET", filter, nil, nil, 200, &list)
	if list.Total != 0 || list.Items == nil || len(list.Items) != 0 {
		t.Fatalf("draft must be invisible and empty list must have items array: %+v", list)
	}
	jsonRequest(t, handler, "GET", "/api/studio/posts", nil, authorCookie, 200, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].Body != "" {
		t.Fatalf("studio list should use summaries: %+v", list)
	}
	jsonRequest(t, handler, "GET", studio, nil, nil, 401, nil)
	jsonRequest(t, handler, "GET", studio, nil, authorCookie, 200, &p)
	if p.Body != input.Body || p.Status != statusDraft {
		t.Fatalf("author should see their complete draft in studio detail: %+v", p)
	}
	jsonRequest(t, handler, "GET", studio, nil, adminCookie, 200, &p)
	if p.Body != input.Body {
		t.Fatalf("admin should see the complete draft in studio detail: %+v", p)
	}
	jsonRequest(t, handler, "GET", "/api/studio/posts", nil, adminCookie, 200, &list)
	if list.Total != 3 {
		t.Fatalf("admin should see every post: %+v", list)
	}

	other := credentials{Email: "other@example.com", Password: "other-example-password"}
	otherCookie := responseSession(t, jsonRequest(t, handler, "POST", "/api/auth/register", other, nil, 201, nil))
	input.Status = statusPending
	jsonRequest(t, handler, "GET", studio, nil, otherCookie, 404, nil)
	jsonRequest(t, handler, "PUT", studio, input, otherCookie, 404, nil)
	jsonRequest(t, handler, "PUT", studio, input, authorCookie, 200, nil)
	jsonRequest(t, handler, "GET", path, nil, nil, 404, nil)
	input.Status = statusPublished
	jsonRequest(t, handler, "POST", "/api/studio/posts", input, authorCookie, 403, nil)
	jsonRequest(t, handler, "PUT", studio, input, authorCookie, 403, nil)
	jsonRequest(t, handler, "PUT", studio, input, adminCookie, 200, nil)
	jsonRequest(t, handler, "GET", studio, nil, authorCookie, 200, &p)
	if p.Status != statusPublished {
		t.Fatalf("author should be able to read their published article in studio: %+v", p)
	}

	jsonRequest(t, handler, "GET", path, nil, nil, 200, &p)
	if p.Status != statusPublished || p.Body != input.Body || p.AuthorID != author.ID {
		t.Fatalf("published detail lost content or author: %+v", p)
	}
	jsonRequest(t, handler, "GET", filter, nil, nil, 200, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != p.ID || list.Items[0].Body != "" {
		t.Fatalf("filtered public list should match without transferring Markdown: %+v", list)
	}

	jsonRequest(t, handler, "PUT", studio, input, authorCookie, 403, nil)
	input.Status = statusDraft
	jsonRequest(t, handler, "PUT", studio, input, authorCookie, 403, nil)
	jsonRequest(t, handler, "DELETE", studio, nil, authorCookie, 403, nil)
	jsonRequest(t, handler, "PUT", studio, input, adminCookie, 200, nil)
	jsonRequest(t, handler, "GET", path, nil, nil, 404, nil)
	jsonRequest(t, handler, "DELETE", studio, nil, authorCookie, 204, nil)

	testUploads(t, handler, authorCookie, uploads)

	// A restart must preserve sessions and user changes to example posts.
	seedEdit := postInput{Title: "管理员编辑后的标题", Body: "管理员编辑后的正文", Category: "Go", Status: statusPublished}
	jsonRequest(t, handler, "PUT", "/api/studio/posts/2", seedEdit, adminCookie, 200, nil)
	jsonRequest(t, handler, "DELETE", "/api/studio/posts/1", nil, adminCookie, 204, nil)
	if err := db.db.Close(); err != nil {
		t.Fatal(err)
	}
	app.store = testStore(t, ctx, dsn)
	if err := app.store.initialize(ctx, adminEmail, adminPassword); err != nil {
		t.Fatal(err)
	}
	handler = app.routes()
	jsonRequest(t, handler, "GET", "/api/posts/1", nil, nil, 404, nil)
	var edited post
	jsonRequest(t, handler, "GET", "/api/posts/2", nil, nil, 200, &edited)
	if edited.Title != seedEdit.Title || edited.Body != seedEdit.Body {
		t.Fatal("initialization overwrote edits to the example")
	}
	jsonRequest(t, handler, "GET", "/api/auth/me", nil, authorCookie, 200, nil)
	rotated := responseSession(t, jsonRequest(t, handler, "POST", "/api/auth/login", authorLogin, authorCookie, 200, nil))
	jsonRequest(t, handler, "GET", "/api/auth/me", nil, authorCookie, 401, nil)
	jsonRequest(t, handler, "POST", "/api/auth/logout", nil, rotated, 204, nil)
	jsonRequest(t, handler, "GET", "/api/auth/me", nil, rotated, 401, nil)

	jsonRequest(t, handler, "GET", "/api/posts?q=private-query", nil, nil, 200, nil)
	jsonRequest(t, handler, "GET", "/api/posts/private-path", nil, nil, 400, nil)
	for _, secret := range []string{adminPassword, authorLogin.Password, adminEmail, author.Email, authorCookie.Value, rotated.Value, "private-query", "private-path"} {
		if strings.Contains(logs.String(), secret) {
			t.Error("access log exposed sensitive request data")
		}
	}
	if !strings.Contains(logs.String(), "\"route\":\"/api/posts/{id}\",\"status\":400") {
		t.Error("access log is missing the route pattern and status")
	}
}

func testUploads(t *testing.T, handler http.Handler, cookie *http.Cookie, uploads *uploadStorage) {
	t.Helper()
	var original bytes.Buffer
	if err := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	send := func(data []byte, expected int, auth *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		file, err := writer.CreateFormFile("file", "test.html")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/uploads", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		if auth != nil {
			req.AddCookie(auth)
		}
		return serveTestRequest(t, handler, req, expected, nil)
	}
	send(original.Bytes(), 401, nil)
	send([]byte("<svg/>"), 415, cookie)
	send(original.Bytes()[:33], 415, cookie)
	send(make([]byte, maxImageBytes+1), 413, cookie)
	response := send(original.Bytes(), 201, cookie)
	var uploaded struct{ URL string }
	if err := json.Unmarshal(response.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(uploaded.URL, "/uploads/") || !strings.HasSuffix(uploaded.URL, ".png") {
		t.Fatalf("incorrect upload URL: %q", uploaded.URL)
	}
	uploads.fileCount = maxStoredFiles
	full := send(original.Bytes(), 409, cookie)
	if !strings.Contains(full.Body.String(), "4096") {
		t.Fatal("quota response should include the limit")
	}
	req := httptest.NewRequest("GET", uploaded.URL, nil)
	response = serveTestRequest(t, handler, req, 200, nil)
	if response.Header().Get("Content-Type") != "image/png" || !bytes.Equal(response.Body.Bytes(), original.Bytes()) {
		t.Fatal("served image does not match uploaded PNG")
	}
}

func TestUploadQuotaCountsExistingAndConcurrentFiles(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	file, err := os.Create(existing)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxStoredBytes - 4); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	uploads, err := openUploadStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := uploads.saveImage(strings.NewReader("test"), 4, imageTypes["png"])
			done <- err
		}()
	}
	var saved, rejected int
	for range 2 {
		switch err := <-done; {
		case err == nil:
			saved++
		case errors.Is(err, errUploadQuota):
			rejected++
		default:
			t.Fatal(err)
		}
	}
	if saved != 1 || rejected != 1 || uploads.usedBytes != maxStoredBytes || uploads.fileCount != 2 {
		t.Fatalf("expected a single reservation, saved=%d rejected=%d bytes=%d files=%d", saved, rejected, uploads.usedBytes, uploads.fileCount)
	}
	info, err := os.Stat(existing)
	if err != nil || info.Size() != maxStoredBytes-4 {
		t.Fatal("existing file must survive a quota error")
	}
}

func TestOperationLogsRedactSensitiveDetails(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	logOperationError(logger, "write image", &os.PathError{Op: "open", Path: "private-path", Err: syscall.ENOSPC})
	logOperationError(logger, "write image", &os.PathError{Op: "open", Path: "private-path", Err: syscall.EACCES})
	logOperationError(logger, "write image", context.DeadlineExceeded)
	logOperationError(logger, "write record", &mysql.MySQLError{
		Number: 1062, SQLState: [5]byte{'2', '3', '0', '0', '0'}, Message: "private-email",
	})
	for _, expected := range []string{"\"error_type\":\"*fs.PathError\"", "ENOSPC", "EACCES", "\"reason\":\"timeout\"", "\"sqlstate\":\"23000\""} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("missing diagnostic %s", expected)
		}
	}
	if strings.Contains(logs.String(), "private-path") || strings.Contains(logs.String(), "private-email") {
		t.Error("unexpected details in diagnostic logs")
	}
}

func jsonRequest(t *testing.T, handler http.Handler, method, path string, input any, cookie *http.Cookie, status int, output any) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	if input != nil {
		if err := json.NewEncoder(&body).Encode(input); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &body)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serveTestRequest(t, handler, req, status, output)
}

func serveTestRequest(t *testing.T, handler http.Handler, req *http.Request, status int, output any) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != status {
		t.Fatalf("%s %s: got %d, want %d; body %s", req.Method, req.URL.Path, recorder.Code, status, recorder.Body)
	}
	if status >= 400 {
		var errResponse struct{ Error string }
		if err := json.Unmarshal(recorder.Body.Bytes(), &errResponse); err != nil || errResponse.Error == "" {
			t.Fatalf("expected JSON error, got %s", recorder.Body)
		}
	}
	if output != nil {
		if err := json.Unmarshal(recorder.Body.Bytes(), output); err != nil {
			t.Fatal(err)
		}
	}
	return recorder
}

func responseSession(t *testing.T, res *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	result := res.Result()
	defer result.Body.Close()
	for _, cookie := range result.Cookies() {
		if cookie.Name == sessionCookie && cookie.HttpOnly && cookie.Secure && cookie.SameSite == http.SameSiteLaxMode && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatal("expected secure HTTP-only same-site cookie")
	return nil
}

func integrationDatabase(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("TEST_MYSQL_DSN")
	if raw == "" {
		t.Skip("set TEST_MYSQL_DSN to run the MySQL workflow")
	}
	cfg, err := mysql.ParseDSN(raw)
	if err != nil {
		t.Fatal("invalid TEST_MYSQL_DSN")
	}
	cfg.DBName = ""
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatalf("could not configure test connection: %T", err)
	}
	db := sql.OpenDB(connector)
	t.Cleanup(func() { db.Close() })

	var id [8]byte
	rand.Read(id[:])
	name := "blog_test_" + hex.EncodeToString(id[:])
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "CREATE DATABASE "+name+" CHARACTER SET utf8mb4"); err != nil {
		t.Fatalf("create isolated test database: %T (MySQL code %d)", err, mysqlErrorNumber(err))
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, "DROP DATABASE "+name); err != nil {
			t.Errorf("drop isolated test database: %T (MySQL code %d)", err, mysqlErrorNumber(err))
		}
	})
	cfg.DBName = name
	return cfg.FormatDSN()
}

func testStore(t *testing.T, ctx context.Context, dsn string) *store {
	t.Helper()
	db, err := openStore(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to isolated test database: %T (MySQL code %d)", err, mysqlErrorNumber(err))
	}
	t.Cleanup(func() { db.db.Close() })
	return db
}
