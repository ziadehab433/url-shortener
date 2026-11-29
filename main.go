package main

import (
	"context"
	"database/sql"
	json "encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	b62 "github.com/jxskiss/base62"

	_ "modernc.org/sqlite"
)

const listenAddress = "localhost:8080"
const baseUrl = "http://localhost:8080/"

type reqBody struct {
	Url string `json:"url"`
}

type server struct {
	db *sql.DB
}

func (s *server) HandleShorten(w http.ResponseWriter, r *http.Request) {
	var reqBody reqBody
	err := json.UnmarshalRead(r.Body, &reqBody)
	if err != nil {
		http.Error(w, "body should look like this { 'url': 'https://example.com' }", http.StatusBadRequest)
		return
	}

	url := reqBody.Url
	res, err := s.db.Exec(`
		INSERT INTO urls (url) values (?)
	`, url)
	if err != nil {
		slog.Warn("insert failed", "url", url, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// TODO: put appropriate msg
	id, err := res.LastInsertId()
	if err != nil {
		slog.Warn("couldn't fetch last inserted's id " + err.Error())
		return
	}

	newUrl := baseUrl + string(b62.FormatInt(id))
	w.Write([]byte(newUrl))
}

func (s *server) HandleRedirect(w http.ResponseWriter, r *http.Request) {
	base62 := r.PathValue("string")
	id, err := b62.ParseInt([]byte(base62))
	if err != nil {
		http.Error(w, "invalid short id", http.StatusBadRequest)
		return
	}

	var url string
	err = s.db.QueryRow("SELECT url FROM urls WHERE id = ?", id).Scan(&url)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "short url not found or expired", http.StatusNotFound)
		return
	case err != nil:
		slog.Error("lookup failed", "id", id, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, url, http.StatusFound)
}

func (s *server) HandleHomePage(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(`
	Welcome to Url-shortener to shorten a url send a POST request to /shorten
	with the url in the payload like this example { 'url': 'https://example.com' }
	`))
}

func (s *server) cleanUp(ctx context.Context, interval time.Duration, maxAge time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			res, err := s.db.ExecContext(ctx, `
				DELETE FROM urls WHERE created_at < ?
			`, time.Now().Add(-maxAge).Unix())
			if err != nil {
				slog.Error("couldn't delete old urls from db " + err.Error())
				os.Exit(1)
			}
			n, _ := res.RowsAffected()
			slog.Info("clean up", "count", n)
		}
	}
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	db, err := sql.Open("sqlite", "bridge.db")
	if err != nil {
		slog.Error("couldn't open db " + err.Error())
		os.Exit(1)
	}
	defer db.Close()
	initDB(db)

	server := &server{db: db}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go server.cleanUp(ctx, 3*time.Hour, 2*24*time.Hour)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /shorten", server.HandleShorten)
	mux.HandleFunc("GET /{string}", server.HandleRedirect)
	mux.HandleFunc("GET /", server.HandleHomePage)

	slog.Info("server listening on " + listenAddress + "...")
	err = http.ListenAndServe(listenAddress, mux)
	if err != nil {
		slog.Error("error listening on socket " + listenAddress + " " + err.Error())
	}
}

func initDB(db *sql.DB) {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS urls ( 
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			url TEXT NOT NULL,
			created_at INTEGER DEFAULT (unixepoch())
		)
	`)
	if err != nil {
		slog.Error("couldn't initialise db ")
		os.Exit(1)
	}

	_, err = db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_urls_created_at ON urls(created_at)
	`)
	if err != nil { 
		slog.Error("failed to create index")
		os.Exit(1)
	}
}
