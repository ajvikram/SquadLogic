// Package docgen generates Word (.docx) and PowerPoint (.pptx) documents
// using pure Go (archive/zip + OpenXML). The LLM composes DocumentSection
// or SlideContent structs, and these functions render them into downloadable
// Office documents.
package docgen

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"
)

// ──────────────────────────────────────────────────────────────────────
// Public types
// ──────────────────────────────────────────────────────────────────────

// TemplateStyle holds formatting for the Word document.
type TemplateStyle struct {
	HeadingFont      string `json:"headingFont"`
	BodyFont         string `json:"bodyFont"`
	HeadingSz        int    `json:"headingSz"` // half-points (e.g. 28 = 14pt)
	BodySz           int    `json:"bodySz"`
	TableBorderColor string `json:"tableBorderColor"`
	TableHeaderBg    string `json:"tableHeaderBg"`
	TableHeaderColor string `json:"tableHeaderColor"`
	PageWidth        int    `json:"pageWidth"`  // twips
	PageHeight       int    `json:"pageHeight"` // twips
}

// DefaultStyle returns professional formatting defaults.
func DefaultStyle() TemplateStyle {
	return TemplateStyle{
		HeadingFont:      "Calibri",
		BodyFont:         "Calibri",
		HeadingSz:        28, // 14pt
		BodySz:           22, // 11pt
		TableBorderColor: "4472C4",
		TableHeaderBg:    "4472C4",
		TableHeaderColor: "FFFFFF",
		PageWidth:        12240, // 8.5 inches
		PageHeight:       15840, // 11 inches
	}
}

// DocumentSection represents a section in a generated document.
type DocumentSection struct {
	Title       string            `json:"title"`
	Content     string            `json:"content"`
	Level       int               `json:"level"` // 1=H1, 2=H2, 3=H3, 4=H4; 0 defaults to 2
	Table       *SectionTable     `json:"table,omitempty"`
	Subsections []DocumentSection `json:"subsections,omitempty"`
}

// SectionTable defines a simple table within a section.
type SectionTable struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

// ──────────────────────────────────────────────────────────────────────
// Generate from free-form sections (LLM-driven)
// ──────────────────────────────────────────────────────────────────────

// GenerateFromSections creates a .docx from free-form sections.
func GenerateFromSections(docTitle string, sections []DocumentSection, style TemplateStyle) ([]byte, error) {
	var body strings.Builder

	body.WriteString(heading1(style, docTitle))
	body.WriteString(paragraph(style, fmt.Sprintf("Generated: %s", time.Now().Format("January 2, 2006"))))
	body.WriteString(paragraphEmpty())

	for _, sec := range sections {
		renderSection(&body, style, sec)
	}

	return buildDocx(body.String(), style)
}

func renderSection(sb *strings.Builder, style TemplateStyle, sec DocumentSection) {
	level := sec.Level
	if level <= 0 {
		level = 2
	}

	switch level {
	case 1:
		sb.WriteString(heading1(style, sec.Title))
	case 2:
		sb.WriteString(heading2(style, sec.Title))
	case 3:
		sb.WriteString(heading3(style, sec.Title))
	default:
		sb.WriteString(heading4(style, sec.Title))
	}

	if sec.Content != "" {
		sb.WriteString(paragraph(style, sec.Content))
	}

	if sec.Table != nil && len(sec.Table.Headers) > 0 {
		sb.WriteString(tableStart(style, sec.Table.Headers))
		for _, row := range sec.Table.Rows {
			for len(row) < len(sec.Table.Headers) {
				row = append(row, "")
			}
			sb.WriteString(tableRow(style, row))
		}
		sb.WriteString(tableEnd())
	}

	for _, sub := range sec.Subsections {
		if sub.Level <= 0 {
			sub.Level = level + 1
			if sub.Level > 4 {
				sub.Level = 4
			}
		}
		renderSection(sb, style, sub)
	}
}

// ──────────────────────────────────────────────────────────────────────
// OpenXML building
// ──────────────────────────────────────────────────────────────────────

func buildDocx(bodyXML string, style TemplateStyle) ([]byte, error) {
	buf := new(bytes.Buffer)
	w := zip.NewWriter(buf)

	ct := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`
	if err := addEntry(w, "[Content_Types].xml", ct); err != nil {
		return nil, err
	}

	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`
	if err := addEntry(w, "_rels/.rels", rels); err != nil {
		return nil, err
	}

	docRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`
	if err := addEntry(w, "word/_rels/document.xml.rels", docRels); err != nil {
		return nil, err
	}

	stylesXML := buildStylesXML(style)
	if err := addEntry(w, "word/styles.xml", stylesXML); err != nil {
		return nil, err
	}

	docXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:wpc="http://schemas.microsoft.com/office/word/2010/wordprocessingCanvas"
  xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"
  xmlns:o="urn:schemas-microsoft-com:office:office"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"
  xmlns:v="urn:schemas-microsoft-com:vml"
  xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
  xmlns:w10="urn:schemas-microsoft-com:office:word"
  xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
  xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml"
  xmlns:wpg="http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
  xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
  mc:Ignorable="w14 wp14">
  <w:body>
%s
    <w:sectPr>
      <w:pgSz w:w="%d" w:h="%d"/>
      <w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/>
    </w:sectPr>
  </w:body>
</w:document>`, bodyXML, style.PageWidth, style.PageHeight)
	if err := addEntry(w, "word/document.xml", docXML); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildStylesXML(s TemplateStyle) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults>
    <w:rPrDefault>
      <w:rPr>
        <w:rFonts w:ascii="%s" w:hAnsi="%s" w:cs="%s"/>
        <w:sz w:val="%d"/>
        <w:szCs w:val="%d"/>
      </w:rPr>
    </w:rPrDefault>
  </w:docDefaults>
  <w:style w:type="paragraph" w:styleId="Heading1">
    <w:name w:val="heading 1"/>
    <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
    <w:rPr>
      <w:rFonts w:ascii="%s" w:hAnsi="%s"/>
      <w:b/><w:sz w:val="%d"/><w:szCs w:val="%d"/>
      <w:color w:val="1F4E79"/>
    </w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading2">
    <w:name w:val="heading 2"/>
    <w:rPr>
      <w:rFonts w:ascii="%s" w:hAnsi="%s"/>
      <w:b/><w:sz w:val="%d"/><w:szCs w:val="%d"/>
      <w:color w:val="2E75B6"/>
    </w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading3">
    <w:name w:val="heading 3"/>
    <w:rPr>
      <w:rFonts w:ascii="%s" w:hAnsi="%s"/>
      <w:b/><w:sz w:val="%d"/><w:szCs w:val="%d"/>
      <w:color w:val="4472C4"/>
    </w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading4">
    <w:name w:val="heading 4"/>
    <w:rPr>
      <w:rFonts w:ascii="%s" w:hAnsi="%s"/>
      <w:b/><w:i/><w:sz w:val="%d"/><w:szCs w:val="%d"/>
      <w:color w:val="4472C4"/>
    </w:rPr>
  </w:style>
</w:styles>`,
		s.BodyFont, s.BodyFont, s.BodyFont, s.BodySz, s.BodySz,
		s.HeadingFont, s.HeadingFont, s.HeadingSz+8, s.HeadingSz+8,
		s.HeadingFont, s.HeadingFont, s.HeadingSz+4, s.HeadingSz+4,
		s.HeadingFont, s.HeadingFont, s.HeadingSz, s.HeadingSz,
		s.HeadingFont, s.HeadingFont, s.HeadingSz-2, s.HeadingSz-2,
	)
}

func addEntry(w *zip.Writer, name, content string) error {
	f, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, content)
	return err
}

// ──────────────────────────────────────────────────────────────────────
// XML helpers
// ──────────────────────────────────────────────────────────────────────

func escapeXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

func heading1(s TemplateStyle, text string) string {
	return fmt.Sprintf(`    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s"/><w:b/><w:sz w:val="%d"/><w:color w:val="1F4E79"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>
    </w:p>
`, s.HeadingFont, s.HeadingFont, s.HeadingSz+8, escapeXML(text))
}

func heading2(s TemplateStyle, text string) string {
	return fmt.Sprintf(`    <w:p>
      <w:pPr><w:pStyle w:val="Heading2"/></w:pPr>
      <w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s"/><w:b/><w:sz w:val="%d"/><w:color w:val="2E75B6"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>
    </w:p>
`, s.HeadingFont, s.HeadingFont, s.HeadingSz+4, escapeXML(text))
}

func heading3(s TemplateStyle, text string) string {
	return fmt.Sprintf(`    <w:p>
      <w:pPr><w:pStyle w:val="Heading3"/></w:pPr>
      <w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s"/><w:b/><w:sz w:val="%d"/><w:color w:val="4472C4"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>
    </w:p>
`, s.HeadingFont, s.HeadingFont, s.HeadingSz, escapeXML(text))
}

func heading4(s TemplateStyle, text string) string {
	return fmt.Sprintf(`    <w:p>
      <w:pPr><w:pStyle w:val="Heading4"/></w:pPr>
      <w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s"/><w:b/><w:i/><w:sz w:val="%d"/><w:color w:val="4472C4"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>
    </w:p>
`, s.HeadingFont, s.HeadingFont, s.HeadingSz-2, escapeXML(text))
}

func paragraph(s TemplateStyle, text string) string {
	if text == "" {
		return paragraphEmpty()
	}
	lines := strings.Split(text, "\n")
	var sb strings.Builder
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			sb.WriteString(paragraphEmpty())
			continue
		}
		sb.WriteString(fmt.Sprintf(`    <w:p>
      <w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s"/><w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>
    </w:p>
`, s.BodyFont, s.BodyFont, s.BodySz, escapeXML(line)))
	}
	return sb.String()
}

func paragraphEmpty() string {
	return "    <w:p/>\n"
}

// ── Table helpers ────────────────────────────────────────────────────

func tableStart(s TemplateStyle, headers []string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`    <w:tbl>
      <w:tblPr>
        <w:tblW w:w="5000" w:type="pct"/>
        <w:tblBorders>
          <w:top w:val="single" w:sz="4" w:space="0" w:color="%s"/>
          <w:left w:val="single" w:sz="4" w:space="0" w:color="%s"/>
          <w:bottom w:val="single" w:sz="4" w:space="0" w:color="%s"/>
          <w:right w:val="single" w:sz="4" w:space="0" w:color="%s"/>
          <w:insideH w:val="single" w:sz="4" w:space="0" w:color="%s"/>
          <w:insideV w:val="single" w:sz="4" w:space="0" w:color="%s"/>
        </w:tblBorders>
        <w:tblLook w:val="04A0"/>
      </w:tblPr>
`, s.TableBorderColor, s.TableBorderColor, s.TableBorderColor,
		s.TableBorderColor, s.TableBorderColor, s.TableBorderColor))

	sb.WriteString("      <w:tblGrid>")
	for range headers {
		sb.WriteString("<w:gridCol/>")
	}
	sb.WriteString("</w:tblGrid>\n")

	sb.WriteString("      <w:tr>\n")
	for _, h := range headers {
		sb.WriteString(fmt.Sprintf(`        <w:tc>
          <w:tcPr><w:shd w:val="clear" w:color="auto" w:fill="%s"/></w:tcPr>
          <w:p><w:r><w:rPr><w:b/><w:color w:val="%s"/><w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>
        </w:tc>
`, s.TableHeaderBg, s.TableHeaderColor, s.BodySz, escapeXML(h)))
	}
	sb.WriteString("      </w:tr>\n")
	return sb.String()
}

func tableRow(s TemplateStyle, cells []string) string {
	var sb strings.Builder
	sb.WriteString("      <w:tr>\n")
	for _, cell := range cells {
		sb.WriteString(fmt.Sprintf(`        <w:tc>
          <w:p><w:r><w:rPr><w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>
        </w:tc>
`, s.BodySz, escapeXML(cell)))
	}
	sb.WriteString("      </w:tr>\n")
	return sb.String()
}

func tableEnd() string {
	return "    </w:tbl>\n    <w:p/>\n"
}
