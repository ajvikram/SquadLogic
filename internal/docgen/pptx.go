// Package docgen – PowerPoint (.pptx) generation using pure Go
// (archive/zip + Office Open XML PresentationML).
package docgen

import (
	"archive/zip"
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ──────────────────────────────────────────────────────────────────────
// Constants
// ──────────────────────────────────────────────────────────────────────

const (
	maxBulletsPerSlide = 7
	maxTableRows       = 10
)

// ──────────────────────────────────────────────────────────────────────
// Public types
// ──────────────────────────────────────────────────────────────────────

// SlideContent describes a single slide's content.
type SlideContent struct {
	Title      string        `json:"title"`
	Bullets    []string      `json:"bullets,omitempty"`
	Body       string        `json:"body,omitempty"`
	BodyRight  string        `json:"bodyRight,omitempty"`
	Table      *SectionTable `json:"table,omitempty"`
	Notes      string        `json:"notes,omitempty"`
	Layout     string        `json:"layout,omitempty"` // "title","content","section","twocol","blank"
	Transition string        `json:"transition,omitempty"`
}

// PptxStyle controls the presentation theme colors, fonts, and dimensions.
type PptxStyle struct {
	TitleFont   string `json:"titleFont"`
	BodyFont    string `json:"bodyFont"`
	AccentColor string `json:"accentColor"`
	BgColor     string `json:"bgColor"`
	TitleColor  string `json:"titleColor"`
	BodyColor   string `json:"bodyColor"`
	HeadingSize int    `json:"headingSize"` // hundredths of a point
	BodySize    int    `json:"bodySize"`
	AspectRatio string `json:"aspectRatio"` // "16:9" or "4:3"
	FooterText  string `json:"footerText"`
}

// DefaultPptxStyle returns a clean, professional default style.
func DefaultPptxStyle() PptxStyle {
	return PptxStyle{
		TitleFont:   "Calibri",
		BodyFont:    "Calibri",
		AccentColor: "4472C4",
		BgColor:     "FFFFFF",
		TitleColor:  "1F4E79",
		BodyColor:   "333333",
		HeadingSize: 3200,
		BodySize:    1800,
		AspectRatio: "16:9",
	}
}

func (s PptxStyle) slideDimensions() (int, int) {
	if s.AspectRatio == "4:3" {
		return 9144000, 6858000
	}
	return 12192000, 6858000
}

// ──────────────────────────────────────────────────────────────────────
// Generate PPTX from free-form sections (LLM-driven)
// ──────────────────────────────────────────────────────────────────────

// GeneratePptxFromSections creates a .pptx from LLM-composed sections.
func GeneratePptxFromSections(docTitle string, sections []DocumentSection, style PptxStyle) ([]byte, error) {
	if style.FooterText == "" {
		style.FooterText = docTitle + " | " + time.Now().Format("Jan 2006")
	}
	var slides []SlideContent

	slides = append(slides, SlideContent{
		Title:  docTitle,
		Body:   fmt.Sprintf("Generated: %s", time.Now().Format("January 2, 2006")),
		Layout: "title",
	})

	for _, sec := range sections {
		slides = append(slides, sectionToSlides(sec)...)
	}

	return buildPptx(slides, style)
}

// GeneratePptxFromSlides creates a .pptx directly from slide definitions.
func GeneratePptxFromSlides(slides []SlideContent, style PptxStyle) ([]byte, error) {
	if style.FooterText == "" {
		style.FooterText = time.Now().Format("January 2, 2006")
	}
	return buildPptx(slides, style)
}

// numberedListRE detects lines like "1. " or "1) "
var numberedListRE = regexp.MustCompile(`^\d+[.)]\s+`)

func sectionToSlides(sec DocumentSection) []SlideContent {
	var slides []SlideContent

	s := SlideContent{Title: sec.Title}

	if sec.Content != "" {
		lines := strings.Split(sec.Content, "\n")
		var bullets []string
		var numbered []string
		var bodyLines []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* ") || strings.HasPrefix(l, "• ") {
				var stripped string
				switch {
				case strings.HasPrefix(l, "- "):
					stripped = l[2:]
				case strings.HasPrefix(l, "* "):
					stripped = l[2:]
				default:
					stripped = strings.TrimPrefix(l, "• ")
				}
				bullets = append(bullets, stripped)
			} else if numberedListRE.MatchString(l) {
				numbered = append(numbered, l)
			} else {
				bodyLines = append(bodyLines, l)
			}
		}
		if len(bullets) > 0 {
			s.Bullets = bullets
			if len(bodyLines) > 0 {
				s.Body = strings.Join(bodyLines, "\n")
			}
		} else if len(numbered) > 0 {
			s.Bullets = numbered
			s.Layout = "content"
			if len(bodyLines) > 0 {
				s.Body = strings.Join(bodyLines, "\n")
			}
		} else {
			s.Body = sec.Content
		}
	}

	if sec.Table != nil && len(sec.Table.Headers) > 0 {
		s.Table = sec.Table
	}

	slides = append(slides, splitBullets(s)...)

	for _, sub := range sec.Subsections {
		slides = append(slides, sectionToSlides(sub)...)
	}

	return slides
}

// paginateTable splits a large table into multiple slides.
func paginateTable(title string, tbl *SectionTable) []SlideContent {
	if len(tbl.Rows) <= maxTableRows {
		return []SlideContent{{Title: title, Table: tbl}}
	}
	var slides []SlideContent
	total := len(tbl.Rows)
	page := 1
	for i := 0; i < total; i += maxTableRows {
		end := i + maxTableRows
		if end > total {
			end = total
		}
		pageTitle := fmt.Sprintf("%s (%d/%d)", title, page, (total+maxTableRows-1)/maxTableRows)
		slides = append(slides, SlideContent{
			Title: pageTitle,
			Table: &SectionTable{Headers: tbl.Headers, Rows: tbl.Rows[i:end]},
		})
		page++
	}
	return slides
}

func splitBullets(slide SlideContent) []SlideContent {
	if len(slide.Bullets) <= maxBulletsPerSlide {
		return []SlideContent{slide}
	}
	var out []SlideContent
	bullets := slide.Bullets
	page := 1
	total := (len(bullets) + maxBulletsPerSlide - 1) / maxBulletsPerSlide
	for i := 0; i < len(bullets); i += maxBulletsPerSlide {
		end := i + maxBulletsPerSlide
		if end > len(bullets) {
			end = len(bullets)
		}
		title := slide.Title
		if total > 1 {
			title = fmt.Sprintf("%s (%d/%d)", slide.Title, page, total)
		}
		s := slide
		s.Title = title
		s.Bullets = bullets[i:end]
		out = append(out, s)
		page++
	}
	return out
}

// ──────────────────────────────────────────────────────────────────────
// PPTX OpenXML building
// ──────────────────────────────────────────────────────────────────────

func buildPptx(slides []SlideContent, style PptxStyle) ([]byte, error) {
	buf := new(bytes.Buffer)
	w := zip.NewWriter(buf)

	numSlides := len(slides)
	if numSlides == 0 {
		return nil, fmt.Errorf("no slides to generate")
	}

	slideCX, slideCY := style.slideDimensions()

	notesSlides := make([]bool, numSlides)
	for i, slide := range slides {
		notesSlides[i] = slide.Notes != ""
	}

	if err := addEntry(w, "[Content_Types].xml", pptxContentTypes(numSlides, notesSlides)); err != nil {
		return nil, err
	}
	if err := addEntry(w, "_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/>
</Relationships>`); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/presentation.xml", pptxPresentation(numSlides, slideCX, slideCY)); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/_rels/presentation.xml.rels", pptxPresentationRels(numSlides)); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/slideLayouts/slideLayout1.xml", pptxSlideLayout()); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/slideLayouts/_rels/slideLayout1.xml.rels", pptxSlideLayoutRels()); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/slideMasters/slideMaster1.xml", pptxSlideMaster(style)); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/slideMasters/_rels/slideMaster1.xml.rels", pptxSlideMasterRels()); err != nil {
		return nil, err
	}
	if err := addEntry(w, "ppt/theme/theme1.xml", pptxTheme(style)); err != nil {
		return nil, err
	}

	for i, slide := range slides {
		slideNum := i + 1
		hasNotes := slide.Notes != ""

		slideXML := buildSlideXML(slide, style, slideNum, numSlides, slideCX, slideCY)
		if err := addEntry(w, fmt.Sprintf("ppt/slides/slide%d.xml", slideNum), slideXML); err != nil {
			return nil, err
		}

		slideRel := buildSlideRels(slideNum, hasNotes)
		if err := addEntry(w, fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", slideNum), slideRel); err != nil {
			return nil, err
		}

		if hasNotes {
			notesXML := buildNotesXML(slide.Notes, style)
			if err := addEntry(w, fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", slideNum), notesXML); err != nil {
				return nil, err
			}
			notesRel := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="../slides/slide%d.xml"/>
</Relationships>`, slideNum)
			if err := addEntry(w, fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", slideNum), notesRel); err != nil {
				return nil, err
			}
		}
	}

	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildSlideRels(slideNum int, hasNotes bool) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`)
	if hasNotes {
		fmt.Fprintf(&sb, `
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide%d.xml"/>`, slideNum)
	}
	sb.WriteString(`
</Relationships>`)
	return sb.String()
}

func buildNotesXML(notes string, style PptxStyle) string {
	lines := strings.Split(notes, "\n")
	var paras strings.Builder
	for _, line := range lines {
		paras.WriteString(fmt.Sprintf(`        <a:p><a:r><a:rPr lang="en-US" sz="1200" dirty="0"><a:latin typeface="%s"/></a:rPr><a:t>%s</a:t></a:r></a:p>
`, pptxEscapeXML(style.BodyFont), pptxEscapeXML(strings.TrimSpace(line))))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr/>
      <p:sp>
        <p:nvSpPr><p:cNvPr id="2" name="Notes Placeholder"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr>
        <p:spPr/>
        <p:txBody>
          <a:bodyPr/>
          <a:lstStyle/>
%s        </p:txBody>
      </p:sp>
    </p:spTree>
  </p:cSld>
</p:notes>`, paras.String())
}

func pptxContentTypes(numSlides int, notesSlides []bool) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>
  <Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>
  <Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>
  <Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>
`)
	for i := 1; i <= numSlides; i++ {
		fmt.Fprintf(&sb, `  <Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>
`, i)
	}
	for i := 0; i < numSlides; i++ {
		if notesSlides[i] {
			fmt.Fprintf(&sb, `  <Override PartName="/ppt/notesSlides/notesSlide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/>
`, i+1)
		}
	}
	sb.WriteString(`</Types>`)
	return sb.String()
}

func pptxPresentation(numSlides, slideCX, slideCY int) string {
	var slideList strings.Builder
	for i := 1; i <= numSlides; i++ {
		fmt.Fprintf(&slideList, `      <p:sldId id="%d" r:id="rId%d"/>
`, 255+i, i)
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:presentation xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:sldMasterIdLst>
    <p:sldMasterId id="2147483648" r:id="rId%d"/>
  </p:sldMasterIdLst>
  <p:sldIdLst>
%s  </p:sldIdLst>
  <p:sldSz cx="%d" cy="%d"/>
  <p:notesSz cx="6858000" cy="9144000"/>
</p:presentation>`, numSlides+1, slideList.String(), slideCX, slideCY)
}

func pptxPresentationRels(numSlides int) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
`)
	for i := 1; i <= numSlides; i++ {
		fmt.Fprintf(&sb, `  <Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide%d.xml"/>
`, i, i)
	}
	fmt.Fprintf(&sb, `  <Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="slideMasters/slideMaster1.xml"/>
`, numSlides+1)
	fmt.Fprintf(&sb, `  <Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="theme/theme1.xml"/>
`, numSlides+2)
	sb.WriteString(`</Relationships>`)
	return sb.String()
}

func pptxSlideLayout() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sldLayout xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
  type="blank">
  <p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/></p:spTree></p:cSld>
</p:sldLayout>`
}

func pptxSlideLayoutRels() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster" Target="../slideMasters/slideMaster1.xml"/>
</Relationships>`
}

func pptxSlideMaster(style PptxStyle) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sldMaster xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
    <p:bg>
      <p:bgPr>
        <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
        <a:effectLst/>
      </p:bgPr>
    </p:bg>
    <p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/></p:spTree>
  </p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
  <p:sldLayoutIdLst>
    <p:sldLayoutId id="2147483649" r:id="rId1"/>
  </p:sldLayoutIdLst>
  <p:txStyles>
    <p:titleStyle>
      <a:lvl1pPr algn="l">
        <a:defRPr sz="%d" b="1">
          <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
          <a:latin typeface="%s"/>
        </a:defRPr>
      </a:lvl1pPr>
    </p:titleStyle>
    <p:bodyStyle>
      <a:lvl1pPr>
        <a:defRPr sz="%d">
          <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
          <a:latin typeface="%s"/>
        </a:defRPr>
      </a:lvl1pPr>
    </p:bodyStyle>
  </p:txStyles>
</p:sldMaster>`, style.BgColor,
		style.HeadingSize, style.TitleColor, pptxEscapeXML(style.TitleFont),
		style.BodySize, style.BodyColor, pptxEscapeXML(style.BodyFont))
}

func pptxSlideMasterRels() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme" Target="../theme/theme1.xml"/>
</Relationships>`
}

func pptxTheme(style PptxStyle) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="SquadLogic Theme">
  <a:themeElements>
    <a:clrScheme name="SquadLogic">
      <a:dk1><a:srgbClr val="000000"/></a:dk1>
      <a:lt1><a:srgbClr val="%s"/></a:lt1>
      <a:dk2><a:srgbClr val="%s"/></a:dk2>
      <a:lt2><a:srgbClr val="E7E6E6"/></a:lt2>
      <a:accent1><a:srgbClr val="%s"/></a:accent1>
      <a:accent2><a:srgbClr val="ED7D31"/></a:accent2>
      <a:accent3><a:srgbClr val="A5A5A5"/></a:accent3>
      <a:accent4><a:srgbClr val="FFC000"/></a:accent4>
      <a:accent5><a:srgbClr val="5B9BD5"/></a:accent5>
      <a:accent6><a:srgbClr val="70AD47"/></a:accent6>
      <a:hlink><a:srgbClr val="0563C1"/></a:hlink>
      <a:folHlink><a:srgbClr val="954F72"/></a:folHlink>
    </a:clrScheme>
    <a:fontScheme name="SquadLogic">
      <a:majorFont><a:latin typeface="%s"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>
      <a:minorFont><a:latin typeface="%s"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont>
    </a:fontScheme>
    <a:fmtScheme name="Office">
      <a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>
      <a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>
      <a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>
      <a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>
    </a:fmtScheme>
  </a:themeElements>
</a:theme>`, style.BgColor, style.TitleColor, style.AccentColor,
		pptxEscapeXML(style.TitleFont), pptxEscapeXML(style.BodyFont))
}

// ──────────────────────────────────────────────────────────────────────
// Slide XML building
// ──────────────────────────────────────────────────────────────────────

func buildSlideXML(slide SlideContent, style PptxStyle, slideNum, totalSlides, slideCX, slideCY int) string {
	var sb strings.Builder

	transition := slide.Transition
	if transition == "" {
		transition = "fade"
	}

	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<p:sld xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
  xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
  xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main">
  <p:cSld>
`)

	layout := slide.Layout
	isTitleSlide := layout == "title"
	isSectionSlide := layout == "section"
	isTwoCol := layout == "twocol"

	if isTitleSlide || isSectionSlide {
		sb.WriteString(fmt.Sprintf(`    <p:bg>
      <p:bgPr>
        <a:gradFill>
          <a:gsLst>
            <a:gs pos="0"><a:srgbClr val="%s"/></a:gs>
            <a:gs pos="100000"><a:srgbClr val="%s"><a:shade val="60000"/></a:srgbClr></a:gs>
          </a:gsLst>
          <a:lin ang="5400000" scaled="1"/>
        </a:gradFill>
        <a:effectLst/>
      </p:bgPr>
    </p:bg>
`, style.AccentColor, style.AccentColor))
	}

	sb.WriteString(`    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr/>
`)

	shapeID := 2

	switch {
	case isTitleSlide:
		titleCX := slideCX - 3048000
		sb.WriteString(titleShapeStyled(shapeID, slide.Title, style.TitleFont, "FFFFFF",
			style.HeadingSize+400, 1524000, slideCY/2-1200000, titleCX, 1600000, "ctr"))
		shapeID++
		if slide.Body != "" {
			sb.WriteString(bodyShapeStyled(shapeID, slide.Body, style.BodyFont, "E0E0E0",
				style.BodySize, 1524000, slideCY/2+600000, titleCX, 800000))
			shapeID++
		}
		sb.WriteString(decorativeLine(shapeID, style, slideCX, slideCY))
		shapeID++

	case isSectionSlide:
		titleCX := slideCX - 2000000
		sb.WriteString(titleShapeStyled(shapeID, slide.Title, style.TitleFont, "FFFFFF",
			style.HeadingSize+200, 1000000, slideCY/2-1000000, titleCX, 1200000, "l"))
		shapeID++
		if slide.Body != "" {
			sb.WriteString(bodyShapeStyled(shapeID, slide.Body, style.BodyFont, "D0D0D0",
				style.BodySize, 1000000, slideCY/2+400000, titleCX, 600000))
			shapeID++
		}

	case isTwoCol:
		sb.WriteString(titleShape(shapeID, slide.Title, style, 457200, 274638, slideCX-914400, 1143000))
		shapeID++
		colWidth := (slideCX - 1371600) / 2
		if slide.Body != "" {
			sb.WriteString(bodyShape(shapeID, slide.Body, style, 457200, 1600200, colWidth, 4525963))
			shapeID++
		}
		if slide.BodyRight != "" {
			sb.WriteString(bodyShape(shapeID, slide.BodyRight, style, 457200+colWidth+457200, 1600200, colWidth, 4525963))
			shapeID++
		}
		sb.WriteString(accentBar(shapeID, style, slideCY))
		shapeID++

	default:
		sb.WriteString(titleShape(shapeID, slide.Title, style, 457200, 274638, slideCX-914400, 1143000))
		shapeID++

		contentTop := 1600200

		if len(slide.Bullets) > 0 {
			isNumbered := numberedListRE.MatchString(slide.Bullets[0])
			if isNumbered {
				sb.WriteString(numberedBulletShape(shapeID, slide.Bullets, style, 457200, contentTop, slideCX-914400, 4525963))
			} else {
				sb.WriteString(bulletShape(shapeID, slide.Bullets, style, 457200, contentTop, slideCX-914400, 4525963))
			}
			shapeID++
		} else if slide.Body != "" {
			sb.WriteString(bodyShape(shapeID, slide.Body, style, 457200, contentTop, slideCX-914400, 4525963))
			shapeID++
		}

		if slide.Table != nil && len(slide.Table.Headers) > 0 {
			tableTop := contentTop
			if len(slide.Bullets) > 0 || slide.Body != "" {
				tableTop = contentTop + 2400000
			}
			sb.WriteString(tableShapeZebra(shapeID, slide.Table, style, 457200, tableTop, slideCX-914400, 3000000))
			shapeID++
		}

		sb.WriteString(accentBar(shapeID, style, slideCY))
		shapeID++
	}

	if !isTitleSlide && !isSectionSlide {
		footer := style.FooterText
		if footer == "" {
			footer = time.Now().Format("January 2, 2006")
		}
		sb.WriteString(footerShape(shapeID, footer, slideNum, totalSlides, style, slideCX, slideCY))
		shapeID++
	}

	sb.WriteString(`    </p:spTree>
  </p:cSld>
`)

	if transition != "none" {
		sb.WriteString(slideTransitionXML(transition))
	}

	sb.WriteString(`</p:sld>`)
	_ = shapeID
	return sb.String()
}

func slideTransitionXML(transition string) string {
	switch transition {
	case "push":
		return `  <p:transition spd="med"><p:push dir="l"/></p:transition>
`
	case "wipe":
		return `  <p:transition spd="med"><p:wipe dir="d"/></p:transition>
`
	default:
		return `  <p:transition spd="med"><p:fade/></p:transition>
`
	}
}

// ──────────────────────────────────────────────────────────────────────
// Shape helpers
// ──────────────────────────────────────────────────────────────────────

// pptxEscapeXML is the same escaping used for PPTX XML content.
func pptxEscapeXML(s string) string {
	return escapeXML(s)
}

func titleShape(id int, text string, style PptxStyle, x, y, cx, cy int) string {
	return titleShapeStyled(id, text, style.TitleFont, style.TitleColor, style.HeadingSize, x, y, cx, cy, "l")
}

func titleShapeStyled(id int, text, font, color string, size, x, y, cx, cy int, align string) string {
	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Title"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="square" rtlCol="0" anchor="b"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr algn="%s"/>
            <a:r>
              <a:rPr lang="en-US" sz="%d" b="1" dirty="0">
                <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
                <a:latin typeface="%s"/>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
        </p:txBody>
      </p:sp>
`, id, x, y, cx, cy, align, size, color, pptxEscapeXML(font), pptxEscapeXML(text))
}

func bodyShape(id int, text string, style PptxStyle, x, y, cx, cy int) string {
	return bodyShapeStyled(id, text, style.BodyFont, style.BodyColor, style.BodySize, x, y, cx, cy)
}

func bodyShapeStyled(id int, text, font, color string, size, x, y, cx, cy int) string {
	lines := strings.Split(text, "\n")
	var paras strings.Builder
	for _, line := range lines {
		line = strings.TrimSpace(line)
		paras.WriteString(fmt.Sprintf(`          <a:p>
            <a:r>
              <a:rPr lang="en-US" sz="%d" dirty="0">
                <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
                <a:latin typeface="%s"/>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
`, size, color, pptxEscapeXML(font), pptxEscapeXML(line)))
	}

	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Body"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="square" rtlCol="0" anchor="t"/>
          <a:lstStyle/>
%s        </p:txBody>
      </p:sp>
`, id, x, y, cx, cy, paras.String())
}

func bulletShape(id int, bullets []string, style PptxStyle, x, y, cx, cy int) string {
	var paras strings.Builder
	for _, b := range bullets {
		paras.WriteString(fmt.Sprintf(`          <a:p>
            <a:pPr marL="342900" indent="-342900">
              <a:buFont typeface="Arial"/>
              <a:buChar char="&#x2022;"/>
            </a:pPr>
            <a:r>
              <a:rPr lang="en-US" sz="%d" dirty="0">
                <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
                <a:latin typeface="%s"/>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
`, style.BodySize, style.BodyColor, pptxEscapeXML(style.BodyFont), pptxEscapeXML(b)))
	}

	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Content"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="square" rtlCol="0" anchor="t"/>
          <a:lstStyle/>
%s        </p:txBody>
      </p:sp>
`, id, x, y, cx, cy, paras.String())
}

func numberedBulletShape(id int, bullets []string, style PptxStyle, x, y, cx, cy int) string {
	var paras strings.Builder
	for _, b := range bullets {
		paras.WriteString(fmt.Sprintf(`          <a:p>
            <a:pPr marL="342900" indent="-342900">
              <a:buAutoNum type="arabicPeriod"/>
            </a:pPr>
            <a:r>
              <a:rPr lang="en-US" sz="%d" dirty="0">
                <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
                <a:latin typeface="%s"/>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
`, style.BodySize, style.BodyColor, pptxEscapeXML(style.BodyFont), pptxEscapeXML(numberedListRE.ReplaceAllString(b, ""))))
	}

	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Content"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="square" rtlCol="0" anchor="t"/>
          <a:lstStyle/>
%s        </p:txBody>
      </p:sp>
`, id, x, y, cx, cy, paras.String())
}

func tableShapeZebra(id int, tbl *SectionTable, style PptxStyle, x, y, cx, cy int) string {
	numCols := len(tbl.Headers)
	if numCols == 0 {
		return ""
	}
	colWidth := cx / numCols
	numRows := 1 + len(tbl.Rows)
	rowHeight := 370840

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`      <p:graphicFrame>
        <p:nvGraphicFramePr><p:cNvPr id="%d" name="Table"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr>
        <p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm>
        <a:graphic>
          <a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table">
            <a:tbl>
              <a:tblPr firstRow="1" bandRow="1">
                <a:tblStyle val="{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"/>
              </a:tblPr>
              <a:tblGrid>
`, id, x, y, cx, numRows*rowHeight))
	for i := 0; i < numCols; i++ {
		fmt.Fprintf(&sb, `                <a:gridCol w="%d"/>
`, colWidth)
	}
	sb.WriteString(`              </a:tblGrid>
`)

	sb.WriteString(`              <a:tr h="370840">
`)
	for _, h := range tbl.Headers {
		sb.WriteString(fmt.Sprintf(`                <a:tc>
                  <a:txBody><a:bodyPr/><a:lstStyle/>
                    <a:p><a:r><a:rPr lang="en-US" sz="%d" b="1" dirty="0"><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:latin typeface="%s"/></a:rPr><a:t>%s</a:t></a:r></a:p>
                  </a:txBody>
                  <a:tcPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:tcPr>
                </a:tc>
`, style.BodySize-200, pptxEscapeXML(style.BodyFont), pptxEscapeXML(h), style.AccentColor))
	}
	sb.WriteString(`              </a:tr>
`)

	for ri, row := range tbl.Rows {
		sb.WriteString(`              <a:tr h="370840">
`)
		rowBg := ""
		if ri%2 == 1 {
			rowBg = "F2F2F2"
		}
		for ci := 0; ci < numCols; ci++ {
			cell := ""
			if ci < len(row) {
				cell = row[ci]
			}
			tcPr := "<a:tcPr/>"
			if rowBg != "" {
				tcPr = fmt.Sprintf(`<a:tcPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:tcPr>`, rowBg)
			}
			sb.WriteString(fmt.Sprintf(`                <a:tc>
                  <a:txBody><a:bodyPr/><a:lstStyle/>
                    <a:p><a:r><a:rPr lang="en-US" sz="%d" dirty="0"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:latin typeface="%s"/></a:rPr><a:t>%s</a:t></a:r></a:p>
                  </a:txBody>
                  %s
                </a:tc>
`, style.BodySize-200, style.BodyColor, pptxEscapeXML(style.BodyFont), pptxEscapeXML(cell), tcPr))
		}
		sb.WriteString(`              </a:tr>
`)
	}

	sb.WriteString(`            </a:tbl>
          </a:graphicData>
        </a:graphic>
      </p:graphicFrame>
`)
	return sb.String()
}

func accentBar(id int, style PptxStyle, slideCY int) string {
	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Accent"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="0" y="0"/><a:ext cx="91440" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:solidFill><a:srgbClr val="%s"/></a:solidFill>
          <a:ln><a:noFill/></a:ln>
        </p:spPr>
      </p:sp>
`, id, slideCY, style.AccentColor)
}

func decorativeLine(id int, style PptxStyle, slideCX, slideCY int) string {
	lineY := slideCY - 500000
	lineWidth := slideCX / 3
	lineX := (slideCX - lineWidth) / 2
	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="DecorLine"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="36000"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:solidFill><a:srgbClr val="FFFFFF"><a:alpha val="60000"/></a:srgbClr></a:solidFill>
          <a:ln><a:noFill/></a:ln>
        </p:spPr>
      </p:sp>
`, id, lineX, lineY, lineWidth)
}

func footerShape(id int, footerText string, slideNum, totalSlides int, style PptxStyle, slideCX, slideCY int) string {
	text := fmt.Sprintf("%s     %d / %d", footerText, slideNum, totalSlides)
	footerY := slideCY - 350000
	return fmt.Sprintf(`      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="Footer"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm><a:off x="457200" y="%d"/><a:ext cx="%d" cy="280000"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="square" rtlCol="0" anchor="b"/>
          <a:lstStyle/>
          <a:p>
            <a:pPr algn="r"/>
            <a:r>
              <a:rPr lang="en-US" sz="1000" dirty="0">
                <a:solidFill><a:srgbClr val="999999"/></a:solidFill>
                <a:latin typeface="%s"/>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
        </p:txBody>
      </p:sp>
`, id, footerY, slideCX-914400, pptxEscapeXML(style.BodyFont), pptxEscapeXML(text))
}
