package portal

import (
	"encoding/xml"
	"fmt"
	"platformserver/kernel/protocol"
	"slices"
	"strings"
	"time"
)

const sitemapXMLNS = "http:" + "//www.sitemaps.org/schemas/sitemap/0.9"

func (c *Compiled) BuildSitemapXML(baseURL string) []byte {
	type urlEntry struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	type urlSet struct {
		XMLName xml.Name   `xml:"urlset"`
		Xmlns   string     `xml:"xmlns,attr"`
		URLs    []urlEntry `xml:"url"`
	}
	base := strings.TrimRight(baseURL, "/")
	set := urlSet{Xmlns: sitemapXMLNS}
	if c == nil || !c.Active {
		raw, _ := xml.MarshalIndent(set, "", "  ")
		return append([]byte(xml.Header), raw...)
	}
	for _, slug := range c.PageOrder {
		pg := c.Pages[slug]
		entry := urlEntry{Loc: base + pg.CanonicalPath}
		if !pg.UpdatedAt.IsZero() {
			entry.LastMod = pg.UpdatedAt.UTC().Format(time.RFC3339)
		}
		set.URLs = append(set.URLs, entry)
	}
	keys := make([]string, 0, len(c.Articles))
	for k := range c.Articles {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		art := c.Articles[k]
		entry := urlEntry{Loc: base + "/docs/" + art.SpaceSlug + "/" + art.Slug}
		if !art.UpdatedAt.IsZero() {
			entry.LastMod = art.UpdatedAt.UTC().Format(time.RFC3339)
		}
		set.URLs = append(set.URLs, entry)
	}
	raw, _ := xml.MarshalIndent(set, "", "  ")
	return append([]byte(xml.Header), raw...)
}

func (c *Compiled) BuildLLMsTxt(baseURL string) string {
	if c == nil || !c.Active {
		return ""
	}
	base := strings.TrimRight(baseURL, "/")
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", c.Site.Title)
	if c.Site.Tagline != "" {
		fmt.Fprintf(&b, "> %s\n\n", c.Site.Tagline)
	}
	if len(c.PageOrder) > 0 {
		b.WriteString("## Pages\n\n")
		for _, slug := range c.PageOrder {
			pg := c.Pages[slug]
			if pg.Summary != "" {
				fmt.Fprintf(&b, "- [%s](%s%s): %s\n", pg.Title, base, pg.CanonicalPath, pg.Summary)
			} else {
				fmt.Fprintf(&b, "- [%s](%s%s)\n", pg.Title, base, pg.CanonicalPath)
			}
		}
		b.WriteByte('\n')
	}
	if len(c.DocsIndex.Spaces) > 0 {
		b.WriteString("## Documentation\n\n")
		for _, sp := range c.DocsIndex.Spaces {
			fmt.Fprintf(&b, "### %s\n\n", sp.Title)
			var walk func(items []protocol.PublicPortalDocTreeItem)
			walk = func(items []protocol.PublicPortalDocTreeItem) {
				for _, it := range items {
					mdURL := fmt.Sprintf("%s/docs/%s/%s.md", base, it.SpaceSlug, it.Slug)
					if it.Summary != "" {
						fmt.Fprintf(&b, "- [%s](%s): %s\n", it.Title, mdURL, it.Summary)
					} else {
						fmt.Fprintf(&b, "- [%s](%s)\n", it.Title, mdURL)
					}
					if len(it.Children) > 0 {
						walk(it.Children)
					}
				}
			}
			walk(sp.Articles)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (c *Compiled) BuildArticleMarkdown(space, slug string) (string, bool) {
	if c == nil || !c.Active {
		return "", false
	}
	art, ok := c.Articles[space+"/"+slug]
	if !ok {
		return "", false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", art.Title)
	if art.Summary != "" {
		fmt.Fprintf(&b, "> %s\n\n", art.Summary)
	}
	b.WriteString(art.Body)
	if !strings.HasSuffix(art.Body, "\n") {
		b.WriteByte('\n')
	}
	return b.String(), true
}
