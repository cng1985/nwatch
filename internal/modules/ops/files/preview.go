package files

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const (
	maxTextBytes   = 1 << 20
	maxOfficeBytes = 32 << 20
	maxRawBytes    = 64 << 20
	maxSheetRows   = 80
	maxSheetCols   = 20
	maxSheets      = 3
	maxSlides      = 40
)

// SheetView 是表格预览的一页。
type SheetView struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
}

// SlideView 是演示文稿的一页文字。
type SlideView struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Preview 是文件预览。图片和 PDF 只返回类型，内容由原始文件接口读取。
type Preview struct {
	Name      string      `json:"name"`
	Path      string      `json:"path"`
	Kind      string      `json:"kind"`
	Mime      string      `json:"mime"`
	Size      int64       `json:"size"`
	Ext       string      `json:"ext"`
	Truncated bool        `json:"truncated"`
	Text      string      `json:"text,omitempty"`
	Rows      [][]string  `json:"rows,omitempty"`
	Sheets    []SheetView `json:"sheets,omitempty"`
	Slides    []SlideView `json:"slides,omitempty"`
	Message   string      `json:"message,omitempty"`
}

// Preview 读取可以在页面上展示的内容。
func (s *Service) Preview(path string) (Preview, error) {
	full, _, err := s.openInfo(path)
	if err != nil {
		return Preview{}, err
	}
	view, err := InspectFile(full)
	if err != nil {
		return Preview{}, err
	}
	view.Path = full
	return view, nil
}

// InspectFile 预览一个已经落在本机的文件，不再做根目录校验。调用方必须保证路径可信。
func InspectFile(path string) (Preview, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Preview{}, ErrNotFound
		}
		if os.IsPermission(err) {
			return Preview{}, ErrDenied
		}
		return Preview{}, err
	}
	if info.IsDir() {
		return Preview{}, ErrNotDir
	}
	view := Preview{
		Name: info.Name(),
		Path: path,
		Kind: kindOf(info.Name()),
		Mime: mimeOf(info.Name()),
		Size: info.Size(),
		Ext:  strings.ToLower(filepath.Ext(info.Name())),
	}
	switch view.Kind {
	case "image", "pdf":
		if info.Size() > maxRawBytes {
			view.Message = "文件过大，请下载后查看"
		}
		return view, nil
	case "legacy-office":
		view.Kind = "unsupported"
		view.Message = "旧版 Office 文档请下载后用本地程序打开"
		return view, nil
	case "csv":
		return fillCSV(view, path)
	case "document":
		return fillDocx(view, path)
	case "sheet":
		return fillXLSX(view, path)
	case "slides":
		return fillPPTX(view, path)
	case "text":
		return fillText(view, path, true)
	default:
		if info.Size() > maxTextBytes {
			view.Kind = "unsupported"
			view.Message = "这个文件不能在页面上预览"
			return view, nil
		}
		return fillText(view, path, false)
	}
}

// KindOf 按文件名判断预览类型。
func KindOf(name string) string { return kindOf(name) }

// MimeOf 按文件名返回预览用的内容类型。
func MimeOf(name string) string { return mimeOf(name) }

// OpenRaw 打开图片或 PDF，供页面内嵌预览。调用方负责关闭文件。
func (s *Service) OpenRaw(path string) (*os.File, os.FileInfo, error) {
	full, info, err := s.openInfo(path)
	if err != nil {
		return nil, nil, err
	}
	kind := kindOf(info.Name())
	if kind != "image" && kind != "pdf" {
		return nil, nil, ErrPreview
	}
	if info.Size() > maxRawBytes {
		return nil, nil, ErrTooLarge
	}
	file, err := os.Open(full)
	if err != nil {
		if os.IsPermission(err) {
			return nil, nil, ErrDenied
		}
		return nil, nil, err
	}
	return file, info, nil
}

func (s *Service) openInfo(path string) (string, os.FileInfo, error) {
	if !s.enabled {
		return "", nil, ErrDisabled
	}
	full, err := s.resolve(path)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		if os.IsPermission(err) {
			return "", nil, ErrDenied
		}
		if os.IsNotExist(err) {
			return "", nil, ErrNotFound
		}
		return "", nil, err
	}
	if info.IsDir() {
		return "", nil, ErrNotDir
	}
	return full, info, nil
}

func kindOf(name string) string {
	base := strings.ToLower(filepath.Base(name))
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".avif", ".svg", ".tif", ".tiff":
		return "image"
	case ".pdf":
		return "pdf"
	case ".csv", ".tsv":
		return "csv"
	case ".docx":
		return "document"
	case ".xlsx":
		return "sheet"
	case ".pptx":
		return "slides"
	case ".doc", ".xls", ".ppt":
		return "legacy-office"
	}
	if _, ok := textExt[ext]; ok {
		return "text"
	}
	if _, ok := textNames[base]; ok {
		return "text"
	}
	if _, ok := textNames[strings.TrimPrefix(base, ".")]; ok {
		return "text"
	}
	return "file"
}

func fillText(view Preview, full string, known bool) (Preview, error) {
	file, err := os.Open(full)
	if err != nil {
		return Preview{}, err
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, maxTextBytes+1))
	if err != nil {
		return Preview{}, err
	}
	if !known && !looksText(buf) {
		view.Kind = "unsupported"
		view.Message = "这个文件不能在页面上预览"
		return view, nil
	}
	view.Kind = "text"
	if len(buf) > maxTextBytes {
		view.Truncated = true
		buf = buf[:maxTextBytes]
	}
	view.Text = string(bytes.TrimPrefix(buf, []byte{0xEF, 0xBB, 0xBF}))
	view.Text = strings.ToValidUTF8(view.Text, "\uFFFD")
	if view.Ext == ".json" && !view.Truncated && len(view.Text) <= 512*1024 {
		var out bytes.Buffer
		if json.Indent(&out, []byte(strings.TrimSpace(view.Text)), "", "  ") == nil {
			view.Text = out.String()
		}
	}
	return view, nil
}

func fillCSV(view Preview, full string) (Preview, error) {
	if view.Size > maxOfficeBytes {
		view.Message = "文件过大，请下载后查看"
		return view, nil
	}
	raw, truncated, err := readLimited(full, maxTextBytes)
	if err != nil {
		return Preview{}, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	if view.Ext == ".tsv" {
		reader.Comma = '\t'
	}
	rows := make([][]string, 0, 16)
	rowTruncated := truncated
	for len(rows) < maxSheetRows+1 {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			rowTruncated = true
			break
		}
		if len(record) > maxSheetCols {
			record = record[:maxSheetCols]
			rowTruncated = true
		}
		for i, cell := range record {
			record[i] = cut(cell, 200)
		}
		rows = append(rows, record)
	}
	if len(rows) > maxSheetRows {
		rows = rows[:maxSheetRows]
		rowTruncated = true
	}
	view.Rows = rows
	view.Truncated = rowTruncated
	if len(rows) == 0 {
		view.Message = "表格是空的"
	}
	return view, nil
}

func fillDocx(view Preview, full string) (Preview, error) {
	if view.Size > maxOfficeBytes {
		view.Message = "文件过大，请下载后查看"
		return view, nil
	}
	text, truncated, err := officeText(full, "word/document.xml")
	if err != nil {
		view.Message = "无法读取这个文档，请下载后查看"
		return view, nil
	}
	view.Text = strings.TrimSpace(text)
	view.Truncated = truncated
	if view.Text == "" {
		view.Message = "文档里没有可预览的文字"
	}
	return view, nil
}

func fillPPTX(view Preview, full string) (Preview, error) {
	if view.Size > maxOfficeBytes {
		view.Message = "文件过大，请下载后查看"
		return view, nil
	}
	zr, err := zip.OpenReader(full)
	if err != nil {
		view.Message = "无法读取这个演示文稿，请下载后查看"
		return view, nil
	}
	defer zr.Close()
	type slideFile struct {
		n int
		f *zip.File
	}
	slides := make([]slideFile, 0)
	for _, file := range zr.File {
		match := slideXML.FindStringSubmatch(file.Name)
		if match == nil {
			continue
		}
		n, _ := strconv.Atoi(match[1])
		slides = append(slides, slideFile{n: n, f: file})
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })
	if len(slides) > maxSlides {
		view.Truncated = true
		slides = slides[:maxSlides]
	}
	out := make([]SlideView, 0, len(slides))
	for _, slide := range slides {
		text, _, err := xmlText(slide.f, 8<<10)
		if err != nil {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		line := text
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			line = text[:i]
		}
		out = append(out, SlideView{Title: cut(line, 80), Text: text})
	}
	view.Slides = out
	if len(out) == 0 {
		view.Message = "演示文稿里没有可预览的文字"
	}
	return view, nil
}

func fillXLSX(view Preview, full string) (Preview, error) {
	if view.Size > maxOfficeBytes {
		view.Message = "文件过大，请下载后查看"
		return view, nil
	}
	book, err := excelize.OpenFile(full, excelize.Options{UnzipSizeLimit: maxOfficeBytes, UnzipXMLSizeLimit: maxOfficeBytes})
	if err != nil {
		view.Message = "无法读取这个工作簿，请下载后查看"
		return view, nil
	}
	defer book.Close()
	names := book.GetSheetList()
	if len(names) > maxSheets {
		view.Truncated = true
		names = names[:maxSheets]
	}
	sheets := make([]SheetView, 0, len(names))
	for _, name := range names {
		rows, err := book.Rows(name)
		if err != nil {
			continue
		}
		sheet := SheetView{Name: name, Rows: [][]string{}}
		for rows.Next() {
			if len(sheet.Rows) >= maxSheetRows {
				sheet.Truncated = true
				view.Truncated = true
				break
			}
			cols, err := rows.Columns()
			if err != nil {
				sheet.Truncated = true
				break
			}
			if len(cols) > maxSheetCols {
				cols = cols[:maxSheetCols]
				sheet.Truncated = true
				view.Truncated = true
			}
			for i, cell := range cols {
				cols[i] = cut(cell, 200)
			}
			sheet.Rows = append(sheet.Rows, cols)
		}
		_ = rows.Close()
		sheets = append(sheets, sheet)
	}
	view.Sheets = sheets
	if len(sheets) == 0 {
		view.Message = "工作簿是空的"
	}
	return view, nil
}

func officeText(full, name string) (string, bool, error) {
	zr, err := zip.OpenReader(full)
	if err != nil {
		return "", false, err
	}
	defer zr.Close()
	for _, file := range zr.File {
		if file.Name != name {
			continue
		}
		return xmlText(file, maxTextBytes)
	}
	return "", false, os.ErrNotExist
}

func xmlText(file *zip.File, limit int) (string, bool, error) {
	rc, err := file.Open()
	if err != nil {
		return "", false, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var b strings.Builder
	truncated := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", false, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "p":
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
		case "tab":
			b.WriteByte('\t')
		case "br":
			b.WriteByte('\n')
		case "t":
			var text string
			if err := dec.DecodeElement(&text, &start); err != nil {
				return "", false, err
			}
			b.WriteString(text)
		}
		if b.Len() > limit {
			truncated = true
			break
		}
	}
	return b.String(), truncated, nil
}

func readLimited(full string, limit int64) ([]byte, bool, error) {
	file, err := os.Open(full)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(buf)) > limit {
		return buf[:limit], true, nil
	}
	return buf, false, nil
}

func looksText(buf []byte) bool {
	if len(buf) == 0 {
		return true
	}
	if bytes.HasPrefix(buf, []byte{0xFF, 0xFE}) || bytes.HasPrefix(buf, []byte{0xFE, 0xFF}) {
		return false
	}
	sample := buf
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return false
	}
	return utf8.Valid(sample)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func mimeOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if value, ok := mimeTypes[ext]; ok {
		return value
	}
	return "application/octet-stream"
}

var slideXML = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

var textExt = map[string]struct{}{
	".txt": {}, ".log": {}, ".md": {}, ".markdown": {}, ".json": {}, ".xml": {}, ".yaml": {}, ".yml": {},
	".ini": {}, ".conf": {}, ".toml": {}, ".properties": {}, ".env": {}, ".gitignore": {}, ".mod": {}, ".sum": {},
	".go": {}, ".js": {}, ".ts": {}, ".vue": {}, ".css": {}, ".scss": {}, ".html": {}, ".htm": {}, ".py": {},
	".sh": {}, ".sql": {}, ".java": {}, ".rs": {}, ".c": {}, ".h": {}, ".cpp": {}, ".hpp": {}, ".rb": {},
	".php": {}, ".lua": {}, ".rtf": {},
}

var textNames = map[string]struct{}{
	"dockerfile": {}, "makefile": {}, "license": {}, "readme": {}, "gemfile": {}, "rakefile": {},
	"procfile": {}, "changelog": {}, ".gitignore": {}, ".env": {},
}

var mimeTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".pdf":  "application/pdf",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
	".json": "application/json",
	".csv":  "text/csv; charset=utf-8",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}
