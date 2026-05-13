package domain

type FormData struct {
	AppType         string `json:"app_type"`
	ExperienceLevel string `json:"experience_level"`
	Description     string `json:"description"`
}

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

type ConversationMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type RoadmapTier string

const (
	TierGuest RoadmapTier = "guest"
	TierFree  RoadmapTier = "free"
	TierPro   RoadmapTier = "pro"
)
