// Package server exposes the store over HTTP:
//
//	GET    /kv/{key}  -> 200 with the value, or 404
//	PUT    /kv/{key}  -> 204 once the write is durable (body is the value)
//	DELETE /kv/{key}  -> 204 once the delete is durable
//	GET    /healthz   -> 200 when the process is up
package server

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/AdvaithMahendrakar12/mini-rds/internal/store"
)

const maxValueBytes = 1 << 20 // 1 MiB

// New returns the HTTP handler for s.
func New(s *store.Store, logger *slog.Logger) http.Handler {
	h := &handler{store: s, log: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /kv/{key}", h.get)
	mux.HandleFunc("PUT /kv/{key}", h.put)
	mux.HandleFunc("DELETE /kv/{key}", h.delete)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok\n")
	})
	return mux
}

type handler struct {
	store *store.Store
	log   *slog.Logger
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	v, ok := h.store.Get(r.PathValue("key"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	io.WriteString(w, v)
}

func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxValueBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "value too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "could not read body", http.StatusBadRequest)
		return
	}
	key := r.PathValue("key")
	if err := h.store.Put(key, string(body)); err != nil {
		h.fail(w, "put", key, err)
		return
	}
	w.WriteHeader(http.StatusNoContent) // only now is the client told "OK"
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if err := h.store.Delete(key); err != nil {
		h.fail(w, "delete", key, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) fail(w http.ResponseWriter, op, key string, err error) {
	h.log.Error("write failed", "op", op, "key", key, "err", err)
	http.Error(w, "write failed", http.StatusInternalServerError)
}
