package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/roadmap/internal/repo"
)

func newTestAIService(server *httptest.Server) *AIService {
	return &AIService{apiKey: "test-key", client: server.Client()}
}

func anthropicOKHandler(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, body)
	}
}

func anthropicSSEHandler(chunks []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, chunk := range chunks {
			event := map[string]any{
				"type": "content_block_delta",
				"delta": map[string]string{
					"type": "text_delta",
					"text": chunk,
				},
			}
			b, _ := json.Marshal(event)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

// ---- BuildRoadmapPrompt ----

func TestBuildRoadmapPrompt_ContainsFormData(t *testing.T) {
	svc := &AIService{}
	formData := repo.FormData{AppType: "web", ExperienceLevel: "beginner", Description: "a todo list app"}
	prompt := svc.BuildRoadmapPrompt(formData)

	for _, want := range []string{"web", "beginner", "a todo list app", "Do NOT", "JSON"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

func TestBuildRoadmapPrompt_ContainsHierarchySchema(t *testing.T) {
	svc := &AIService{}
	prompt := svc.BuildRoadmapPrompt(repo.FormData{AppType: "mobile", ExperienceLevel: "advanced", Description: "a fitness tracking app"})
	for _, field := range []string{"phases", "features", "functions", "title", "overview"} {
		if !strings.Contains(prompt, field) {
			t.Errorf("prompt missing JSON field %q", field)
		}
	}
}

// ---- BuildFollowUpPrompt ----

func TestBuildFollowUpPrompt_EmbeddsRoadmapAndHistory(t *testing.T) {
	svc := &AIService{}
	roadmap := &Roadmap{Title: "My Roadmap", Overview: "test overview"}
	history := []ConversationMessage{
		{Role: "user", Content: "What is phase 1?"},
		{Role: "assistant", Content: "Phase 1 is setup."},
	}
	prompt := svc.BuildFollowUpPrompt(roadmap, history, "Tell me more")

	for _, want := range []string{"My Roadmap", "What is phase 1?", "Phase 1 is setup.", "Tell me more", "Do NOT"} {
		if !strings.Contains(strings.ToLower(prompt), strings.ToLower(want)) {
			t.Errorf("follow-up prompt missing %q", want)
		}
	}
}

func TestBuildFollowUpPrompt_EmptyHistory(t *testing.T) {
	svc := &AIService{}
	prompt := svc.BuildFollowUpPrompt(&Roadmap{Title: "R"}, nil, "question")
	if !strings.Contains(prompt, "question") {
		t.Error("prompt missing question")
	}
}

// ---- GenerateRoadmap ----

func TestGenerateRoadmap_Success(t *testing.T) {
	roadmapJSON := `{"title":"Test","overview":"overview","phases":[]}`
	srv := httptest.NewServer(anthropicOKHandler(fmt.Sprintf(
		`{"content":[{"text":%q}]}`, roadmapJSON,
	)))
	defer srv.Close()

	svc := newTestAIService(srv)
	// Override URL to point at test server
	origURL := anthropicAPIURL
	// We can't override the const, so we'll validate via a custom client approach.
	// Instead test via the exported method directly with a server that returns valid JSON.
	_ = origURL

	// Use a custom transport that redirects to the test server.
	svc.client = &http.Client{Transport: &redirectTransport{target: srv.URL}}

	roadmap, err := svc.GenerateRoadmap(context.Background(), repo.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "a simple blog",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if roadmap.Title != "Test" {
		t.Errorf("got title %q, want %q", roadmap.Title, "Test")
	}
}

func TestGenerateRoadmap_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	svc := newTestAIService(srv)
	svc.client = &http.Client{Transport: &redirectTransport{target: srv.URL}}

	_, err := svc.GenerateRoadmap(context.Background(), repo.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "desc",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestGenerateRoadmap_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(anthropicOKHandler(`{"content":[{"text":"not json at all"}]}`))
	defer srv.Close()

	svc := newTestAIService(srv)
	svc.client = &http.Client{Transport: &redirectTransport{target: srv.URL}}

	_, err := svc.GenerateRoadmap(context.Background(), repo.FormData{
		AppType: "web", ExperienceLevel: "beginner", Description: "desc",
	})
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

// ---- SendFollowUp ----

func TestSendFollowUp_Success(t *testing.T) {
	srv := httptest.NewServer(anthropicOKHandler(`{"content":[{"text":"great question!"}]}`))
	defer srv.Close()

	svc := newTestAIService(srv)
	svc.client = &http.Client{Transport: &redirectTransport{target: srv.URL}}

	answer, err := svc.SendFollowUp(context.Background(), &Roadmap{Title: "R"}, nil, "question")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer != "great question!" {
		t.Errorf("got %q, want %q", answer, "great question!")
	}
}

// ---- StreamFollowUp ----

func TestStreamFollowUp_Success(t *testing.T) {
	chunks := []string{"Hello", " world", "!"}
	srv := httptest.NewServer(anthropicSSEHandler(chunks))
	defer srv.Close()

	svc := newTestAIService(srv)
	svc.client = &http.Client{Transport: &redirectTransport{target: srv.URL}}

	var received []string
	full, err := svc.StreamFollowUp(context.Background(), &Roadmap{Title: "R"}, nil, "hi", func(chunk string) {
		received = append(received, chunk)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if full != "Hello world!" {
		t.Errorf("got full text %q, want %q", full, "Hello world!")
	}
	if len(received) != 3 {
		t.Errorf("got %d chunks, want 3", len(received))
	}
}

// redirectTransport rewrites every request to go to a fixed target server,
// enabling test servers to intercept calls to the Anthropic API URL.
type redirectTransport struct {
	target string
	base   http.RoundTripper
}

func (t *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req2 := req.Clone(req.Context())
	req2.URL.Host = strings.TrimPrefix(t.target, "http://")
	req2.URL.Scheme = "http"
	if t.base != nil {
		return t.base.RoundTrip(req2)
	}
	return http.DefaultTransport.RoundTrip(req2)
}
