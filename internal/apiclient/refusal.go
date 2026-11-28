package apiclient

import "fmt"

// Refusal is a domain refusal as flmnt's GraphQL door answers it (FLMNT-ADR-003 §1): HTTP 200, data null, and
// one errors[] entry whose extensions carry the code, a detail, a remedy, the refusal's own status, the bounded
// context that refused and the refusal's details. It is kept whole so a verb can render every field; the door
// raises no code of its own, so the code is exactly the command's or the query's.
type Refusal struct {
	Message string
	Code    string
	Detail  string
	Remedy  string
	Status  int
	Context string
	Details map[string]any
}

// Error keeps the text every existing caller matches on: "graphql error: <message>".
func (r *Refusal) Error() string {
	return fmt.Sprintf("graphql error: %s", r.Message)
}

// refusalExtensions is the extensions object of a refusal. A GraphQL error with no extensions code (a router
// fault, a validation error, an older server) is not a refusal and stays a plain error.
type refusalExtensions struct {
	Code    string         `json:"code"`
	Detail  string         `json:"detail"`
	Remedy  string         `json:"remedy"`
	Status  int            `json:"status"`
	Context string         `json:"context"`
	Details map[string]any `json:"details"`
}

func refusalFrom(e gqlError) *Refusal {
	x := e.Extensions.refusalExtensions
	if x.Code == "" {
		return nil
	}
	return &Refusal{
		Message: firstNonEmpty(e.Message, x.Code),
		Code:    x.Code,
		Detail:  x.Detail,
		Remedy:  x.Remedy,
		Status:  x.Status,
		Context: x.Context,
		Details: x.Details,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
