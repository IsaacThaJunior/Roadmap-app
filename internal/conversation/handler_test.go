package conversation

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/roadmap/internal/auth"
	"github.com/roadmap/internal/database"
	"github.com/roadmap/internal/project"
)

type mockConversationSvc struct {
	answer    string
	askErr    error
	streamErr error
	chunks    []string
	messages  []database.Message
	histErr   error
}

func (m *mockConversationSvc) AskFollowUp(_ context.Context, _ uuid.UUID, _, _ string) (string, error) {
	return m.answer, m.askErr
}

func (m *mockConversationSvc) StreamFollowUp(_ context.Context, _ uuid.UUID, _, _ string, onChunk func(string)) error {
	if m.streamErr != nil {
		return m.streamErr
	}
	for _, c := range m.chunks {
		onChunk(c)
	}
	return nil
}

func (m *mockConversationSvc) GetHistory(_ context.Context, _ uuid.UUID, _ string) ([]database.Message, error) {
	return m.messages, m.histErr
}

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

func newAuthRequest(method, path string, body any, userID uuid.UUID) *http.Request {
	r := newRequest(method, path, body)
	ctx := auth.ContextWithUserID(r.Context(), userID)
	return r.WithContext(ctx)
}

func withChiParam(r *http.Request, key, val string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func newConvHandler(svc conversationSvc) *ConversationHandler {
	return NewConversationHandler(svc)
}

type flushRecorder struct {
	*httptest.ResponseRecorder
}

func (f *flushRecorder) Flush() { f.ResponseRecorder.Flush() }

func recordStream(handler http.HandlerFunc, r *http.Request) *flushRecorder {
	rec := &flushRecorder{httptest.NewRecorder()}
	handler(rec, r)
	return rec
}

func TestAskQuestion_MissingAuth(t *testing.T) {
	h := newConvHandler(&mockConversationSvc{})
	r := withChiParam(newRequest(http.MethodPost, "/roadmaps/rm-1/messages", map[string]string{
		"question": "what is phase 1?",
	}), "roadmapID", "rm-1")
	w := record(h.AskQuestion, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestAskQuestion_MissingQuestion(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/messages", map[string]string{}, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.AskQuestion, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestAskQuestion_LimitExceeded(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{askErr: ErrFollowUpLimitExceeded})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/messages", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.AskQuestion, r)
	if w.Code != http.StatusPaymentRequired {
		t.Errorf("got %d, want %d", w.Code, http.StatusPaymentRequired)
	}
}

func TestAskQuestion_Forbidden(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{askErr: project.ErrRoadmapForbidden})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/messages", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.AskQuestion, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("got %d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestAskQuestion_Success(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{answer: "42"})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/messages", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.AskQuestion, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want %d — body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "42") {
		t.Errorf("response body missing answer: %s", w.Body.String())
	}
}

func TestAskQuestionStream_MissingAuth(t *testing.T) {
	h := newConvHandler(&mockConversationSvc{})
	r := withChiParam(newRequest(http.MethodPost, "/roadmaps/rm-1/stream", map[string]string{
		"question": "q",
	}), "roadmapID", "rm-1")
	w := record(h.AskQuestionStream, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestAskQuestionStream_Forbidden(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{streamErr: project.ErrRoadmapForbidden})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/stream", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	rec := recordStream(h.AskQuestionStream, r)
	body := rec.Body.String()
	if !strings.Contains(body, "event: error") {
		t.Errorf("expected SSE error event, got: %s", body)
	}
	if !strings.Contains(strings.ToLower(body), "forbidden") {
		t.Errorf("expected forbidden in SSE error, got: %s", body)
	}
}

func TestAskQuestionStream_LimitExceeded(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{streamErr: ErrFollowUpLimitExceeded})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/stream", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	rec := recordStream(h.AskQuestionStream, r)
	body := rec.Body.String()
	if !strings.Contains(body, "event: error") {
		t.Errorf("expected SSE error event, got: %s", body)
	}
}

func TestAskQuestionStream_Success_DeliversChunksAndDone(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{chunks: []string{"hello", " world"}})
	r := withChiParam(
		newAuthRequest(http.MethodPost, "/roadmaps/rm-1/stream", map[string]string{"question": "q"}, uid),
		"roadmapID", "rm-1",
	)
	rec := recordStream(h.AskQuestionStream, r)
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Errorf("missing chunks in SSE body: %s", body)
	}
	if !strings.Contains(body, "event: done") {
		t.Errorf("missing done event in SSE body: %s", body)
	}
}

func TestGetConversationHistory_MissingAuth(t *testing.T) {
	h := newConvHandler(&mockConversationSvc{})
	r := withChiParam(newRequest(http.MethodGet, "/roadmaps/rm-1/messages", nil), "roadmapID", "rm-1")
	w := record(h.GetConversationHistory, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestGetConversationHistory_Forbidden(t *testing.T) {
	uid := uuid.New()
	h := newConvHandler(&mockConversationSvc{histErr: project.ErrRoadmapForbidden})
	r := withChiParam(
		newAuthRequest(http.MethodGet, "/roadmaps/rm-1/messages", nil, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.GetConversationHistory, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("got %d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestGetConversationHistory_Success(t *testing.T) {
	uid := uuid.New()
	msgs := []database.Message{
		{Role: "user", Content: "q1"},
		{Role: "assistant", Content: "a1"},
	}
	h := newConvHandler(&mockConversationSvc{messages: msgs})
	r := withChiParam(
		newAuthRequest(http.MethodGet, "/roadmaps/rm-1/messages", nil, uid),
		"roadmapID", "rm-1",
	)
	w := record(h.GetConversationHistory, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want %d — body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "q1") || !strings.Contains(body, "a1") {
		t.Errorf("response missing messages: %s", body)
	}
}
