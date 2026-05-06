package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/roadmap/internal/repo"
)

const anthropicAPIURL = "https://api.anthropic.com/v1/messages"
const anthropicVersion = "2023-06-01"
const anthropicModel = "claude-opus-4-7"

// ---- Roadmap hierarchy types ----

type RoadmapFunction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type RoadmapFeature struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Functions   []RoadmapFunction `json:"functions"`
}

type RoadmapPhase struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Features    []RoadmapFeature `json:"features"`
}

type Roadmap struct {
	Title    string         `json:"title"`
	Overview string         `json:"overview"`
	Phases   []RoadmapPhase `json:"phases"`
}

// ConversationMessage represents a single turn in a follow-up conversation.
type ConversationMessage struct {
	Role    string `json:"role"`    // "user" or "assistant"
	Content string `json:"content"`
}

// ---- Anthropic API types ----

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
	Messages  []anthropicMessage `json:"messages"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// ---- Service ----

type AIService struct {
	apiKey string
	client *http.Client
}

func NewAIService(apiKey string) *AIService {
	return &AIService{
		apiKey: apiKey,
		client: &http.Client{},
	}
}

// BuildRoadmapPrompt constructs a detailed prompt that instructs the AI to
// return a phases → features → functions hierarchy with no code whatsoever.
func (a *AIService) BuildRoadmapPrompt(formData repo.FormData) string {
	return fmt.Sprintf(`You are an expert software architect creating a precise, actionable project roadmap.

PROJECT DETAILS:
- Application type: %s
- Developer experience level: %s
- Project description: %s

YOUR TASK:
Break the project into a clear hierarchy: phases → features → functions.
A "function" here means a discrete implementation task, not a line of code.

STRICT RULES — violating any of these makes the output useless:
1. Do NOT write any code, pseudocode, or code snippets under any circumstance.
2. Do NOT use markdown code blocks (no triple backticks).
3. Return ONLY a valid JSON object — no preamble, no explanation, nothing else.
4. Every phase must build logically on the one before it.
5. Tailor complexity and depth to the "%s" experience level.
6. Each function description must be a concrete action, not vague filler.

REQUIRED JSON STRUCTURE (match exactly):
{
  "title": "Short descriptive project title",
  "overview": "2–3 sentences summarising the project and overall technical approach",
  "phases": [
    {
      "name": "Phase name",
      "description": "What this phase achieves and why it appears at this point",
      "features": [
        {
          "name": "Feature name",
          "description": "Purpose and scope of this feature",
          "functions": [
            {
              "name": "Task name",
              "description": "Specific, concrete step the developer must complete"
            }
          ]
        }
      ]
    }
  ]
}

Think through the full lifecycle: architecture decisions, data modelling, core logic, third-party integrations, error handling, testing strategy, deployment, and polish. Include all of them where relevant.`,
		formData.AppType,
		formData.ExperienceLevel,
		formData.Description,
		formData.ExperienceLevel,
	)
}

// GenerateRoadmap calls BuildRoadmapPrompt, sends it to Anthropic, and parses
// the response into a typed Roadmap hierarchy.
func (a *AIService) GenerateRoadmap(ctx context.Context, formData repo.FormData) (*Roadmap, error) {
	prompt := a.BuildRoadmapPrompt(formData)

	text, err := a.makeRequest(ctx, anthropicRequest{
		Model:     anthropicModel,
		MaxTokens: 4096,
		Messages:  []anthropicMessage{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return nil, err
	}

	var roadmap Roadmap
	if err := json.Unmarshal([]byte(text), &roadmap); err != nil {
		return nil, fmt.Errorf("AI returned invalid JSON: %w", err)
	}

	return &roadmap, nil
}

// BuildFollowUpPrompt constructs a prompt that keeps the AI anchored to the
// original roadmap and full conversation history, without generating any code.
func (a *AIService) BuildFollowUpPrompt(roadmap *Roadmap, history []ConversationMessage, question string) string {
	roadmapJSON, _ := json.MarshalIndent(roadmap, "", "  ")

	var sb strings.Builder

	sb.WriteString("You are a software architecture advisor helping a developer work through their project roadmap.\n\n")

	sb.WriteString("ORIGINAL ROADMAP (your source of truth for this conversation):\n")
	sb.WriteString(string(roadmapJSON))
	sb.WriteString("\n\n")

	sb.WriteString("RULES FOR YOUR RESPONSE:\n")
	sb.WriteString("- Do NOT write any code, pseudocode, or code snippets.\n")
	sb.WriteString("- Stay anchored to the roadmap above. Do not invent phases or features that are not there.\n")
	sb.WriteString("- Be specific and actionable. Vague answers waste the developer's time.\n")
	sb.WriteString("- If the question falls outside the roadmap, acknowledge it and gently redirect.\n")
	sb.WriteString("- Respond in clear, plain English — no JSON, no bullet forests, just useful prose.\n\n")

	if len(history) > 0 {
		sb.WriteString("CONVERSATION SO FAR:\n")
		for _, msg := range history {
			role := "Developer"
			if msg.Role == "assistant" {
				role = "You (Advisor)"
			}
			sb.WriteString(fmt.Sprintf("%s: %s\n\n", role, msg.Content))
		}
	}

	sb.WriteString("Developer's question: ")
	sb.WriteString(question)

	return sb.String()
}

// SendFollowUp calls BuildFollowUpPrompt and sends it to Anthropic, returning
// the AI's plain-text response. This powers the conversational drill-down feature.
func (a *AIService) SendFollowUp(ctx context.Context, roadmap *Roadmap, history []ConversationMessage, question string) (string, error) {
	prompt := a.BuildFollowUpPrompt(roadmap, history, question)

	text, err := a.makeRequest(ctx, anthropicRequest{
		Model:     anthropicModel,
		MaxTokens: 2048,
		Messages:  []anthropicMessage{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return "", err
	}

	return text, nil
}

// makeRequest sends a request to the Anthropic Messages API and returns the
// raw text of the first content block.
func (a *AIService) makeRequest(ctx context.Context, body anthropicRequest) (string, error) {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicAPIURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", a.apiKey)
	req.Header.Set("anthropic-version", anthropicVersion)

	resp, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request to Anthropic failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Anthropic returned status %d", resp.StatusCode)
	}

	var aiResp anthropicResponse
	if err := json.NewDecoder(resp.Body).Decode(&aiResp); err != nil {
		return "", fmt.Errorf("failed to decode Anthropic response: %w", err)
	}

	if len(aiResp.Content) == 0 {
		return "", fmt.Errorf("Anthropic returned an empty response")
	}

	return aiResp.Content[0].Text, nil
}
