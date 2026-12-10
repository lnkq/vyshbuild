package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

type RemoteError struct {
	Status  int
	Problem Problem
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("upstream returned HTTP %d (%s)", e.Status, e.Problem.Code)
}

func Call(ctx context.Context, client *http.Client, method, endpoint, contentType string, body io.Reader, result any) error {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		failure := &RemoteError{Status: response.StatusCode}
		if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&failure.Problem); err != nil {
			failure.Problem = Problem{}
		}
		return failure
	}

	return json.NewDecoder(response.Body).Decode(result)
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write HTTP response: %v", err)
	}
}

func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, Problem{Code: code, Message: message})
}

func Env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func Serve(addr string, handler http.Handler) {
	server := http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	log.Printf("listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}
