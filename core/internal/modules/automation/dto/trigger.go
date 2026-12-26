package dto

type TestTriggerRequest struct {
	Pattern string `json:"pattern"`
	Script  string `json:"script"`
	Message string `json:"message"`
}
