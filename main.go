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
const baseURL = "http://localhost:8080/"

type reqBody struct {
	URL string `json:"url"`
}

type server struct {
	db *sql.DB
}

func (s *server) handleShorten(w http.ResponseWriter, r *http.Request) {
	var Body reqBody
	err := json.UnmarshalRead(r.Body, &Body)
	if err != nil {
		http.Error(w, "body should look like this { 'url': 'https://example.com' }", http.StatusBadRequest)
		return
	}

	url := Body.URL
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

	newURL := baseURL + string(b62.FormatInt(id))
	w.Write([]byte(newURL))
}

func (s *server) handleRedirect(w http.ResponseWriter, r *http.Request) {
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

func (s *server) handleHomePage(w http.ResponseWriter, r *http.Request) {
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
				return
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
	if err := initDB(db); err != nil { 
		os.Exit(1)
	}

	srv := &server{db: db}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.cleanUp(ctx, 3*time.Hour, 2*24*time.Hour)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /shorten", srv.handleShorten)
	mux.HandleFunc("GET /{string}", srv.handleRedirect)
	mux.HandleFunc("GET /", srv.handleHomePage)

	slog.Info("server listening on " + listenAddress + "...")
	err = http.ListenAndServe(listenAddress, mux)
	if err != nil {
		slog.Error("error listening on socket " + listenAddress + " " + err.Error())
	}
}

func initDB(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS urls ( 
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			url TEXT NOT NULL,
			created_at INTEGER DEFAULT (unixepoch())
		)
	`)
	if err != nil {
		slog.Error("couldn't initialise db ")
		return err
	}

	_, err = db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_urls_created_at ON urls(created_at)
	`)
	if err != nil { 
		slog.Error("failed to create index")
		return err
	}

	return nil
}
