package protocol

import "time"

type MeTenant struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type IdentityEntry struct {
	Subject     string             `json:"subject"`
	Workspaces  []MeTenant         `json:"workspaces"`
	Invitations []PendingWorkspace `json:"invitations"`
	CanCreate   bool               `json:"canCreate"`
}

type PendingWorkspace struct {
	MeTenant
	Expires time.Time `json:"expires"`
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
