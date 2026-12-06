package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	roleAuthor      = "author"
	roleAdmin       = "admin"
	statusDraft     = "draft"
	statusPending   = "pending"
	statusPublished = "published"
)

var (
	errEmailTaken     = errors.New("email is already in use")
	errPostRestricted = errors.New("only an admin can modify a published article")
)

type user struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

type post struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Summary   string    `json:"summary"`
	Body      string    `json:"body"`
	Category  string    `json:"category"`
	Status    string    `json:"status"`
	AuthorID  int64     `json:"author_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type postInput struct {
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Body     string `json:"body"`
	Category string `json:"category"`
	Status   string `json:"status"`
}

type store struct {
	db *sql.DB
}

func openStore(ctx context.Context, dsn string) (*store, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, errors.New("invalid MYSQL_DSN format")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.MultiStatements = false
	cfg.Logger = log.New(io.Discard, "", 0)
	if cfg.Collation == "" {
		cfg.Collation = "utf8mb4_0900_ai_ci"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 10 * time.Second
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db: db}, nil
}

func mysqlErrorNumber(err error) uint16 {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number
	}
	return 0
}

func logOperationError(logger *slog.Logger, operation string, err error) {
	// MySQL error messages can include values from queries, including email addresses.
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		state := ""
		if mysqlErr.SQLState != [5]byte{} {
			state = string(mysqlErr.SQLState[:])
		}
		logger.Error("operation failed", "operation", operation, "mysql_code", mysqlErr.Number, "sqlstate", state)
		return
	}
	logger.Error("operation failed", "operation", operation, "error_type", fmt.Sprintf("%T", err), "reason", diagnosticReason(err))
}

func diagnosticReason(err error) string {
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return "ENOSPC"
	case errors.Is(err, syscall.EACCES):
		return "EACCES"
	case errors.Is(err, syscall.EPERM):
		return "EPERM"
	case errors.Is(err, syscall.EROFS):
		return "EROFS"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "ECONNREFUSED"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	return "unknown"
}

type session struct {
	token     string
	hash      [32]byte
	expiresAt time.Time
}

func (s *store) register(ctx context.Context, email string, passwordHash []byte, active session, previousHash []byte) (user, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return user{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "INSERT INTO users (email, password_hash, role) VALUES (?, ?, ?)", email, passwordHash, roleAuthor)
	if mysqlErrorNumber(err) == 1062 {
		return user{}, errEmailTaken
	}
	if err != nil {
		return user{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return user{}, err
	}
	if err := insertSession(ctx, tx, id, active, previousHash); err != nil {
		return user{}, err
	}
	return user{ID: id, Email: email, Role: roleAuthor}, tx.Commit()
}

func (s *store) userCredentials(ctx context.Context, email string) (user, []byte, error) {
	var account user
	var passwordHash []byte
	err := s.db.QueryRowContext(ctx, "SELECT id, email, role, password_hash FROM users WHERE email = ?", email).
		Scan(&account.ID, &account.Email, &account.Role, &passwordHash)
	return account, passwordHash, err
}

func (s *store) startSession(ctx context.Context, userID int64, active session, previousHash []byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := insertSession(ctx, tx, userID, active, previousHash); err != nil {
		return err
	}
	return tx.Commit()
}

func insertSession(ctx context.Context, tx *sql.Tx, userID int64, active session, previousHash []byte) error {
	if previousHash != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", previousHash); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)", active.hash[:], userID, active.expiresAt)
	return err
}

func (s *store) sessionUser(ctx context.Context, tokenHash []byte) (user, error) {
	var account user
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.email, u.role
		FROM sessions AS s JOIN users AS u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > UTC_TIMESTAMP(6)`, tokenHash).
		Scan(&account.ID, &account.Email, &account.Role)
	return account, err
}

func (s *store) endSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

func (s *store) removeExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= UTC_TIMESTAMP(6)")
	return err
}

const postColumns = "id, title, summary, body, category, status, author_id, created_at, updated_at"
const postSummaryColumns = "id, title, summary, '' AS body, category, status, author_id, created_at, updated_at"

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(row rowScanner) (post, error) {
	var p post
	err := row.Scan(&p.ID, &p.Title, &p.Summary, &p.Body, &p.Category, &p.Status, &p.AuthorID, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (s *store) publicPosts(ctx context.Context, query, category string) ([]post, error) {
	where := " WHERE status = ?"
	args := []any{statusPublished}
	if query != "" {
		where += " AND (LOCATE(?, title) > 0 OR LOCATE(?, summary) > 0 OR LOCATE(?, body) > 0)"
		args = append(args, query, query, query)
	}
	if category != "" {
		where += " AND category = ?"
		args = append(args, category)
	}
	return s.listPosts(ctx, where, args...)
}

func (s *store) studioPosts(ctx context.Context, account user) ([]post, error) {
	if account.Role == roleAdmin {
		return s.listPosts(ctx, "")
	}
	return s.listPosts(ctx, " WHERE author_id = ?", account.ID)
}

func (s *store) listPosts(ctx context.Context, where string, args ...any) ([]post, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+postSummaryColumns+" FROM posts"+where+" ORDER BY created_at DESC, id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]post, 0)
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *store) publishedPost(ctx context.Context, id int64) (post, error) {
	return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM posts WHERE id = ? AND status = ?", id, statusPublished))
}

func (s *store) studioPost(ctx context.Context, id int64, account user) (post, error) {
	if account.Role == roleAdmin {
		return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM posts WHERE id = ?", id))
	}
	return scanPost(s.db.QueryRowContext(ctx, "SELECT "+postColumns+" FROM posts WHERE id = ? AND author_id = ?", id, account.ID))
}

func (s *store) createPost(ctx context.Context, authorID int64, input postInput) (post, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO posts (title, summary, body, category, status, author_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, input.Title, input.Summary, input.Body, input.Category, input.Status, authorID, now, now)
	if err != nil {
		return post{}, err
	}
	id, err := res.LastInsertId()
	return post{
		ID: id, Title: input.Title, Summary: input.Summary, Body: input.Body, Category: input.Category,
		Status: input.Status, AuthorID: authorID, CreatedAt: now, UpdatedAt: now,
	}, err
}

func lockEditablePost(ctx context.Context, tx *sql.Tx, id int64, account user) (post, error) {
	p, err := scanPost(tx.QueryRowContext(ctx, "SELECT "+postColumns+" FROM posts WHERE id = ? FOR UPDATE", id))
	if err != nil {
		return post{}, err
	}
	if account.Role != roleAdmin {
		if p.AuthorID != account.ID {
			return post{}, sql.ErrNoRows
		}
		if p.Status == statusPublished {
			return post{}, errPostRestricted
		}
	}
	return p, nil
}

func (s *store) updatePost(ctx context.Context, id int64, account user, input postInput) (post, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return post{}, err
	}
	defer tx.Rollback()
	p, err := lockEditablePost(ctx, tx, id, account)
	if err != nil {
		return post{}, err
	}
	p.Title, p.Summary, p.Body = input.Title, input.Summary, input.Body
	p.Category, p.Status = input.Category, input.Status
	p.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	if _, err := tx.ExecContext(ctx, `
		UPDATE posts SET title = ?, summary = ?, body = ?, category = ?, status = ?, updated_at = ?
		WHERE id = ?`, p.Title, p.Summary, p.Body, p.Category, p.Status, p.UpdatedAt, p.ID); err != nil {
		return post{}, err
	}
	return p, tx.Commit()
}

func (s *store) deletePost(ctx context.Context, id int64, account user) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := lockEditablePost(ctx, tx, id, account); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM posts WHERE id = ?", id); err != nil {
		return err
	}
	return tx.Commit()
}
