package files

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"fmt"
	"math"
	runtimeprotocol "platformserver/kernel/protocol"
	"strings"
	"unicode/utf16"
)

const (
	pdfPageWidth    = 595.28
	pdfPageHeight   = 841.89
	pdfMarginX      = 44.0
	pdfMarginTop    = 48.0
	pdfMarginBottom = 52.0
	pdfContentWidth = pdfPageWidth - 2*pdfMarginX
)

type pdfPageStream struct {
	buf bytes.Buffer
}

type pdfComposer struct {
	pages []*pdfPageStream
	cur   *pdfPageStream
	y     float64
}

func newPDFComposer() *pdfComposer {
	c := &pdfComposer{}
	c.newPage()
	return c
}

func (c *pdfComposer) newPage() {
	p := &pdfPageStream{}
	c.pages = append(c.pages, p)
	c.cur = p
	c.y = pdfPageHeight - pdfMarginTop
}

func (c *pdfComposer) ensureSpace(need float64) bool {
	if c.y-need < pdfMarginBottom {
		c.newPage()
		return true
	}
	return false
}

func isASCIIPrintable(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			return false
		}
	}
	return true
}

func escapePDFASCII(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte(')')
	return b.String()
}

func encodeUTF16BEHex(s string) string {
	codes := utf16.Encode([]rune(s))
	raw := make([]byte, len(codes)*2)
	for i, code := range codes {
		raw[i*2] = byte(code >> 8)
		raw[i*2+1] = byte(code)
	}
	return "<" + strings.ToUpper(hex.EncodeToString(raw)) + ">"
}

func runeAdvanceUnits(r rune) float64 {
	switch {
	case r == ' ':
		return 0.30
	case r >= '0' && r <= '9':
		return 0.56
	case r >= 'A' && r <= 'Z':
		return 0.66
	case r >= 'a' && r <= 'z':
		return 0.53
	case r < 128:
		return 0.45
	default:
		return 1.0
	}
}

func measurePDFText(s string, fontSize float64) float64 {
	total := 0.0
	for _, r := range s {
		total += runeAdvanceUnits(r) * fontSize
	}
	return total
}

func wrapPDFText(s string, fontSize, maxWidth float64, maxLines int) []string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n")
	if cleaned == "" {
		return []string{""}
	}
	if maxWidth <= fontSize {
		return []string{cleaned}
	}
	var out []string
	for _, para := range strings.Split(cleaned, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var line strings.Builder
		width := 0.0
		for _, r := range para {
			rw := runeAdvanceUnits(r) * fontSize
			if line.Len() > 0 && width+rw > maxWidth {
				out = append(out, strings.TrimRight(line.String(), " "))
				if maxLines > 0 && len(out) >= maxLines {
					return out
				}
				line.Reset()
				width = 0
				if r == ' ' {
					continue
				}
			}
			line.WriteRune(r)
			width += rw
		}
		if line.Len() > 0 {
			out = append(out, strings.TrimRight(line.String(), " "))
			if maxLines > 0 && len(out) >= maxLines {
				return out
			}
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func (p *pdfPageStream) setFillRGB(r, g, b float64) {
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f rg\n", r, g, b)
}

func (p *pdfPageStream) setStrokeRGB(r, g, b float64) {
	fmt.Fprintf(&p.buf, "%.3f %.3f %.3f RG\n", r, g, b)
}

func (p *pdfPageStream) fillRect(x, y, w, h, r, g, b float64) {
	p.setFillRGB(r, g, b)
	fmt.Fprintf(&p.buf, "%.2f %.2f %.2f %.2f re f\n", x, y, w, h)
}

func (p *pdfPageStream) drawLine(x1, y1, x2, y2, lineWidth, r, g, b float64) {
	p.setStrokeRGB(r, g, b)
	fmt.Fprintf(&p.buf, "%.2f w %.2f %.2f m %.2f %.2f l S\n", lineWidth, x1, y1, x2, y2)
}

func (p *pdfPageStream) drawText(s string, x, y, fontSize float64, bold bool, r, g, b float64) {
	if s == "" {
		return
	}
	p.setFillRGB(r, g, b)
	if isASCIIPrintable(s) {
		font := "/F1"
		if bold {
			font = "/F2"
		}
		fmt.Fprintf(&p.buf, "BT %s %.2f Tf %.2f %.2f Td %s Tj ET\n", font, fontSize, x, y, escapePDFASCII(s))
		return
	}
	if bold {
		p.setStrokeRGB(r, g, b)
		fmt.Fprintf(&p.buf, "q %.2f w BT 2 Tr /F3 %.2f Tf %.2f %.2f Td %s Tj 0 Tr ET Q\n", math.Max(0.25, fontSize*0.028), fontSize, x, y, encodeUTF16BEHex(s))
		return
	}
	fmt.Fprintf(&p.buf, "BT /F3 %.2f Tf %.2f %.2f Td %s Tj ET\n", fontSize, x, y, encodeUTF16BEHex(s))
}

func (p *pdfPageStream) drawTextAligned(s string, x, y, width, fontSize float64, bold, rightAlign bool, r, g, b float64) {
	if s == "" {
		return
	}
	drawX := x
	if rightAlign {
		tw := measurePDFText(s, fontSize)
		if tw < width {
			drawX = x + (width - tw)
		}
	}
	p.drawText(s, drawX, y, fontSize, bold, r, g, b)
}

func computeTableColumnWidths(cols []runtimeprotocol.DocumentRenderColumn, rows [][]string, totals []string) []float64 {
	n := len(cols)
	if n == 0 {
		return nil
	}
	weights := make([]float64, n)
	sumWeight := 0.0
	for j, col := range cols {
		maxW := measurePDFText(col.Label, 9.5) + 16
		for _, row := range rows {
			if j < len(row) {
				maxW = math.Max(maxW, math.Min(190, measurePDFText(row[j], 9.0)+16))
			}
		}
		if j < len(totals) && totals[j] != "" {
			maxW = math.Max(maxW, math.Min(190, measurePDFText(totals[j], 9.0)+16))
		}
		if col.Numeric {
			maxW = math.Max(68, math.Min(120, maxW))
		} else {
			maxW = math.Max(72, math.Min(210, maxW))
		}
		weights[j] = maxW
		sumWeight += maxW
	}
	widths := make([]float64, n)
	if sumWeight <= 0 {
		each := pdfContentWidth / float64(n)
		for j := range widths {
			widths[j] = each
		}
		return widths
	}
	for j := range widths {
		widths[j] = (weights[j] / sumWeight) * pdfContentWidth
	}
	return widths
}

func RenderDocumentPDF(snap runtimeprotocol.DocumentRenderSnapshot) ([]byte, error) {
	c := newPDFComposer()

	headingLines := wrapPDFText(cmp.Or(snap.Heading, snap.RecordID, snap.Target), 18, pdfContentWidth-110, 3)
	for i, line := range headingLines {
		if i == 0 && snap.Status != "" {
			badgeW := math.Min(120, measurePDFText(snap.Status, 9.0)+18)
			badgeX := pdfMarginX + pdfContentWidth - badgeW
			c.cur.fillRect(badgeX, c.y-4, badgeW, 18, 0.93, 0.95, 0.98)
			c.cur.drawTextAligned(snap.Status, badgeX+9, c.y+1, badgeW-18, 9.0, true, false, 0.14, 0.25, 0.44)
		}
		c.cur.drawText(line, pdfMarginX, c.y, 18, true, 0.07, 0.09, 0.13)
		c.y -= 23
	}

	subParts := []string{}
	if strings.TrimSpace(snap.Subtitle) != "" {
		subParts = append(subParts, strings.TrimSpace(snap.Subtitle))
	}
	if strings.TrimSpace(snap.RecordID) != "" {
		subParts = append(subParts, strings.TrimSpace(snap.RecordID))
	}
	if len(subParts) > 0 {
		c.cur.drawText(strings.Join(subParts, "  ·  "), pdfMarginX, c.y+2, 10.0, false, 0.36, 0.40, 0.46)
		c.y -= 16
	}

	c.cur.drawLine(pdfMarginX, c.y, pdfMarginX+pdfContentWidth, c.y, 0.75, 0.84, 0.86, 0.89)
	c.y -= 18

	for _, sec := range snap.Sections {
		if len(sec.Fields) == 0 {
			continue
		}
		c.ensureSpace(44)
		c.cur.drawText(sec.Title, pdfMarginX, c.y, 11.5, true, 0.11, 0.14, 0.20)
		c.y -= 16

		colGap := 20.0
		colW := (pdfContentWidth - colGap) / 2.0
		i := 0
		for i < len(sec.Fields) {
			f1 := sec.Fields[i]
			wide1 := strings.Contains(f1.Value, "\n") || measurePDFText(f1.Value, 9.5) > colW-8
			if wide1 || i+1 >= len(sec.Fields) {
				vLines := wrapPDFText(f1.Value, 9.5, pdfContentWidth, 8)
				rowH := 13.0 + float64(len(vLines))*13.0 + 6.0
				c.ensureSpace(rowH)
				c.cur.drawText(f1.Label, pdfMarginX, c.y, 8.5, false, 0.42, 0.46, 0.52)
				c.y -= 12.5
				for _, vl := range vLines {
					c.cur.drawText(vl, pdfMarginX, c.y, 9.5, false, 0.10, 0.12, 0.16)
					c.y -= 13.0
				}
				c.y -= 4.5
				i++
				continue
			}
			f2 := sec.Fields[i+1]
			wide2 := strings.Contains(f2.Value, "\n") || measurePDFText(f2.Value, 9.5) > colW-8
			if wide2 {
				vLines := wrapPDFText(f1.Value, 9.5, pdfContentWidth, 6)
				rowH := 13.0 + float64(len(vLines))*13.0 + 6.0
				c.ensureSpace(rowH)
				c.cur.drawText(f1.Label, pdfMarginX, c.y, 8.5, false, 0.42, 0.46, 0.52)
				c.y -= 12.5
				for _, vl := range vLines {
					c.cur.drawText(vl, pdfMarginX, c.y, 9.5, false, 0.10, 0.12, 0.16)
					c.y -= 13.0
				}
				c.y -= 4.5
				i++
				continue
			}
			lines1 := wrapPDFText(f1.Value, 9.5, colW-4, 4)
			lines2 := wrapPDFText(f2.Value, 9.5, colW-4, 4)
			maxL := max(len(lines1), len(lines2))
			rowH := 13.0 + float64(maxL)*13.0 + 6.0
			c.ensureSpace(rowH)
			x2 := pdfMarginX + colW + colGap
			c.cur.drawText(f1.Label, pdfMarginX, c.y, 8.5, false, 0.42, 0.46, 0.52)
			c.cur.drawText(f2.Label, x2, c.y, 8.5, false, 0.42, 0.46, 0.52)
			c.y -= 12.5
			for li := 0; li < maxL; li++ {
				if li < len(lines1) {
					c.cur.drawText(lines1[li], pdfMarginX, c.y, 9.5, false, 0.10, 0.12, 0.16)
				}
				if li < len(lines2) {
					c.cur.drawText(lines2[li], x2, c.y, 9.5, false, 0.10, 0.12, 0.16)
				}
				c.y -= 13.0
			}
			c.y -= 4.5
			i += 2
		}
		c.y -= 6
	}

	for _, tbl := range snap.Tables {
		if len(tbl.Columns) == 0 || len(tbl.Rows) == 0 {
			continue
		}
		colWidths := computeTableColumnWidths(tbl.Columns, tbl.Rows, tbl.Totals)
		drawTableHeader := func(withTitle bool) {
			if withTitle && strings.TrimSpace(tbl.Title) != "" {
				c.cur.drawText(tbl.Title, pdfMarginX, c.y, 11.5, true, 0.11, 0.14, 0.20)
				c.y -= 16
			}
			headerH := 20.0
			c.cur.fillRect(pdfMarginX, c.y-headerH+5, pdfContentWidth, headerH, 0.95, 0.96, 0.98)
			cx := pdfMarginX
			for j, col := range tbl.Columns {
				cellLines := wrapPDFText(col.Label, 8.5, colWidths[j]-10, 1)
				c.cur.drawTextAligned(cellLines[0], cx+5, c.y-9, colWidths[j]-10, 8.5, true, col.Numeric, 0.22, 0.26, 0.33)
				cx += colWidths[j]
			}
			c.cur.drawLine(pdfMarginX, c.y-headerH+5, pdfMarginX+pdfContentWidth, c.y-headerH+5, 0.6, 0.78, 0.81, 0.86)
			c.y -= headerH
		}

		c.ensureSpace(64)
		drawTableHeader(true)

		for _, row := range tbl.Rows {
			wrappedCells := make([][]string, len(tbl.Columns))
			maxCellLines := 1
			for j := range tbl.Columns {
				val := ""
				if j < len(row) {
					val = row[j]
				}
				lines := wrapPDFText(val, 8.8, colWidths[j]-10, 3)
				wrappedCells[j] = lines
				if len(lines) > maxCellLines {
					maxCellLines = len(lines)
				}
			}
			rowH := float64(maxCellLines)*12.0 + 7.0
			if c.ensureSpace(rowH + 6) {
				drawTableHeader(false)
			}
			cx := pdfMarginX
			for j, col := range tbl.Columns {
				for li, txt := range wrappedCells[j] {
					c.cur.drawTextAligned(txt, cx+5, c.y-8-float64(li)*12.0, colWidths[j]-10, 8.8, false, col.Numeric, 0.10, 0.12, 0.16)
				}
				cx += colWidths[j]
			}
			c.y -= rowH
			c.cur.drawLine(pdfMarginX, c.y+4, pdfMarginX+pdfContentWidth, c.y+4, 0.35, 0.89, 0.91, 0.94)
		}

		if tbl.HasTotals && len(tbl.Totals) == len(tbl.Columns) {
			totalH := 22.0
			if c.ensureSpace(totalH + 6) {
				drawTableHeader(false)
			}
			c.cur.fillRect(pdfMarginX, c.y-totalH+4, pdfContentWidth, totalH, 0.96, 0.97, 0.99)
			cx := pdfMarginX
			totalsLabel := cmp.Or(snap.LabelTotals, "Totals")
			for j, col := range tbl.Columns {
				cellText := tbl.Totals[j]
				if j == 0 {
					if cellText != "" {
						cellText = totalsLabel + "  " + cellText
					} else {
						cellText = totalsLabel
					}
				}
				if cellText != "" {
					lines := wrapPDFText(cellText, 8.8, colWidths[j]-10, 1)
					c.cur.drawTextAligned(lines[0], cx+5, c.y-10, colWidths[j]-10, 8.8, true, j > 0 && col.Numeric, 0.08, 0.10, 0.15)
				}
				cx += colWidths[j]
			}
			c.cur.drawLine(pdfMarginX, c.y-totalH+4, pdfMarginX+pdfContentWidth, c.y-totalH+4, 0.7, 0.75, 0.79, 0.85)
			c.y -= totalH
		}
		c.y -= 14
	}

	footerNeed := 64.0
	if strings.TrimSpace(snap.Footer) != "" {
		footerNeed += 22.0
	}
	c.ensureSpace(footerNeed)
	c.y -= 6
	c.cur.drawLine(pdfMarginX, c.y, pdfMarginX+pdfContentWidth, c.y, 0.6, 0.84, 0.86, 0.89)
	c.y -= 15

	metaPairs := [][2]string{
		{cmp.Or(snap.LabelRecordID, "Record ID"), cmp.Or(snap.RecordID, snap.Target)},
		{cmp.Or(snap.LabelRevision, "Revision"), fmt.Sprint(snap.Revision)},
	}
	if strings.TrimSpace(snap.RenderedBy) != "" {
		metaPairs = append(metaPairs, [2]string{cmp.Or(snap.LabelBy, "Printed by"), strings.TrimSpace(snap.RenderedBy)})
	}
	if strings.TrimSpace(snap.RenderedAt) != "" {
		metaPairs = append(metaPairs, [2]string{cmp.Or(snap.LabelAt, "Printed at"), strings.TrimSpace(snap.RenderedAt)})
	}
	var metaLine strings.Builder
	for i, pair := range metaPairs {
		if i > 0 {
			metaLine.WriteString("    ·    ")
		}
		metaLine.WriteString(pair[0])
		metaLine.WriteString(": ")
		metaLine.WriteString(pair[1])
	}
	for _, ml := range wrapPDFText(metaLine.String(), 8.5, pdfContentWidth, 2) {
		c.cur.drawText(ml, pdfMarginX, c.y, 8.5, false, 0.36, 0.40, 0.46)
		c.y -= 12.5
	}
	if strings.TrimSpace(snap.Footer) != "" {
		c.y -= 2
		for _, fl := range wrapPDFText(snap.Footer, 8.5, pdfContentWidth, 3) {
			c.cur.drawText(fl, pdfMarginX, c.y, 8.5, false, 0.42, 0.46, 0.52)
			c.y -= 12.0
		}
	}

	pageTotal := len(c.pages)
	pageLabel := cmp.Or(snap.LabelPage, "Page")
	for idx, pg := range c.pages {
		stamp := fmt.Sprintf("%s %d / %d", pageLabel, idx+1, pageTotal)
		pg.drawTextAligned(stamp, pdfMarginX, 24, pdfContentWidth, 8.0, false, true, 0.48, 0.52, 0.58)
	}

	return assemblePDF14(c.pages), nil
}

func assemblePDF14(pages []*pdfPageStream) []byte {
	var objs []string
	addObj := func(body string) int {
		objs = append(objs, body)
		return len(objs)
	}

	catalogID := addObj("")
	pagesID := addObj("")
	f1ID := addObj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	f2ID := addObj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	cidDescID := addObj("<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [0 -200 1000 800] /ItalicAngle 0 /Ascent 800 /Descent -200 /CapHeight 700 /StemV 80 >>")
	cidFontID := addObj(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /DW 1000 /W [32 126 500] /FontDescriptor %d 0 R >>", cidDescID))
	f3ID := addObj(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UTF16-H /DescendantFonts [%d 0 R] >>", cidFontID))

	pageIDs := make([]string, 0, len(pages))
	for _, pg := range pages {
		streamBytes := pg.buf.Bytes()
		contentID := addObj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(streamBytes), streamBytes))
		pageID := addObj(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R /F3 %d 0 R >> >> /Contents %d 0 R >>",
			pagesID, pdfPageWidth, pdfPageHeight, f1ID, f2ID, f3ID, contentID))
		pageIDs = append(pageIDs, fmt.Sprintf("%d 0 R", pageID))
	}

	objs[catalogID-1] = fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)
	objs[pagesID-1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(pageIDs, " "), len(pageIDs))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objs)+1)
	for i, body := range objs {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, catalogID, xrefOffset)
	return out.Bytes()
}
