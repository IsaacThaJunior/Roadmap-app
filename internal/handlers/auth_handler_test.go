package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/roadmap/internal/database"
)

// ---- mocks ----

type mockUserStorer struct {
	user      *database.User
	createErr error
	getErr    error
}

func (m *mockUserStorer) CreateUser(_, _ string) (*database.User, error) {
	return m.user, m.createErr
}
func (m *mockUserStorer) GetUserByEmail(_ string) (*database.User, error) {
	return m.user, m.getErr
}

type mockTokenIssuer struct {
	token string
	err   error
}

func (m *mockTokenIssuer) GenerateJWT(_ uuid.UUID) (string, error) {
	return m.token, m.err
}

// ---- helper ----

func newRequest(method, path string, body any) *http.Request {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func record(handler http.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

// ---- Register ----

func TestRegister_MissingCredentials(t *testing.T) {
	h := NewAuthHandler(&mockUserStorer{}, &mockTokenIssuer{token: "tok"})
	w := record(h.Register, newRequest(http.MethodPost, "/auth/register", map[string]string{
		"email": "a@b.com",
		// password missing
	}))
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestRegister_StoreError(t *testing.T) {
	h := NewAuthHandler(
		&mockUserStorer{createErr: errors.New("duplicate email")},
		&mockTokenIssuer{token: "tok"},
	)
	w := record(h.Register, newRequest(http.MethodPost, "/auth/register", map[string]string{
		"email": "a@b.com", "password": "secret",
	}))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("got %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestRegister_Success(t *testing.T) {
	uid := uuid.New()
	h := NewAuthHandler(
		&mockUserStorer{user: &database.User{ID: uid, Email: "a@b.com", Plan: "free"}},
		&mockTokenIssuer{token: "jwt-token"},
	)
	w := record(h.Register, newRequest(http.MethodPost, "/auth/register", map[string]string{
		"email": "a@b.com", "password": "secret",
	}))
	if w.Code != http.StatusCreated {
		t.Fatalf("got %d, want %d", w.Code, http.StatusCreated)
	}
	var resp JsonResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Token != "jwt-token" {
		t.Errorf("got token %q, want %q", resp.Token, "jwt-token")
	}
	if resp.Email != "a@b.com" {
		t.Errorf("got email %q, want %q", resp.Email, "a@b.com")
	}
}

// ---- Login ----

func TestLogin_MissingCredentials(t *testing.T) {
	h := NewAuthHandler(&mockUserStorer{}, &mockTokenIssuer{})
	w := record(h.Login, newRequest(http.MethodPost, "/auth/login", map[string]string{
		"email": "a@b.com",
	}))
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestLogin_UserNotFound(t *testing.T) {
	h := NewAuthHandler(
		&mockUserStorer{getErr: errors.New("not found")},
		&mockTokenIssuer{},
	)
	w := record(h.Login, newRequest(http.MethodPost, "/auth/login", map[string]string{
		"email": "a@b.com", "password": "wrong",
	}))
	if w.Code != http.StatusNotFound {
		t.Errorf("got %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	// bcrypt hash of "correct" — we store a real hash so CheckPassword works
	h := NewAuthHandler(
		// HashedPassword that does NOT match "wrong"
		&mockUserStorer{user: &database.User{Email: "a@b.com", HashedPassword: "$2a$10$invaliddontmatch"}},
		&mockTokenIssuer{},
	)
	w := record(h.Login, newRequest(http.MethodPost, "/auth/login", map[string]string{
		"email": "a@b.com", "password": "wrong",
	}))
	if w.Code != http.StatusNotFound {
		t.Errorf("got %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestLogin_Success(t *testing.T) {
	// Use a real bcrypt hash of "secret" so CheckPassword passes
	hashedPw := "$2a$10$djA/WEBtodT.k999flebjOcsYQ4METdG2whYHlW.SS9i.6ly0IxLS" // bcrypt("secret")
	uid := uuid.New()
	h := NewAuthHandler(
		&mockUserStorer{user: &database.User{ID: uid, Email: "a@b.com", HashedPassword: hashedPw}},
		&mockTokenIssuer{token: "jwt-token"},
	)
	w := record(h.Login, newRequest(http.MethodPost, "/auth/login", map[string]string{
		"email": "a@b.com", "password": "secret",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want %d — body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	var resp JsonResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Token != "jwt-token" {
		t.Errorf("got token %q, want %q", resp.Token, "jwt-token")
	}
}
