// Package epub provides a minimal EPUB (.epub) parser that extracts the
// reading-order chapters of a book as plain-text paragraphs. It deliberately
// keeps no external dependencies beyond the standard library and golang.org/x/net/html.
package epub

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Book is a parsed EPUB ready for reading.
type Book struct {
	Title    string
	Author   string
	Chapters []Chapter
	Images   []Image // every image referenced from the spine, in first-seen order

	rc         *zip.ReadCloser
	imageFiles []*zip.File // parallel to Images
}

// Chapter is a single document in the book's spine.
type Chapter struct {
	Title      string   // best-effort title (from the TOC or first heading)
	Paragraphs []string // plain-text paragraphs, in order
}

// Image is a picture referenced from one of the book's content documents.
// Its position in the text is recorded as a marker paragraph (see ImageMarker).
type Image struct {
	Path string // full path inside the archive
	Alt  string // alt text, if the document provided any
}

// imageMarkerPrefix starts a synthetic paragraph that stands for an image.
// The NUL byte guarantees it can never collide with real book text.
const imageMarkerPrefix = "\x00img:"

// ImageMarker returns the marker paragraph for image index i.
func ImageMarker(i int) string { return imageMarkerPrefix + strconv.Itoa(i) }

// ParseImageMarker reports whether paragraph p is an image marker, and if so
// which entry of Book.Images it refers to.
func ParseImageMarker(p string) (int, bool) {
	if !strings.HasPrefix(p, imageMarkerPrefix) {
		return 0, false
	}
	n, err := strconv.Atoi(p[len(imageMarkerPrefix):])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// ReadImage returns the raw bytes of Images[i].
func (b *Book) ReadImage(i int) ([]byte, error) {
	if i < 0 || i >= len(b.imageFiles) {
		return nil, fmt.Errorf("image %d out of range", i)
	}
	rc, err := b.imageFiles[i].Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// Close releases the underlying file handle.
func (b *Book) Close() error {
	if b.rc != nil {
		return b.rc.Close()
	}
	return nil
}

// --- XML structures -------------------------------------------------------

type containerXML struct {
	Rootfiles struct {
		Rootfile []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfile"`
	} `xml:"rootfiles"`
}

type opfPackage struct {
	Metadata struct {
		Title   []string `xml:"title"`
		Creator []string `xml:"creator"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID        string `xml:"id,attr"`
			Href      string `xml:"href,attr"`
			MediaType string `xml:"media-type,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc      string `xml:"toc,attr"`
		Itemrefs []struct {
			IDref  string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type ncxDoc struct {
	NavMap struct {
		NavPoints []navPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type navPoint struct {
	NavLabel struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []navPoint `xml:"navPoint"`
}

// --- Open -----------------------------------------------------------------

// Open parses the EPUB at the given path.
func Open(filename string) (*Book, error) {
	rc, err := zip.OpenReader(filename)
	if err != nil {
		return nil, fmt.Errorf("open epub: %w", err)
	}

	files := make(map[string]*zip.File, len(rc.File))
	for _, f := range rc.File {
		files[f.Name] = f
	}

	// 1. Locate the OPF package document via META-INF/container.xml.
	var container containerXML
	if err := readXML(files, "META-INF/container.xml", &container); err != nil {
		rc.Close()
		return nil, fmt.Errorf("read container.xml: %w", err)
	}
	if len(container.Rootfiles.Rootfile) == 0 {
		rc.Close()
		return nil, fmt.Errorf("no rootfile declared in container.xml")
	}
	opfPath := container.Rootfiles.Rootfile[0].FullPath
	opfDir := path.Dir(opfPath)

	// 2. Parse the OPF for metadata, manifest and spine.
	var pkg opfPackage
	if err := readXML(files, opfPath, &pkg); err != nil {
		rc.Close()
		return nil, fmt.Errorf("read opf: %w", err)
	}

	hrefByID := make(map[string]string, len(pkg.Manifest.Items))
	idByMedia := make(map[string]string)
	var ncxHref string
	for _, it := range pkg.Manifest.Items {
		hrefByID[it.ID] = it.Href
		idByMedia[it.MediaType] = it.ID
		if it.MediaType == "application/x-dtbncx+xml" {
			ncxHref = it.Href
		}
	}
	if ncxHref == "" && pkg.Spine.Toc != "" {
		ncxHref = hrefByID[pkg.Spine.Toc]
	}

	// 3. Build a title lookup from the NCX table of contents, if present.
	titleByPath := map[string]string{}
	if ncxHref != "" {
		var ncx ncxDoc
		ncxPath := resolve(opfDir, ncxHref)
		if err := readXML(files, ncxPath, &ncx); err == nil {
			collectNavTitles(ncx.NavMap.NavPoints, path.Dir(ncxPath), titleByPath)
		}
	}

	book := &Book{rc: rc}
	if len(pkg.Metadata.Title) > 0 {
		book.Title = strings.TrimSpace(pkg.Metadata.Title[0])
	}
	if len(pkg.Metadata.Creator) > 0 {
		book.Author = strings.TrimSpace(pkg.Metadata.Creator[0])
	}

	// registerImage records an image (deduplicated by archive path) and
	// returns its index into book.Images, or -1 if it isn't in the archive.
	imageIndex := map[string]int{}
	registerImage := func(docDir, src, alt string) int {
		if src == "" {
			return -1
		}
		p := resolve(docDir, src)
		if i, ok := imageIndex[p]; ok {
			return i
		}
		f, ok := files[p]
		if !ok {
			return -1
		}
		imageIndex[p] = len(book.Images)
		book.Images = append(book.Images, Image{Path: p, Alt: strings.TrimSpace(alt)})
		book.imageFiles = append(book.imageFiles, f)
		return len(book.Images) - 1
	}

	// 4. Walk the spine in reading order, extracting plain text.
	for _, ref := range pkg.Spine.Itemrefs {
		if strings.EqualFold(ref.Linear, "no") {
			continue
		}
		href, ok := hrefByID[ref.IDref]
		if !ok {
			continue
		}
		docPath := resolve(opfDir, href)
		f, ok := files[docPath]
		if !ok {
			continue
		}
		docDir := path.Dir(docPath)
		paras, heading := extractText(f, func(src, alt string) int {
			return registerImage(docDir, src, alt)
		})
		if len(paras) == 0 {
			continue
		}
		title := titleByPath[docPath]
		if title == "" {
			title = heading
		}
		if title == "" {
			title = fmt.Sprintf("Chapter %d", len(book.Chapters)+1)
		}
		book.Chapters = append(book.Chapters, Chapter{
			Title:      title,
			Paragraphs: paras,
		})
	}

	if len(book.Chapters) == 0 {
		rc.Close()
		return nil, fmt.Errorf("no readable text found in epub")
	}
	if book.Title == "" {
		book.Title = "Untitled"
	}
	return book, nil
}

// --- helpers --------------------------------------------------------------

func resolve(dir, href string) string {
	if i := strings.IndexAny(href, "#?"); i >= 0 {
		href = href[:i]
	}
	if dir == "" || dir == "." {
		return path.Clean(href)
	}
	return path.Clean(path.Join(dir, href))
}

func readXML(files map[string]*zip.File, name string, v any) error {
	f, ok := files[name]
	if !ok {
		return fmt.Errorf("%s not found in archive", name)
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	dec.Strict = false
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) {
		return input, nil // assume UTF-8; good enough for the vast majority of EPUBs
	}
	return dec.Decode(v)
}

func collectNavTitles(points []navPoint, dir string, out map[string]string) {
	for _, p := range points {
		src := p.Content.Src
		if src != "" {
			key := resolve(dir, src)
			if _, exists := out[key]; !exists {
				out[key] = strings.TrimSpace(p.NavLabel.Text)
			}
		}
		if len(p.Children) > 0 {
			collectNavTitles(p.Children, dir, out)
		}
	}
}

// extractText renders an (X)HTML document to plain-text paragraphs and returns
// the first heading it encounters (used as a fallback chapter title). Every
// <img> (or SVG <image>) whose source registerImage accepts becomes a marker
// paragraph at its position in the text.
func extractText(f *zip.File, registerImage func(src, alt string) int) (paras []string, heading string) {
	rc, err := f.Open()
	if err != nil {
		return nil, ""
	}
	defer rc.Close()

	doc, err := html.Parse(rc)
	if err != nil {
		return nil, ""
	}

	var b strings.Builder
	flush := func() {
		s := collapse(b.String())
		if s != "" {
			paras = append(paras, s)
		}
		b.Reset()
	}

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head", "title":
				return // skip these subtrees entirely
			case "img", "image": // "image" is the SVG element, often used for covers
				flush()
				if i := registerImage(imageSrc(n), attr(n, "alt")); i >= 0 {
					paras = append(paras, ImageMarker(i))
				}
				return
			}
			if heading == "" && isHeading(n.Data) {
				heading = collapse(textOf(n))
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}

		// Block-level elements bound a paragraph: flush before and after so
		// their text never runs into neighbouring content.
		block := n.Type == html.ElementNode && isBlock(n.Data)
		if block {
			flush()
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			flush()
		}
	}
	walk(doc) // doc is a DocumentNode — recursion descends from here into <html>
	flush()
	return paras, heading
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// imageSrc returns the source reference of an <img> or SVG <image> element.
func imageSrc(n *html.Node) string {
	if src := attr(n, "src"); src != "" {
		return src
	}
	// SVG <image> uses href (or the legacy xlink:href, which the parser
	// exposes with Key "href" and Namespace "xlink").
	for _, a := range n.Attr {
		if a.Key == "href" || a.Key == "xlink:href" {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func isHeading(tag string) bool {
	return len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6'
}

var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "tr": true, "section": true, "article": true,
	"header": true, "footer": true, "figure": true, "figcaption": true,
	"ul": true, "ol": true, "table": true, "pre": true, "aside": true,
}

func isBlock(tag string) bool { return blockTags[tag] }

// collapse trims a string and replaces every run of whitespace with one space.
func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
