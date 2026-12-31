package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

const (
	// MaxJSONBody retains the existing JSON request limit.
	MaxJSONBody = 1 << 20
	// MaxUploadBytes retains the ordinary file upload limit.
	MaxUploadBytes = 64 << 20
	// MaxTrackBytes retains the audio upload limit.
	MaxTrackBytes = 512 << 20
)

// WriteJSON answers with v as JSON, indented by one space. A value that has no
// JSON form becomes an error answer instead of a good status without a body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	var body bytes.Buffer

	enc := json.NewEncoder(&body)
	enc.SetIndent("", " ")

	if err := enc.Encode(v); err != nil {
		WriteError(w, http.StatusInternalServerError, "encode the answer: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	_, _ = w.Write(body.Bytes())
}

// ReadBody reads an upload of at most limit bytes. A larger one is refused
// with 413; cutting it short would write a truncated file to the watch.
func ReadBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			WriteError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("body larger than %d bytes", limit))
			return nil, false
		}

		WriteError(w, http.StatusBadRequest, err.Error())

		return nil, false
	}

	return data, true
}

// WriteError answers with {"error": msg}.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]any{"error": msg})
}

// WriteErr answers with err and its status. A watch that was lost during the work
// gets the same answer as one that could not be opened.
func WriteErr(w http.ResponseWriter, err error) {
	if _, unopened := errors.AsType[*watchsession.OpenError](err); unopened || errors.Is(err, device.ErrDisconnected) {
		writeNoWatch(w, err)
		return
	}

	WriteError(w, ErrorStatus(err, http.StatusInternalServerError), err.Error())
}

// ErrorStatus is the status that reports err: the end of the work first, then the
// kind of a refusal, else fallback.
func ErrorStatus(err error, fallback int) int {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case errors.Is(err, context.Canceled):
		return http.StatusRequestTimeout
	case errors.Is(err, device.ErrDisconnected), errors.Is(err, lifecycle.ErrStopped):
		return http.StatusServiceUnavailable
	}

	switch refusal.KindOf(err) {
	case refusal.Invalid:
		return http.StatusBadRequest
	case refusal.Missing:
		return http.StatusNotFound
	case refusal.Conflict:
		return http.StatusConflict
	case refusal.Unsupported:
		return http.StatusUnprocessableEntity
	case refusal.SignIn:
		return http.StatusUnauthorized
	}

	return fallback
}

// PathID reads the Garmin Connect id that a path names and answers 400 on failure.
func PathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusBadRequest, name+" must be a Garmin Connect id")
		return 0, false
	}

	return id, true
}

// DecodeBody reads a JSON request body into v and answers 400 on failure.
// The body is capped at MaxJSONBody and must hold exactly one JSON value.
func DecodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxJSONBody))
	if err := dec.Decode(v); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return false
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusBadRequest, "trailing data after the JSON body")
		return false
	}

	return true
}
