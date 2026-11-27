package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, NewError(409, "key_exists", "taken"))
	var body map[string]string
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 409 || body["error"] != "key_exists" || body["message"] != "taken" {
		t.Fatalf("%d %v", rec.Code, body)
	}
	rec = httptest.NewRecorder()
	WriteError(rec, errors.New("sql: database is locked at /secret/path"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("internal errors must not leak: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
}

func TestDecode(t *testing.T) {
	var v struct{ A int }
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"A": 3}`))
	if err := Decode(r, &v); err != nil || v.A != 3 {
		t.Fatalf("%v %v", err, v)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"A": `))
	var ae *Error
	if err := Decode(r, &v); !errors.As(err, &ae) || ae.Status != 400 {
		t.Fatalf("broken json: %v", err)
	}
	big := `{"A": 1, "pad": "` + strings.Repeat("x", MaxJSONBody) + `"}`
	r = httptest.NewRequest("POST", "/", strings.NewReader(big))
	if err := Decode(r, &v); err == nil {
		t.Fatal("bodies over MaxJSONBody must be rejected")
	}
}

func TestPathInt(t *testing.T) {
	mux := http.NewServeMux()
	var got int64
	var gotErr error
	mux.HandleFunc("GET /x/{id}", func(w http.ResponseWriter, r *http.Request) { got, gotErr = PathInt(r, "id") })
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x/42", nil))
	if got != 42 || gotErr != nil {
		t.Fatalf("%d %v", got, gotErr)
	}
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x/abc", nil))
	if gotErr != ErrNotFound {
		t.Fatalf("non-numeric id must be 404, got %v", gotErr)
	}
}

func TestNullableInt(t *testing.T) {
	if v, err := NullableInt(json.RawMessage("null")); v != nil || err != nil {
		t.Fatal("null")
	}
	if v, err := NullableInt(json.RawMessage("7")); err != nil || *v != 7 {
		t.Fatal("7")
	}
	if _, err := NullableInt(json.RawMessage(`"7"`)); err == nil {
		t.Fatal("strings are not integers")
	}
}
