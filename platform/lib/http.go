// The few HTTP helpers every service needs. No framework on purpose (see ADR 0001).
package lib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// HTTPError is an error whose message is safe to show to the client.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

// Fail builds an HTTPError.
func Fail(status int, message string) error { return &HTTPError{status, message} }

// JSON writes a JSON response.
func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

// ReadJSON reads a body that must be a JSON object.
func ReadJSON(r *http.Request) (map[string]any, error) {
	const limit = 16_384
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, Fail(400, "Could not read the request body")
	}
	if len(data) > limit {
		return nil, Fail(413, "Request body too large")
	}
	if len(data) == 0 {
		return map[string]any{}, nil
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, Fail(400, "Body must be valid JSON")
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return nil, Fail(400, "Body must be a JSON object")
	}
	return object, nil
}

// Handler is an HTTP handler that may fail.
type Handler func(w http.ResponseWriter, r *http.Request) error

// Serve runs the handler until the process is told to stop.
func Serve(port int, name string, handler Handler) {
	server := &http.Server{
		Addr:              ":" + itoa(port),
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := handler(w, r)
			if err == nil {
				return
			}
			var known *HTTPError
			if errors.As(err, &known) {
				JSON(w, known.Status, map[string]string{"error": known.Message})
				return
			}
			log.Printf("[%s] %v", name, err)
			JSON(w, 500, map[string]string{"error": "Internal error"})
		}),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("[%s] listening on :%d", name, port)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[%s] %v", name, err)
	}
}

// Client does not follow redirects, so a 302 can be inspected.
var Client = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport:     &http.Transport{MaxIdleConns: 200, MaxIdleConnsPerHost: 200, IdleConnTimeout: 30 * time.Second},
}

// Send makes a request. A string body is sent as it is, anything else as JSON.
func Send(ctx context.Context, method, url string, headers map[string]string, body any) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != nil {
		if raw, ok := body.(string); ok {
			reader = bytes.NewBufferString(raw)
		} else {
			data, err := json.Marshal(body)
			if err != nil {
				return nil, nil, err
			}
			reader = bytes.NewReader(data)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := Client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return res, data, err
}

// ActiveSystem asks the control service which system it is running, so that a test suite
// can skip itself when another system's stack is up. It returns "" when nothing answers.
func ActiveSystem(ctx context.Context, control string) string {
	_, data, err := Send(ctx, "GET", control+"/lab/system", nil, nil)
	if err != nil {
		return ""
	}
	var answer struct {
		Manifest struct {
			ID string `json:"id"`
		} `json:"manifest"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return ""
	}
	return answer.Manifest.ID
}
