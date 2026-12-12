package protocol

import "time"

const (
	PortalApp             = "portal"
	PortalSiteType        = "portal.site"
	PortalNavItemType     = "portal.navitem"
	PortalPageType        = "portal.page"
	PortalSectionType     = "portal.section"
	PortalSectionItemType = "portal.sectionitem"
	PortalDocSpaceType    = "portal.docspace"
	PortalArticleType     = "portal.article"
	PortalAssetType       = "portal.asset"
	PortalInquiryType     = "portal.inquiry"
)

type PublicPortalNavItem struct {
	Label string `json:"label"`
	Href  string `json:"href"`
	Kind  string `json:"kind,omitempty"`
}

type PublicPortalTelemetry struct {
	SchemaEpoch    int       `json:"schemaEpoch"`
	PublishedTypes int       `json:"publishedTypes"`
	PublishedPages int       `json:"publishedPages"`
	PublicArticles int       `json:"publicArticles"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type PublicPortalSiteView struct {
	TenantID        string                 `json:"tenantId"`
	SiteID          string                 `json:"siteId"`
	HostDomain      string                 `json:"hostDomain,omitempty"`
	Title           string                 `json:"title"`
	Tagline         string                 `json:"tagline,omitempty"`
	Announcement    string                 `json:"announcement,omitempty"`
	AnnouncementURL string                 `json:"announcementUrl,omitempty"`
	DefaultPage     string                 `json:"defaultPage,omitempty"`
	DefaultDocSpace string                 `json:"defaultDocSpace,omitempty"`
	WebChatEnabled  bool                   `json:"webchatEnabled,omitempty"`
	SignupBundle    string                 `json:"signupBundle,omitempty"`
	NavItems        []PublicPortalNavItem  `json:"navItems"`
	Language        string                 `json:"language,omitempty"`
	Languages       []string               `json:"languages,omitempty"`
	Telemetry       *PublicPortalTelemetry `json:"telemetry,omitempty"`
	UpdatedAt       time.Time              `json:"updatedAt"`
}

type PublicPortalMediaRef struct {
	AssetID    string `json:"assetId,omitempty"`
	Track      string `json:"track,omitempty"`
	Alt        string `json:"alt,omitempty"`
	Caption    string `json:"caption,omitempty"`
	URL        string `json:"url,omitempty"`
	LightURL   string `json:"lightUrl,omitempty"`
	DarkURL    string `json:"darkUrl,omitempty"`
	LightZhURL string `json:"lightZhUrl,omitempty"`
	DarkZhURL  string `json:"darkZhUrl,omitempty"`
	LightEnURL string `json:"lightEnUrl,omitempty"`
	DarkEnURL  string `json:"darkEnUrl,omitempty"`
}

type PublicPortalSectionItem struct {
	ID          string                `json:"id,omitempty"`
	RowPosition int                   `json:"rowPosition,omitempty"`
	ItemKind    string                `json:"itemKind,omitempty"`
	Title       string                `json:"title"`
	Description string                `json:"description,omitempty"`
	Badge       string                `json:"badge,omitempty"`
	Value       string                `json:"value,omitempty"`
	Col2        string                `json:"col2,omitempty"`
	Col3        string                `json:"col3,omitempty"`
	Tone        string                `json:"tone,omitempty"`
	Code        string                `json:"code,omitempty"`
	Language    string                `json:"language,omitempty"`
	Href        string                `json:"href,omitempty"`
	Author      string                `json:"author,omitempty"`
	Role        string                `json:"role,omitempty"`
	VerifiedBy  string                `json:"verifiedBy,omitempty"`
	SourceRef   string                `json:"sourceRef,omitempty"`
	UpdatedAt   string                `json:"updatedAt,omitempty"`
	Media       *PublicPortalMediaRef `json:"media,omitempty"`
}

type PublicPortalSectionView struct {
	ID                string                    `json:"id"`
	RowPosition       int                       `json:"rowPosition"`
	Kind              string                    `json:"kind"`
	Eyebrow           string                    `json:"eyebrow,omitempty"`
	Title             string                    `json:"title,omitempty"`
	Body              string                    `json:"body,omitempty"`
	CTAPrimaryLabel   string                    `json:"ctaPrimaryLabel,omitempty"`
	CTAPrimaryHref    string                    `json:"ctaPrimaryHref,omitempty"`
	CTASecondaryLabel string                    `json:"ctaSecondaryLabel,omitempty"`
	CTASecondaryHref  string                    `json:"ctaSecondaryHref,omitempty"`
	Code              string                    `json:"code,omitempty"`
	CodeLanguage      string                    `json:"codeLanguage,omitempty"`
	CodeTitle         string                    `json:"codeTitle,omitempty"`
	MatrixHeaders     []string                  `json:"matrixHeaders,omitempty"`
	VerifiedBy        string                    `json:"verifiedBy,omitempty"`
	SourceRef         string                    `json:"sourceRef,omitempty"`
	Media             *PublicPortalMediaRef     `json:"media,omitempty"`
	Items             []PublicPortalSectionItem `json:"items,omitempty"`
	SandboxType       string                    `json:"sandboxType,omitempty"`
	SandboxColumns    []string                  `json:"sandboxColumns,omitempty"`
	SandboxRows       []map[string]any          `json:"sandboxRows,omitempty"`
}

type PublicPortalPageView struct {
	TenantID          string                    `json:"tenantId"`
	SiteID            string                    `json:"siteId"`
	PageID            string                    `json:"pageId"`
	Slug              string                    `json:"slug"`
	Title             string                    `json:"title"`
	Summary           string                    `json:"summary,omitempty"`
	SEOTitle          string                    `json:"seoTitle,omitempty"`
	SEODescription    string                    `json:"seoDescription,omitempty"`
	CanonicalPath     string                    `json:"canonicalPath"`
	OGImageURL        string                    `json:"ogImageUrl,omitempty"`
	HeroAsset         *PublicPortalMediaRef     `json:"heroAsset,omitempty"`
	CTAPrimaryLabel   string                    `json:"ctaPrimaryLabel,omitempty"`
	CTAPrimaryHref    string                    `json:"ctaPrimaryHref,omitempty"`
	CTASecondaryLabel string                    `json:"ctaSecondaryLabel,omitempty"`
	CTASecondaryHref  string                    `json:"ctaSecondaryHref,omitempty"`
	Sections          []PublicPortalSectionView `json:"sections"`
	UpdatedAt         time.Time                 `json:"updatedAt"`
}

type PublicPortalDocTreeItem struct {
	ID        string                    `json:"id"`
	SpaceSlug string                    `json:"spaceSlug"`
	Slug      string                    `json:"slug"`
	Title     string                    `json:"title"`
	Summary   string                    `json:"summary,omitempty"`
	ParentID  string                    `json:"parentId,omitempty"`
	SortOrder int                       `json:"sortOrder,omitempty"`
	Children  []PublicPortalDocTreeItem `json:"children,omitempty"`
}

type PublicPortalDocSpaceView struct {
	ID          string                    `json:"id"`
	Slug        string                    `json:"slug"`
	Title       string                    `json:"title"`
	Description string                    `json:"description,omitempty"`
	SortOrder   int                       `json:"sortOrder,omitempty"`
	Articles    []PublicPortalDocTreeItem `json:"articles"`
}

type PublicPortalDocsIndexView struct {
	TenantID  string                     `json:"tenantId"`
	SiteID    string                     `json:"siteId"`
	Spaces    []PublicPortalDocSpaceView `json:"spaces"`
	UpdatedAt time.Time                  `json:"updatedAt"`
}

type PublicPortalArticleView struct {
	TenantID       string    `json:"tenantId"`
	ID             string    `json:"id"`
	SpaceID        string    `json:"spaceId"`
	SpaceSlug      string    `json:"spaceSlug"`
	SpaceTitle     string    `json:"spaceTitle"`
	Slug           string    `json:"slug"`
	Title          string    `json:"title"`
	Summary        string    `json:"summary,omitempty"`
	Body           string    `json:"body"`
	RefDeclaration string    `json:"refDeclaration,omitempty"`
	VerifiedBy     string    `json:"verifiedBy,omitempty"`
	ReadingMinutes int       `json:"readingMinutes,omitempty"`
	PDFURL         string    `json:"pdfUrl,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type PublicPortalSearchHit struct {
	Kind      string  `json:"kind"`
	Document  string  `json:"document"`
	Title     string  `json:"title"`
	Summary   string  `json:"summary,omitempty"`
	Snippet   string  `json:"snippet,omitempty"`
	Href      string  `json:"href"`
	SpaceSlug string  `json:"spaceSlug,omitempty"`
	Score     float64 `json:"score"`
}

type PublicPortalSearchAnswer struct {
	Query string                  `json:"query"`
	Hits  []PublicPortalSearchHit `json:"hits"`
}

type PublicPortalInquiryInput struct {
	PageSlug    string `json:"pageSlug,omitempty"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Phone       string `json:"phone,omitempty"`
	Company     string `json:"company,omitempty"`
	Role        string `json:"role,omitempty"`
	Message     string `json:"message,omitempty"`
	Source      string `json:"source,omitempty"`
	UTMSource   string `json:"utmSource,omitempty"`
	UTMMedium   string `json:"utmMedium,omitempty"`
	UTMCampaign string `json:"utmCampaign,omitempty"`
}

type PublicPortalInquiryAnswer struct {
	ID                string    `json:"id"`
	State             string    `json:"state"`
	CreatedAt         time.Time `json:"createdAt"`
	DownstreamRef     string    `json:"downstreamRef,omitempty"`
	DownstreamRefType string    `json:"downstreamRefType,omitempty"`
}

type PublicPortalSnapshot struct {
	Kind          string                     `json:"kind"`
	TenantID      string                     `json:"tenantId"`
	Lang          string                     `json:"lang,omitempty"`
	Title         string                     `json:"title"`
	Description   string                     `json:"description,omitempty"`
	CanonicalPath string                     `json:"canonicalPath"`
	OGImageURL    string                     `json:"ogImageUrl,omitempty"`
	Site          *PublicPortalSiteView      `json:"site,omitempty"`
	Page          *PublicPortalPageView      `json:"page,omitempty"`
	DocsIndex     *PublicPortalDocsIndexView `json:"docsIndex,omitempty"`
	Article       *PublicPortalArticleView   `json:"article,omitempty"`
}

type PublicHTMLInjection struct {
	Title         string
	Description   string
	CanonicalPath string
	OGImageURL    string
	SnapshotJSON  []byte
	NoScriptHTML  string
}
