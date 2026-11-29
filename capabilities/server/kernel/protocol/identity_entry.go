package protocol

import "time"

type MeTenant struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type IdentityEntry struct {
	Subject     string                 `json:"subject"`
	Workspaces  []MeTenant             `json:"workspaces"`
	Invitations []PendingWorkspace     `json:"invitations"`
	Recoverable []RecoverableWorkspace `json:"recoverable,omitempty"`
	CanCreate   bool                   `json:"canCreate"`
}

type PendingWorkspace struct {
	MeTenant
	Expires time.Time `json:"expires"`
}

type RecoverableWorkspace struct {
	MeTenant
	DeletedAt  time.Time `json:"deletedAt"`
	GraceUntil time.Time `json:"graceUntil"`
}

type WorkspaceDeleteRequest struct {
	Reason string `json:"reason,omitempty"`
}

type WorkspaceLifecycleAnswer struct {
	Tenant     string     `json:"tenant"`
	Lifecycle  string     `json:"lifecycle"`
	DeletedAt  *time.Time `json:"deletedAt,omitempty"`
	GraceUntil *time.Time `json:"graceUntil,omitempty"`
}

type WorkspaceCreate struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

type InviteLinkGrant struct {
	App  string `json:"app"`
	Role string `json:"role"`
}

type InviteLinkView struct {
	ID            string            `json:"id"`
	Label         string            `json:"label,omitempty"`
	Token         string            `json:"token,omitempty"`
	Grants        []InviteLinkGrant `json:"grants,omitempty"`
	CreatedBy     string            `json:"createdBy"`
	Created       time.Time         `json:"created"`
	Expires       time.Time         `json:"expires"`
	State         string            `json:"state"`
	Expired       bool              `json:"expired"`
	AcceptedCount int               `json:"acceptedCount"`
}

type InviteLinkPreview struct {
	Workspace MeTenant          `json:"workspace"`
	Label     string            `json:"label,omitempty"`
	Grants    []InviteLinkGrant `json:"grants,omitempty"`
	Expires   time.Time         `json:"expires"`
}
