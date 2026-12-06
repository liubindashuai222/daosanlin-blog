package main

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var errAdminAlreadyAuthor = errors.New("the configured admin email already belongs to an author")

const seedEmail = "examples@daosanlin.invalid"

//go:embed examples/hello.md
var helloMarkdown string

//go:embed examples/net-http.md
var httpMarkdown string

var schema = []string{
	`CREATE TABLE IF NOT EXISTS users (
		id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
		email VARCHAR(254) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
		password_hash VARBINARY(60),
		role ENUM('author', 'admin') NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci`,
	`CREATE TABLE IF NOT EXISTS sessions (
		token_hash BINARY(32) NOT NULL PRIMARY KEY,
		user_id BIGINT NOT NULL,
		expires_at DATETIME(6) NOT NULL,
		INDEX (expires_at),
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	) ENGINE=InnoDB`,
	`CREATE TABLE IF NOT EXISTS posts (
		id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
		title VARCHAR(200) NOT NULL,
		summary VARCHAR(500) NOT NULL,
		body MEDIUMTEXT NOT NULL,
		category VARCHAR(80) NOT NULL,
		status ENUM('draft', 'pending', 'published') NOT NULL,
		author_id BIGINT NOT NULL,
		created_at DATETIME(6) NOT NULL,
		updated_at DATETIME(6) NOT NULL,
		INDEX (status, created_at, id),
		INDEX (author_id, created_at, id),
		FOREIGN KEY (author_id) REFERENCES users(id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci`,
	`CREATE TABLE IF NOT EXISTS app_migrations (
		name VARCHAR(80) NOT NULL PRIMARY KEY
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci`,
}

func (s *store) initialize(ctx context.Context, adminEmail, adminPassword string) error {
	for _, statement := range schema {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if adminEmail != "" {
		if err := s.ensureAdmin(ctx, adminEmail, adminPassword); err != nil {
			return err
		}
	}
	if err := s.seedPosts(ctx); err != nil {
		return err
	}
	return s.removeExpiredSessions(ctx)
}

func (s *store) ensureAdmin(ctx context.Context, email, password string) error {
	account, _, err := s.userCredentials(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		_, err = s.db.ExecContext(ctx, "INSERT INTO users (email, password_hash, role) VALUES (?, ?, ?)", email, hash, roleAdmin)
		if mysqlErrorNumber(err) != 1062 {
			return err
		}
		// Another instance can create the same account while this one hashes its password.
		account, _, err = s.userCredentials(ctx, email)
	}
	if err != nil {
		return err
	}
	if account.Role != roleAdmin {
		return errAdminAlreadyAuthor
	}
	return nil
}

func (s *store) seedPosts(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// The marker and both articles commit together, so a restart can retry an incomplete seed.
	_, err = tx.ExecContext(ctx, "INSERT INTO app_migrations (name) VALUES ('example-posts-v1')")
	if mysqlErrorNumber(err) == 1062 {
		return nil
	}
	if err != nil {
		return err
	}

	author, err := tx.ExecContext(ctx, "INSERT INTO users (email, role) VALUES (?, ?)", seedEmail, roleAuthor)
	if err != nil {
		return err
	}
	authorID, err := author.LastInsertId()
	if err != nil {
		return err
	}
	examples := []post{
		{
			ID: 1, Title: "你好，道三林随笔", Category: "工程实践",
			Summary:   "从零搭建个人博客的第一篇文章,用 go 标准库写出第一个 JSON API",
			Body:      helloMarkdown,
			CreatedAt: time.Date(2026, time.May, 2, 0, 0, 0, 0, time.UTC),
		},
		{
			ID: 2, Title: "Go 原生 net/http 入门笔记", Category: "Go",
			Summary:   "理解 ServeMux、ResponseWriter、Request 以及 JSON 序列化。",
			Body:      httpMarkdown,
			CreatedAt: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, p := range examples {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO posts (id, title, summary, body, category, status, author_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.ID, p.Title, p.Summary, p.Body, p.Category, statusPublished, authorID, p.CreatedAt, p.CreatedAt)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
