package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

type Post struct {
	ID        int       `json:"id,omitempty"`
	Title     string    `json:"title,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	Summary   string    `json:"summary,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("write json error: %v", err)
	}

}

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"site":   "道三林随笔",
			"time":   time.Now().Format(time.RFC3339),
		})
	})

	mux.HandleFunc("GET /api/posts", func(w http.ResponseWriter, r *http.Request) {
		posts := []Post{
			{
				ID:        1,
				Title:     "你好,道三林随笔",
				Summary:   "从零搭建个人博客的第一篇文章,用 go 标准库写出第一个 JSON API",
				CreatedAt: time.Now(),
			},
			{
				ID:        2,
				Title:     "Go 原生 net/http 入门笔",
				Summary:   "理解 ServeMux、ResponseWriter、Request 以及 JSON 序列化。",
				CreatedAt: time.Now(),
			},
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"total": len(posts),
			"items": posts,
		})
	})
	addr := ":8080"
	log.Printf("server listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
