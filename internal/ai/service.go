package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/roadmap/internal/domain"
	"github.com/roadmap/internal/logctx"
)

const anthropicAPIURL = "https://api.anthropic.com/v1/messages"
const anthropicVersion = "2023-06-01"
const anthropicModel = "claude-opus-4-7"

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
	Stream    bool               `json:"stream,omitempty"`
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

type streamEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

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

func (a *AIService) BuildRoadmapPrompt(formData domain.FormData) string {
	return a.buildPromptForTier(formData, domain.TierFree)
}

func (a *AIService) BuildGuestRoadmapPrompt(formData domain.FormData) string {
	return a.buildPromptForTier(formData, domain.TierGuest)
}

func (a *AIService) BuildProRoadmapPrompt(formData domain.FormData) string {
	return a.buildPromptForTier(formData, domain.TierPro)
}

func (a *AIService) buildPromptForTier(formData domain.FormData, tier domain.RoadmapTier) string {
	var phaseRule, structureNote, extraFields string

	switch tier {
	case domain.TierGuest:
		phaseRule = "Return EXACTLY 2 phases — this is a preview. Keep features and functions concise."
		structureNote = "This is a preview roadmap. Full depth is available after creating a free account."
		extraFields = ""
	case domain.TierFree:
		phaseRule = "Return 3 to 5 phases covering the full project lifecycle."
		structureNote = ""
		extraFields = ""
	case domain.TierPro:
		phaseRule = "Return as many phases as the project genuinely requires — do not artificially limit."
		structureNote = ""
		extraFields = `
              "estimated_hours": "Realistic developer-hours to complete this task (e.g. \"4–8 hours\")",
              "priority": "high | medium | low"`
	}

	functionFields := `{
              "name": "Task name",
              "description": "Specific, concrete step the developer must complete"` + extraFields + `
            }`

	return fmt.Sprintf(`You are an expert software architect creating a precise, actionable project roadmap.

PROJECT DETAILS:
- Application type: %s
- Developer experience level: %s
- Project description: %s

YOUR TASK:
Break the project into a clear hierarchy: phases → features → functions.
A "function" here means a discrete implementation task, not a line of code.
%s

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
  "overview": "2–3 sentences summarising the project and overall technical approach%s",
  "phases": [
    {
      "name": "Phase name",
      "description": "What this phase achieves and why it appears at this point",
      "features": [
        {
          "name": "Feature name",
          "description": "Purpose and scope of this feature",
          "functions": [
            %s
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
		phaseRule,
		formData.ExperienceLevel,
		structureNote,
		functionFields,
	)
}

func (a *AIService) GenerateRoadmap(ctx context.Context, formData domain.FormData) (*domain.Roadmap, error) {
	return a.generateWithPrompt(ctx, a.BuildRoadmapPrompt(formData), 4096)
}

func (a *AIService) GenerateGuestRoadmap(ctx context.Context, formData domain.FormData) (*domain.Roadmap, error) {
	return a.generateWithPrompt(ctx, a.BuildGuestRoadmapPrompt(formData), 2048)
}

func (a *AIService) GenerateProRoadmap(ctx context.Context, formData domain.FormData) (*domain.Roadmap, error) {
	return a.generateWithPrompt(ctx, a.BuildProRoadmapPrompt(formData), 8192)
}

func (a *AIService) generateWithPrompt(ctx context.Context, prompt string, maxTokens int) (*domain.Roadmap, error) {
	text, err := a.makeRequest(ctx, anthropicRequest{
		Model:     anthropicModel,
		MaxTokens: maxTokens,
		Messages:  []anthropicMessage{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return nil, err
	}

	var roadmap domain.Roadmap
	if err := json.Unmarshal([]byte(text), &roadmap); err != nil {
		return nil, fmt.Errorf("AI returned invalid JSON: %w", err)
	}

	return &roadmap, nil
}

func (a *AIService) BuildFollowUpPrompt(roadmap *domain.Roadmap, history []domain.ConversationMessage, question string) string {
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
			fmt.Fprintf(&sb, "%s: %s\n\n", role, msg.Content)
		}
	}

	sb.WriteString("Developer's question: ")
	sb.WriteString(question)

	return sb.String()
}

func (a *AIService) SendFollowUp(ctx context.Context, roadmap *domain.Roadmap, history []domain.ConversationMessage, question string) (string, error) {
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

	aiStart := time.Now()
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
	logctx.Get(ctx).SetAIDuration(time.Since(aiStart))

	if len(aiResp.Content) == 0 {
		return "", fmt.Errorf("Anthropic returned an empty response")
	}

	return aiResp.Content[0].Text, nil
}

func (a *AIService) StreamFollowUp(ctx context.Context, roadmap *domain.Roadmap, history []domain.ConversationMessage, question string, onChunk func(string)) (string, error) {
	prompt := a.BuildFollowUpPrompt(roadmap, history, question)
	return a.makeStreamingRequest(ctx, anthropicRequest{
		Model:     anthropicModel,
		MaxTokens: 2048,
		Stream:    true,
		Messages:  []anthropicMessage{{Role: "user", Content: prompt}},
	}, onChunk)
}

func (a *AIService) makeStreamingRequest(ctx context.Context, body anthropicRequest, onChunk func(string)) (string, error) {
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

	aiStart := time.Now()
	resp, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("streaming request to Anthropic failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Anthropic returned status %d", resp.StatusCode)
	}

	var fullText strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var event streamEvent
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}
		if event.Type == "content_block_delta" && event.Delta.Type == "text_delta" {
			onChunk(event.Delta.Text)
			fullText.WriteString(event.Delta.Text)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("error reading stream: %w", err)
	}
	logctx.Get(ctx).SetAIDuration(time.Since(aiStart))

	return fullText.String(), nil
}
