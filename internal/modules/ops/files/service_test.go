package files

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestListMkdirRenameDelete(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Enabled: true, Roots: []string{root}})

	listed, err := svc.List(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Computer || listed.Parent != "" {
		t.Fatalf("parent %+v", listed)
	}
	names := namesOf(listed.Items)
	if strings.Join(names, ",") != "dir,b.txt" {
		t.Fatalf("names %v", names)
	}
	shown, err := svc.List(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if !containsName(shown.Items, ".secret") {
		t.Fatalf("hidden %+v", namesOf(shown.Items))
	}

	created, err := svc.Mkdir(root, "新建")
	if err != nil || !created.Dir || created.Name != "新建" {
		t.Fatalf("%+v %v", created, err)
	}
	renamed, err := svc.Rename(created.Path, "已改")
	if err != nil || renamed.Name != "已改" {
		t.Fatalf("%+v %v", renamed, err)
	}
	if _, err := svc.Rename(renamed.Path, "b.txt"); err != ErrExists {
		t.Fatalf("overwrite %v", err)
	}
	if _, err := svc.Mkdir(root, "../out"); err != ErrBadPath {
		t.Fatalf("bad name %v", err)
	}
	deleted, err := svc.Delete([]string{renamed.Path, filepath.Join(root, "missing")})
	if err != nil || deleted.Deleted != 1 || len(deleted.Failed) != 1 {
		t.Fatalf("%+v %v", deleted, err)
	}
}

func TestRootsAndSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Enabled: true, Roots: []string{root}})
	if _, err := svc.List(filepath.Join(root, "link"), true); err != ErrOutside {
		t.Fatalf("symlink dir %v", err)
	}
	if _, err := svc.List(outside, true); err != ErrOutside {
		t.Fatalf("outside %v", err)
	}
	if _, err := svc.List(filepath.Join(root, "..", filepath.Base(outside)), true); err != ErrOutside {
		t.Fatalf("dotdot %v", err)
	}
	if _, err := svc.Delete([]string{root}); err != nil {
		t.Fatal(err)
	}
	// Delete reports per-item failure for a protected root.
	got, err := svc.Delete([]string{root})
	if err != nil || got.Deleted != 0 || len(got.Failed) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	open := New(Options{Enabled: true})
	if _, err := open.Delete([]string{"/"}); err != nil {
		t.Fatal(err)
	}
	blocked, err := open.Delete([]string{"/"})
	if err != nil || blocked.Deleted != 0 || blocked.Failed[0].Error == "" {
		t.Fatalf("%+v %v", blocked, err)
	}
}

func TestUploadNestedAndEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	svc := New(Options{Enabled: true, Roots: []string{root}, MaxUpload: 32})
	up, err := svc.BeginUpload(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Save(`sub/内层.txt`, strings.NewReader("你好")); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(root, "sub", "内层.txt"))
	if err != nil || string(body) != "你好" {
		t.Fatalf("%q %v", body, err)
	}
	if err := up.Save("../x.txt", strings.NewReader("x")); err != ErrBadPath {
		t.Fatalf("escape %v", err)
	}
	if err := up.Save(`sub/../../`+filepath.Base(outside)+`/x.txt`, strings.NewReader("x")); err != ErrBadPath {
		t.Fatalf("nested escape %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); !os.IsNotExist(err) {
		t.Fatalf("wrote outside: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "hook")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := up.Save("hook", strings.NewReader("new")); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(outside, "secret.txt"))
	if err != nil || string(kept) != "keep" {
		t.Fatalf("followed symlink %q %v", kept, err)
	}
	replaced, err := os.ReadFile(filepath.Join(root, "hook"))
	if err != nil || string(replaced) != "new" {
		t.Fatalf("replaced %q %v", replaced, err)
	}
	info, err := os.Lstat(filepath.Join(root, "hook"))
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("still symlink %+v %v", info, err)
	}
	linkDir := filepath.Join(root, "out")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatal(err)
	}
	if err := up.Save("out/a.txt", strings.NewReader("z")); err != ErrOutside {
		t.Fatalf("dir symlink %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("created outside via dir symlink: %v", err)
	}
	small, err := svc.BeginUpload(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := small.Save("big.txt", strings.NewReader(strings.Repeat("a", 40))); err != ErrTooLarge {
		t.Fatalf("size %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "big.txt")); !os.IsNotExist(err) {
		t.Fatalf("left big file %v", err)
	}
}

func TestComputerAndDisabled(t *testing.T) {
	root := t.TempDir()
	svc := New(Options{Enabled: true, Roots: []string{root}, DataDir: root})
	places := svc.Places()
	if !places.Enabled || len(places.Drives) != 1 || places.Drives[0].Path != root {
		t.Fatalf("%+v", places)
	}
	computer, err := svc.List("", true)
	if err != nil || !computer.Computer || len(computer.Items) != 1 {
		t.Fatalf("%+v %v", computer, err)
	}
	if _, err := New(Options{}).List(root, true); err != ErrDisabled {
		t.Fatalf("disabled %v", err)
	}
}

func TestZipDownload(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dir", "a.txt"), []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("bbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Enabled: true, Roots: []string{root}})
	file, err := svc.Bundle([]string{filepath.Join(root, "b.txt")})
	if err != nil || file.File == "" || file.Name != "b.txt" {
		t.Fatalf("%+v %v", file, err)
	}
	bundle, err := svc.Bundle([]string{filepath.Join(root, "dir"), filepath.Join(root, "b.txt")})
	if err != nil || bundle.Name != "文件.zip" || len(bundle.Sources) != 2 {
		t.Fatalf("%+v %v", bundle, err)
	}
	var buf bytes.Buffer
	if err := WriteZip(&buf, bundle.Sources); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, item := range zr.File {
		if item.FileInfo().IsDir() {
			continue
		}
		rc, err := item.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := bytes.NewBuffer(nil), error(nil)
		body, err = readAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		got[item.Name] = body.String()
	}
	if got["dir/a.txt"] != "aaa" || got["b.txt"] != "bbb" {
		t.Fatalf("%v", got)
	}
}

func TestPreviewTextCSVAndOffice(t *testing.T) {
	root := t.TempDir()
	svc := New(Options{Enabled: true, Roots: []string{root}})
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("第一行\n第二行"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rows.csv"), []byte("名称,数量\n苹果,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pic.png"), []byte("not-really"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0, 1, 2, 3, 4}, 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := svc.Preview(filepath.Join(root, "note.txt"))
	if err != nil || text.Kind != "text" || !strings.Contains(text.Text, "第一行") {
		t.Fatalf("%+v %v", text, err)
	}
	table, err := svc.Preview(filepath.Join(root, "rows.csv"))
	if err != nil || table.Kind != "csv" || len(table.Rows) != 2 || table.Rows[1][0] != "苹果" {
		t.Fatalf("%+v %v", table, err)
	}
	image, err := svc.Preview(filepath.Join(root, "pic.png"))
	if err != nil || image.Kind != "image" || image.Mime != "image/png" {
		t.Fatalf("%+v %v", image, err)
	}
	if _, _, err := svc.OpenRaw(filepath.Join(root, "note.txt")); err != ErrPreview {
		t.Fatalf("raw text %v", err)
	}
	raw, info, err := svc.OpenRaw(filepath.Join(root, "pic.png"))
	if err != nil || info.Name() != "pic.png" {
		t.Fatalf("%v %v", info, err)
	}
	raw.Close()
	binary, err := svc.Preview(filepath.Join(root, "bin.dat"))
	if err != nil || binary.Kind != "unsupported" {
		t.Fatalf("%+v %v", binary, err)
	}

	docx := filepath.Join(root, "说明.docx")
	writeZip(t, docx, map[string]string{
		"word/document.xml": `<document xmlns:w="urn:w"><body><p><r><t>你好</t></r><r><t>世界</t></r></p><p><r><t>第二段</t></r></p></body></document>`,
	})
	doc, err := svc.Preview(docx)
	if err != nil || doc.Kind != "document" || doc.Text != "你好世界\n第二段" {
		t.Fatalf("%q %v", doc.Text, err)
	}
	pptx := filepath.Join(root, "稿.pptx")
	writeZip(t, pptx, map[string]string{
		"ppt/slides/slide2.xml":            `<p><a:t>第二页</a:t></p>`,
		"ppt/slides/slide1.xml":            `<p><a:t>封面</a:t></p><p><a:t>副标题</a:t></p>`,
		"ppt/slides/_rels/slide1.xml.rels": `<Relationships/>`,
	})
	slides, err := svc.Preview(pptx)
	if err != nil || len(slides.Slides) != 2 || slides.Slides[0].Title != "封面" || !strings.Contains(slides.Slides[1].Text, "第二页") {
		t.Fatalf("%+v %v", slides, err)
	}
	if err := os.WriteFile(filepath.Join(root, "old.doc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, err := svc.Preview(filepath.Join(root, "old.doc"))
	if err != nil || old.Kind != "unsupported" || old.Message == "" {
		t.Fatalf("%+v %v", old, err)
	}
}

func TestPreviewXLSX(t *testing.T) {
	root := t.TempDir()
	book := excelize.NewFile()
	if err := book.SetCellValue("Sheet1", "A1", "名称"); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellValue("Sheet1", "B1", "数量"); err != nil {
		t.Fatal(err)
	}
	if err := book.SetCellValue("Sheet1", "A2", "苹果"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "表.xlsx")
	if err := book.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	_ = book.Close()
	view, err := New(Options{Enabled: true, Roots: []string{root}}).Preview(path)
	if err != nil || view.Kind != "sheet" || len(view.Sheets) != 1 || len(view.Sheets[0].Rows) < 2 || view.Sheets[0].Rows[1][0] != "苹果" {
		t.Fatalf("%+v %v", view, err)
	}
}

func TestContentDispositionKeepsExtension(t *testing.T) {
	got := contentDisposition("attachment", "已改名.txt")
	if !strings.Contains(got, `filename="download.txt"`) || !strings.Contains(got, "filename*=UTF-8''") {
		t.Fatal(got)
	}
	plain := contentDisposition("attachment", "readme.txt")
	if !strings.Contains(plain, `filename="readme.txt"`) {
		t.Fatal(plain)
	}
}

func TestCrumbsStayInsideRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Enabled: true, Roots: []string{root}})
	listed, err := svc.List(filepath.Join(root, "sub"), false)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Parent != root {
		t.Fatalf("parent %s", listed.Parent)
	}
	if len(listed.Crumbs) < 3 || listed.Crumbs[0].Path != "" || listed.Crumbs[1].Path != root {
		t.Fatalf("crumbs %+v", listed.Crumbs)
	}
}

func namesOf(items []Entry) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Name)
	}
	return out
}

func containsName(items []Entry, name string) bool {
	for _, item := range items {
		if item.Name == name {
			return true
		}
	}
	return false
}

func readAll(r interface{ Read([]byte) (int, error) }) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	_, err := buf.ReadFrom(readerOnly{r})
	return &buf, err
}

type readerOnly struct {
	r interface{ Read([]byte) (int, error) }
}

func (r readerOnly) Read(p []byte) (int, error) { return r.r.Read(p) }

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
