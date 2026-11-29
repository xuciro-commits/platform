package protocol

import (
	"time"

	"platformserver/platform"
)

type EmailCodeRequest struct {
	Email string `json:"email"`
}

type EmailCodeAnswer struct {
	ExpiresInSeconds int `json:"expiresInSeconds"`
}

type EmailVerifyRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

type AuthWorkspace = MeTenant

type AuthSession struct {
	Token     string          `json:"token,omitempty"`
	AccountID string          `json:"accountId"`
	Email     string          `json:"email"`
	Subject   string          `json:"subject"`
	Tenants   []AuthWorkspace `json:"tenants"`
}

type CapturedMail struct {
	ID      string    `json:"id"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Subject string    `json:"subject"`
	Text    string    `json:"text"`
	SentAt  time.Time `json:"sentAt"`
}

type MailChannel struct {
	URL          string `json:"url"`
	From         string `json:"from"`
	Secret       string `json:"secret,omitempty"`
	AllowPrivate bool   `json:"allowPrivate,omitempty"`
}

type OnboardingPackageOption struct {
	ID          string                   `json:"id"`
	Version     string                   `json:"version"`
	Title       string                   `json:"title"`
	Description string                   `json:"description,omitempty"`
	Kind        string                   `json:"kind,omitempty"`
	Source      string                   `json:"source"`
	URL         string                   `json:"url,omitempty"`
	Sha256      string                   `json:"sha256,omitempty"`
	Listing     *PackageListing          `json:"listing,omitempty"`
	Locales     map[string]CatalogLocale `json:"locales,omitempty"`
}

type OnboardingCatalogAnswer struct {
	PreselectedID string                    `json:"preselectedId,omitempty"`
	Packages      []OnboardingPackageOption `json:"packages"`
}

type OnboardingPackageReviewRequest struct {
	ID         string `json:"id"`
	Version    string `json:"version,omitempty"`
	URL        string `json:"url,omitempty"`
	Sha256     string `json:"sha256,omitempty"`
	LibraryURL string `json:"libraryUrl,omitempty"`
}

type OnboardingDependencyStep struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Source  string `json:"source"`
	URL     string `json:"url,omitempty"`
	Sha256  string `json:"sha256,omitempty"`
}

type OnboardingPackageReviewAnswer struct {
	Descriptor   platform.PackageDescriptor `json:"descriptor"`
	Origin       string                     `json:"origin,omitempty"`
	Sha256       string                     `json:"sha256,omitempty"`
	Dependencies []OnboardingDependencyStep `json:"dependencies"`
	Applications []string                   `json:"applications"`
	Roles        []string                   `json:"roles"`
	Problems     []string                   `json:"problems,omitempty"`
}

type CreateWorkspaceRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	ID             string `json:"id,omitempty"`
	Name           string `json:"name"`
	Language       string `json:"language,omitempty"`
	Timezone       string `json:"timezone,omitempty"`
	PackageID      string `json:"packageId,omitempty"`
	PackageVersion string `json:"packageVersion,omitempty"`
	PackageURL     string `json:"packageUrl,omitempty"`
	PackageSha256  string `json:"packageSha256,omitempty"`
	LibraryURL     string `json:"libraryUrl,omitempty"`
}

type CreateWorkspaceAnswer struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	MemberID      string   `json:"memberId"`
	Language      string   `json:"language"`
	Timezone      string   `json:"timezone"`
	InstalledApps []string `json:"installedApps"`
	InstalledPkgs []string `json:"installedPackages"`
}

type WorkspaceArtifactRef struct {
	Key    string `json:"key"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type WorkspaceArchiveManifest struct {
	Format              string                 `json:"format"`
	Epoch               int                    `json:"epoch"`
	Tenant              string                 `json:"tenant"`
	Name                string                 `json:"name"`
	Spec                TenantSpec             `json:"spec"`
	ExportedAt          time.Time              `json:"exportedAt"`
	EntryCount          int                    `json:"entryCount"`
	EntriesSHA256       string                 `json:"entriesSha256"`
	Artifacts           []WorkspaceArtifactRef `json:"artifacts"`
	RecordsDigest       string                 `json:"recordsDigest"`
	HistoryDigest       string                 `json:"historyDigest"`
	BalancesDigest      string                 `json:"balancesDigest"`
	CredentialsExcluded bool                   `json:"credentialsExcluded"`
}

type ImportWorkspaceAnswer struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Entries             int    `json:"entries"`
	Artifacts           int    `json:"artifacts"`
	RecordsDigest       string `json:"recordsDigest"`
	HistoryDigest       string `json:"historyDigest"`
	BalancesDigest      string `json:"balancesDigest"`
	CredentialsExcluded bool   `json:"credentialsExcluded"`
}

type AppRoleGrant struct {
	App   string
	Roles []string
	Sizes []int
}
