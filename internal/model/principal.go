package model

import "time"

type Principal struct {
	Kind       string
	ID         string
	OwnerID    string
	SessionID  string
	Role       string
	Tier       string
	Scopes     map[string]bool
	AccountIDs map[string]bool
	Now        func() time.Time
}

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

func (p Principal) Clock() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now().UTC()
}

func (p Principal) CanAccount(accountID string) bool {
	if p.Kind == "user" {
		return true
	}
	return p.AccountIDs != nil && p.AccountIDs[accountID]
}

func (p Principal) Can(scope string) bool {
	if p.Kind == "user" {
		return true
	}
	if p.Scopes == nil {
		return false
	}
	return p.Scopes[scope]
}

func (p Principal) IsAdmin() bool {
	return p.Kind == "user" && p.Role == RoleAdmin
}

func (p Principal) ContentCutoff() (time.Time, bool) {
	if p.Kind == "mcp" && p.Tier != TierComplete {
		return p.Clock().Add(-30 * 24 * time.Hour), true
	}
	return time.Time{}, false
}
